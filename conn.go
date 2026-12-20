package ocppjws

import (
	"context"
	"errors"
	"fmt"

	"github.com/coder/websocket"
)

// closeReasonBinary is the close reason when the station sends a binary
// message.
const closeReasonBinary = "OCPP-J uses text messages"

// ErrBinaryMessage is returned by [Conn.Read] when the station sends a
// binary message. An OCPP-J message is JSON text in UTF-8 (OCPP-J 1.6,
// 2.0.1 and 2.1 section 4.1.2), so it travels in a text message. Read
// closes the connection with status 1003 Unsupported Data (RFC 6455
// section 7.4.1).
var ErrBinaryMessage = errors.New("ocppjws: binary message")

// Conn is an accepted WebSocket connection of one Charging Station. It
// moves text messages in both directions and does not read them.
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
func (c *Conn) Read(ctx context.Context) ([]byte, error) {
	messageType, message, err := c.socket.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("ocppjws: read: %w", err)
	}

	if messageType != websocket.MessageText {
		_ = c.socket.Close(websocket.StatusUnsupportedData, closeReasonBinary)

		return nil, ErrBinaryMessage
	}

	return message, nil
}

// Write sends message to the station as one text message. It does not
// check the content.
func (c *Conn) Write(ctx context.Context, message []byte) error {
	err := c.socket.Write(ctx, websocket.MessageText, message)
	if err != nil {
		return fmt.Errorf("ocppjws: write: %w", err)
	}

	return nil
}

// Close closes the connection with status 1000 Normal Closure (RFC 6455
// section 7.4.1).
func (c *Conn) Close() error {
	err := c.socket.Close(websocket.StatusNormalClosure, "")
	if err != nil {
		return fmt.Errorf("ocppjws: close: %w", err)
	}

	return nil
}
