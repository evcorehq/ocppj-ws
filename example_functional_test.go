//go:build !unit && !integration

package ocppjws_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	ocppjws "github.com/evcorehq/ocppj-ws"
)

// The CSMS accepts known stations on OCPP 1.6 and echoes each message. A
// real caller hands the messages to an OCPP-J library and a session.
func ExampleHandler() {
	const oneMiB = 1 << 20

	known := map[string]bool{"CP001": true}

	accept := func(_ context.Context, h ocppjws.Handshake) (string, error) {
		if !known[h.Identity] {
			return "", &ocppjws.RefusalError{StatusCode: http.StatusNotFound}
		}

		if slices.Contains(h.Subprotocols, "ocpp1.6") {
			return "ocpp1.6", nil
		}

		return "", nil // No agreed subprotocol: the handler closes.
	}

	serve := func(ctx context.Context, conn *ocppjws.Conn) {
		for {
			message, err := conn.Read(ctx)
			if err != nil {
				return
			}

			err = conn.Write(ctx, message)
			if err != nil {
				return
			}
		}
	}

	server := httptest.NewServer(&ocppjws.Handler{
		Accept:       accept,
		Serve:        serve,
		ReadLimit:    oneMiB,
		PingInterval: time.Minute,
	})
	defer server.Close()

	// A station connects to the OCPP-J endpoint URL plus its identity.
	ctx := context.Background()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ocpp/CP001"

	//nolint:bodyclose,exhaustruct_v5 // No body after an upgrade.
	station, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		Subprotocols: []string{"ocpp1.6"},
	})
	if err != nil {
		fmt.Println(err)

		return
	}

	defer func() { _ = station.CloseNow() }()

	call := []byte(`[2,"1","Heartbeat",{}]`)
	_ = station.Write(ctx, websocket.MessageText, call)
	_, answer, _ := station.Read(ctx)

	fmt.Println(station.Subprotocol())
	fmt.Println(string(answer))
	// Output:
	// ocpp1.6
	// [2,"1","Heartbeat",{}]
}
