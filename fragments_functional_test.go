//go:build !unit && !integration

package ocppws_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evcorehq/ocppws"
)

const (
	// longMessage does not fit in the buffers of the network, so the end of
	// it goes out only after the station read the start.
	longMessage = 32 << 20
	// oneFrame is the size of the longest message in one frame.
	oneFrame = 64 << 10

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
