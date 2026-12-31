//go:build !unit && !integration

package ocppws_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/evcorehq/ocppws"
)

const (
	// longMessage does not fit in the buffers of the network, so the end of
	// it goes out only after the station read the start.
	longMessage = 32 << 20
	// oneFrame is the size of the longest message in one frame.
	oneFrame = 64 << 10

	// threeFragments is the length of a message in three fragments.
	threeFragments = 3 * oneFrame
	// cancelPlaces is more than the number of times that Write asks its
	// context for Done.
	cancelPlaces = 24
	decimal      = 10
	// nextWrite is the time that the Write after a failed one gets.
	nextWrite = time.Second

	// letter fills a long message.
	letter = "x"

	// Parts of a frame header (RFC 6455 section 5.2).
	finalBit     = 0x80
	opcodeBits   = 0x0f
	lengthBits   = 0x7f
	opcodePong   = 0x0a
	twoMoreBytes = 126
	eightMore    = 127
)

// frame is the start of a WebSocket frame.
type frame struct {
	length  int64
	opcode  byte
	isFinal bool
}

// rawStation is a station that reads single frames.
type rawStation struct {
	conn   net.Conn
	reader *bufio.Reader
}

// newRawStation connects a station to a CSMS that sends one message.
func newRawStation(t *testing.T, size int) rawStation {
	t.Helper()

	server := httptest.NewServer(newHandler(acceptFirst,
		func(ctx context.Context, conn *ocppws.Conn) {
			go func() {
				_ = conn.Write(ctx, []byte(strings.Repeat(letter, size)))
			}()

			_, _ = conn.Read(ctx)
		},
	))
	t.Cleanup(server.Close)

	var dialer net.Dialer

	conn, err := dialer.DialContext(
		t.Context(), "tcp", server.Listener.Addr().String(),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	station := rawStation{conn: conn, reader: bufio.NewReader(conn)}
	station.write(t, "GET "+stationPath+" HTTP/1.1\r\nHost: csms\r\n"+
		"Upgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: x3JJHMbDL1EzLkh9GBhXDw==\r\n"+
		"Sec-WebSocket-Protocol: "+ocpp201+"\r\n"+
		"Sec-WebSocket-Version: 13\r\n\r\n")

	response, err := http.ReadResponse(station.reader, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf(formatStatus, response.StatusCode,
			http.StatusSwitchingProtocols)
	}

	return station
}

func (s rawStation) write(t *testing.T, text string) {
	t.Helper()

	_, err := io.WriteString(s.conn, text)
	if err != nil {
		t.Fatal(err)
	}
}

// ping sends a masked ping without a payload.
func (s rawStation) ping(t *testing.T) {
	t.Helper()
	s.write(t, "\x89\x80\x00\x00\x00\x00")
}

// next reads a frame and drops its payload.
func (s rawStation) next(t *testing.T) frame {
	t.Helper()

	var header struct{ Start, Length uint8 }

	read := func(target any) {
		err := binary.Read(s.reader, binary.BigEndian, target)
		if err != nil {
			t.Fatal(err)
		}
	}

	read(&header)

	got := frame{
		opcode:  header.Start & opcodeBits,
		isFinal: header.Start&finalBit == finalBit,
		length:  int64(header.Length & lengthBits),
	}

	switch got.length {
	case twoMoreBytes:
		var length uint16

		read(&length)
		got.length = int64(length)
	case eightMore:
		read(&got.length)
	default:
	}

	_, err := io.CopyN(io.Discard, s.reader, got.length)
	if err != nil {
		t.Fatal(err)
	}

	return got
}

// "Control frames [...] MAY be injected in the middle of a fragmented message"
// (RFC 6455 section 5.4). So a station gets the answer to its ping before the
// end of a long message.
func TestConnAnswersPingInLongMessage(t *testing.T) {
	t.Parallel()

	station := newRawStation(t, longMessage)

	got := station.next(t)
	station.ping(t)

	for !got.isFinal {
		got = station.next(t)
	}

	if got.opcode != opcodePong {
		t.Errorf("the message ended with %+v before the pong", got)
	}
}

// Every other message stays in one frame.
func TestConnSendsShortMessageInOneFrame(t *testing.T) {
	t.Parallel()

	got := newRawStation(t, oneFrame).next(t)
	if !got.isFinal || got.length != oneFrame {
		t.Errorf("got %+v, want one frame of %d bytes", got, oneFrame)
	}
}

// lateCancel is a context that ends when it is asked for Done once too often:
// so it ends between two fragments, at each place in turn.
type lateCancel struct {
	context.Context //nolint:containedctx // It wraps a context.

	cancel context.CancelFunc
	asked  atomic.Int64
	limit  int64
}

func (c *lateCancel) Done() <-chan struct{} {
	if c.asked.Add(oneByte) > c.limit {
		c.cancel()
	}

	return c.Context.Done()
}

// writeTwice sends a message in fragments that ends after limit questions for
// Done, and returns the error of the Write after it.
func writeTwice(ctx context.Context, conn *ocppws.Conn, limit int64) error {
	inner, cancel := context.WithCancel(ctx)
	defer cancel()

	late := &lateCancel{
		Context: inner, cancel: cancel, asked: atomic.Int64{}, limit: limit,
	}

	long := []byte(strings.Repeat(letter, threeFragments))
	_ = conn.Write(late, long) //nolint:contextcheck // late wraps ctx.

	short, stop := context.WithTimeout(ctx, nextWrite)
	defer stop()

	return conn.Write(short, []byte(letter)) //nolint:wrapcheck // As it is.
}

// drain reads messages until the connection ends.
func drain(ctx context.Context, station *websocket.Conn) {
	for {
		_, _, err := station.Read(ctx)
		if err != nil {
			return
		}
	}
}

// A Write that ends between two fragments leaves a message without an end, so
// it must close the connection. Without that, the next Write waits for ever.
func TestConnWrite_endsBetweenFragments(t *testing.T) {
	t.Parallel()

	for limit := range int64(cancelPlaces) {
		t.Run(strconv.FormatInt(limit, decimal), func(t *testing.T) {
			t.Parallel()
			checkNextWrite(t, limit)
		})
	}
}

func checkNextWrite(t *testing.T, limit int64) {
	t.Helper()

	next := make(chan error, oneHandshake)
	server := httptest.NewServer(newHandler(acceptFirst,
		func(ctx context.Context, conn *ocppws.Conn) {
			next <- writeTwice(ctx, conn, limit)
		},
	))
	t.Cleanup(server.Close)

	station, _, err := dial(t, server, stationPath, dialOptions(ocpp201))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	station.SetReadLimit(longMessage)

	go drain(t.Context(), station)

	err = <-next
	if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the next Write waited: %v", err)
	}
}
