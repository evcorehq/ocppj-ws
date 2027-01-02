//go:build !unit && !integration

package ocppws_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// deflate is the name of the compression extension (RFC 7692, section 7).
const deflate = "permessage-deflate"

// The answer to an offer that the Handler takes: every message is compressed
// on its own.
const deflated = deflate +
	"; client_no_context_takeover; server_no_context_takeover"

// A server MUST decline an offer with a parameter that it does not know, with a
// wrong value, or with the same parameter twice (RFC 7692, section 7.1). It
// takes server_max_window_bits only when it repeats it (section 7.1.2.1).
func TestHandlerCompressionOffers(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(newHandler(acceptFirst, echo))
	t.Cleanup(server.Close)

	for name, test := range compressionOffers() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := extensionsFor(t, server, test.offers); got != test.want {
				t.Errorf("answer to %q: got %q, want %q",
					test.offers, got, test.want)
			}
		})
	}
}

// offered is the value of each Sec-WebSocket-Extensions header of a station,
// and the answer of the Handler.
type offered struct {
	offers []string
	want   string
}

// compressionOffers returns the offers of the tests.
func compressionOffers() map[string]offered {
	const (
		bits   = "; client_max_window_bits"
		client = "; client_no_context_takeover"
		limit  = "; server_max_window_bits"
	)

	return map[string]offered{
		"none":                 {nil, ""},
		"plain":                {[]string{deflate}, deflated},
		"window of the client": {[]string{deflate + bits}, deflated},
		"window of 8 bits":     {[]string{deflate + bits + "=8"}, deflated},
		"window of 15 bits":    {[]string{deflate + bits + "=15"}, deflated},
		"quoted window": {
			[]string{deflate + bits + `="10"`}, deflated,
		},
		"space before the sign": {
			[]string{deflate + bits + " =10"}, deflated,
		},
		"both without takeover":   {[]string{deflated}, deflated},
		"another extension first": {[]string{"x-foo, " + deflate}, deflated},
		"another line":            {[]string{"x-foo", deflate}, deflated},
		"comma in a value": {
			[]string{`x-foo; a="b, c", ` + deflate}, deflated,
		},
		"offer in a quoted value": {
			[]string{`x-foo; a="b, ` + deflate + `, c"`}, "",
		},
		"another extension":        {[]string{"x-foo"}, ""},
		"window of 7 bits":         {[]string{deflate + bits + "=7"}, ""},
		"window of 16 bits":        {[]string{deflate + bits + "=16"}, ""},
		"window that is no number": {[]string{deflate + bits + "=abc"}, ""},
		"window with a zero":       {[]string{deflate + bits + "=010"}, ""},
		"empty window":             {[]string{deflate + bits + `=""`}, ""},
		"window twice": {
			[]string{deflate + bits + bits + "=10"}, "",
		},
		"parameter twice":        {[]string{deflate + client + client}, ""},
		"parameter with a value": {[]string{deflate + client + "=1"}, ""},
		"unknown parameter":      {[]string{deflate + "; foo"}, ""},
		"window of the server":   {[]string{deflate + limit + "=10"}, ""},
		"largest of the server":  {[]string{deflate + limit + "=15"}, ""},
		"second offer": {
			[]string{deflate + limit + "=15, " + deflate}, deflated,
		},
		"second offer, first one wrong": {
			[]string{deflate + client + client + ", " + deflate}, deflated,
		},
	}
}

// extensionsFor opens a WebSocket with the offers, and returns the extensions
// that the Handler takes.
func extensionsFor(
	t *testing.T, server *httptest.Server, offers []string,
) string {
	t.Helper()

	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodGet, server.URL+"/ocpp/CP001", nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	request.Header = http.Header{
		"Connection":               {"Upgrade"},
		"Upgrade":                  {"websocket"},
		"Sec-Websocket-Version":    {"13"},
		"Sec-Websocket-Key":        {"dGhlIHNhbXBsZSBub25jZQ=="},
		"Sec-Websocket-Protocol":   {ocpp201},
		"Sec-Websocket-Extensions": offers,
	}

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf(formatStatus, response.StatusCode,
			http.StatusSwitchingProtocols)
	}

	return response.Header.Get("Sec-WebSocket-Extensions")
}
