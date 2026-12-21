//go:build !unit && !integration

package ocppjws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

const (
	servePathPrefix    = "/ocpp/"
	serveIdentity      = "CP001"
	serveOCPP16        = "ocpp1.6"
	serveHeaderUpgrade = "Upgrade"
	serveWebSocket     = "websocket"
	serveNoCall        = 0
	serveOneCall       = 1
)

// FuzzServeHTTP checks the opening handshake (RFC 6455 section 4.2.1;
// OCPP-J 1.6 section 3.1 and 3.2) with any path and handshake headers. The
// recorder cannot be hijacked, so no upgrade completes. The Handler must
// call Accept only for a WebSocket upgrade with an identity, hand it the
// identity of the path, and never answer 2xx.
func FuzzServeHTTP(f *testing.F) {
	f.Add(serveIdentity, serveHeaderUpgrade, serveWebSocket, "ocpp1.6, ocpp1.5")
	f.Add("RDAM%20123", "keep-alive, Upgrade", "WebSocket", "")
	f.Add("", serveHeaderUpgrade, serveWebSocket, serveOCPP16)
	f.Add("CP%FF", serveHeaderUpgrade, serveWebSocket, serveOCPP16)
	f.Add(serveIdentity, "close", "h2c", ",,")

	f.Fuzz(func(t *testing.T, segment, connection, upgrade, offer string) {
		location, err := url.Parse(servePathPrefix + segment)
		if err != nil {
			return
		}

		request := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/", http.NoBody)
		request.URL = location
		request.Header.Set("Connection", connection)
		request.Header.Set(serveHeaderUpgrade, upgrade)
		request.Header.Set("Sec-WebSocket-Protocol", offer)
		request.Header.Set("Sec-WebSocket-Version", "13")
		request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")

		var seen []Handshake

		handler := &Handler{
			Accept: func(_ context.Context, h Handshake) (string, error) {
				seen = append(seen, h)

				return Negotiate(h.Subprotocols, []string{serveOCPP16}), nil
			},
			Serve:        func(context.Context, *Conn) {},
			ReadLimit:    noLimit,
			PingInterval: noLimit,
			mu:           sync.Mutex{},
			sockets:      nil,
			serving:      sync.WaitGroup{},
			closing:      false,
		}

		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		checkFuzzAnswer(t, request, recorder.Code, seen)
	})
}

func checkFuzzAnswer(
	t *testing.T,
	request *http.Request,
	status int,
	seen []Handshake,
) {
	t.Helper()

	if status < http.StatusBadRequest {
		t.Errorf("status = %d, want 4xx or 5xx without a hijack", status)
	}

	identity := identityFromPath(request.URL)
	if !isUpgrade(request) || identity == "" {
		if len(seen) > serveNoCall {
			t.Errorf("Accept called for %q, want no call", request.URL)
		}

		return
	}

	if len(seen) != serveOneCall || seen[serveNoCall].Identity != identity {
		t.Errorf("Accept got %+v, want one call with identity %q",
			seen, identity)
	}
}
