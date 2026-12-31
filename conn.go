package ocppws

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/coder/websocket"
)

const (
	// closeReasonBinary is the close reason when the station sends a
	// binary message.
	closeReasonBinary = "OCPP-J uses text messages"

	// StatusAbnormalClosure is the close code of a [CloseError] when the
	// connection dropped without a close frame (RFC 6455 section 7.1.5).
	// It is never sent on the wire.
	StatusAbnormalClosure = 1006

	// statusMessageTooBig is the close code that the Handler sends when a
	// message is larger than its ReadLimit (RFC 6455 section 7.4.1).
	statusMessageTooBig = 1009

	// closeReasonNotUTF8 is the close reason when the station sends text
	// that is not UTF-8.
	closeReasonNotUTF8 = "text is not UTF-8"

	// maxFrame is the size in bytes of the longest message that goes out in
	// one frame, and fragmentSize that of each fragment of a longer one.
	maxFrame     = 64 << 10
	fragmentSize = 16 << 10
)

// ErrBinaryMessage is returned by [Conn.Read] when the station sends a
// binary message. An OCPP-J message is JSON text in UTF-8 (OCPP-J 1.6,
// 2.0.1 and 2.1 section 4.1.2), so it travels in a text message. Read
// closes the connection with status 1003 Unsupported Data (RFC 6455
// section 7.4.1).
var ErrBinaryMessage = errors.New("ocppws: binary message")

// ErrMessageTooBig is returned by [Conn.Read] when the station sends a
// message larger than the ReadLimit of the [Handler]. Read closes the
// connection with status 1009 Message Too Big (RFC 6455 section 7.4.1), and
// the error also wraps a [*CloseError] with that code and no reason.
var ErrMessageTooBig = errors.New("ocppws: message too big")

// CloseError is the error that [Conn.Read] wraps when the connection is
// closed. Code and Reason come from the close frame (RFC 6455 section 7.1.5
// and 7.1.6). When the connection dropped without a close frame, Code is
// [StatusAbnormalClosure] and Reason is empty.
type CloseError struct {
	// Reason is the close reason, or "" when there is none.
	Reason string

	// Code is the close code, for example 1000 Normal Closure or 1001
	// Going Away (RFC 6455 section 7.4.1).
	Code int
}

// Error returns the close code and reason.
func (e *CloseError) Error() string {
	return fmt.Sprintf("ocppws: connection closed: %d %q", e.Code, e.Reason)
}

// Conn is an accepted WebSocket connection of one Charging Station. It
// moves text messages in both directions. It checks that their text is UTF-8,
// and nothing else.
//
// One goroutine may call Read while others call Write and Close.
type Conn struct {
	socket      *websocket.Conn
	identity    string
	subprotocol string
}

// Identity returns the Charging Station identity read from the URL path.
func (c *Conn) Identity() string {
	return c.identity
}

// Subprotocol returns the subprotocol that the CSMS picked, for example
// "ocpp1.6".
func (c *Conn) Subprotocol() string {
	return c.subprotocol
}

// Read returns the next text message from the station. It blocks until a
// message arrives, ctx ends or the connection closes. After an error the
// connection is closed, and every later call returns an error.
//
// When the connection is closed, the error wraps a [*CloseError] with the
// close code and reason. Get them with errors.AsType[*CloseError]. When the
// station sent a message larger than the ReadLimit, the error also wraps
// [ErrMessageTooBig].
//
// A text message that is not UTF-8 fails the connection (RFC 6455 section
// 8.1; OCPP-J 1.6, 2.0.1 and 2.1 section 4.1.2): Read closes it with status
// 1007 Invalid Frame Payload Data, and the error wraps a [*CloseError] with
// that code.
func (c *Conn) Read(ctx context.Context) ([]byte, error) {
	messageType, message, err := c.socket.Read(ctx)
	if errors.Is(err, websocket.ErrMessageTooBig) {
		return nil, fmt.Errorf("ocppws: read: %w: %w", ErrMessageTooBig,
			&CloseError{Reason: "", Code: statusMessageTooBig})
	}

	if err != nil {
		return nil, fmt.Errorf("ocppws: read: %w: %w", closeError(err), err)
	}

	if messageType != websocket.MessageText {
		_ = c.socket.Close(websocket.StatusUnsupportedData, closeReasonBinary)

		return nil, ErrBinaryMessage
	}

	if !utf8.Valid(message) {
		const status = websocket.StatusInvalidFramePayloadData

		_ = c.socket.Close(status, closeReasonNotUTF8)

		return nil, fmt.Errorf("ocppws: read: %w",
			&CloseError{Reason: closeReasonNotUTF8, Code: int(status)})
	}

	return message, nil
}

// Write sends message to the station as one text message. It does not
// check the content.
//
// A message above 64 KiB goes out in fragments, so that the answer to a ping of
// a slow station does not wait for the whole message: "Control frames [...] MAY
// be injected in the middle of a fragmented message" (RFC 6455 section 5.4).
//
// Write blocks while the station does not read and the buffers of the network
// are full. Give ctx a deadline: when it ends, Write closes the connection and
// returns an error.
func (c *Conn) Write(ctx context.Context, message []byte) error {
	write := c.writeFrame
	if len(message) > maxFrame {
		write = c.writeFragments
	}

	err := write(ctx, message)
	if err != nil {
		return fmt.Errorf("ocppws: write: %w", err)
	}

	return nil
}

// Close closes the connection with the close code and reason (RFC 6455
// section 7.1.2), for example 1000 Normal Closure, 1001 Going Away or 1008
// Policy Violation (section 7.4.1). The code must be one that an endpoint
// may send (section 7.4.1 and 7.4.2), and the reason at most 123 bytes of
// UTF-8 (section 5.5). Close waits up to 5 seconds for the station's close
// frame.
func (c *Conn) Close(code int, reason string) error {
	err := c.socket.Close(websocket.StatusCode(code), reason)
	if err != nil {
		return fmt.Errorf("ocppws: close: %w", err)
	}

	return nil
}

// writeFrame sends message in one frame.
func (c *Conn) writeFrame(ctx context.Context, message []byte) error {
	//nolint:wrapcheck // Write wraps it.
	return c.socket.Write(ctx, websocket.MessageText, message)
}

// writeFragments sends message in frames of fragmentSize.
func (c *Conn) writeFragments(ctx context.Context, message []byte) error {
	writer, err := c.socket.Writer(ctx, websocket.MessageText)
	if err != nil {
		return err //nolint:wrapcheck // Write wraps it.
	}

	for fragment := range slices.Chunk(message, fragmentSize) {
		_, err = writer.Write(fragment)
		if err != nil {
			break
		}
	}

	if err == nil {
		err = writer.Close()
	}

	if err != nil {
		// No other message may start before the last fragment of this one
		// (RFC 6455 section 5.4), so the connection is of no more use. CloseNow
		// waits for a Close that is under way, and Write must end with ctx.
		go func() { _ = c.socket.CloseNow() }()
	}

	return err //nolint:wrapcheck // Write wraps it.
}

// closeError returns the close code and reason of err, or
// StatusAbnormalClosure when err holds no close frame.
func closeError(err error) *CloseError {
	if frame, ok := errors.AsType[websocket.CloseError](err); ok {
		return &CloseError{Reason: frame.Reason, Code: int(frame.Code)}
	}

	return &CloseError{Reason: "", Code: StatusAbnormalClosure}
}
