//go:build !unit && !integration

package ocppws_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/evcorehq/ocppws"
)

const (
	testTimeout  = 5 * time.Second
	pingInterval = 50 * time.Millisecond

	identity    = "CP001"
	stationPath = "/ocpp/" + identity
	ocpp16      = "ocpp1.6"
	ocpp201     = "ocpp2.0.1"

	smallLimit   = 16
	oneMiB       = 1 << 20
	pingsToWait  = 4
	outsideHTTP  = 600
	binaryByte   = 0x01
	oneHandshake = 1
	oneByte      = 1
	writers      = 16

	defaultLimit = 0
	noPing       = 0

	headerUpgrade   = "Upgrade"
	headerWebSocket = "websocket"

	reasonRefused = "station refused"
	reasonBye     = "bye"

	formatStatus      = "status = %d, want %d"
	formatCloseStatus = "close status = %v, want %v"
	formatDial        = "Dial: %v"
	formatWrite       = "Write: %v"
	emptyArray        = "[]"
)

var errBroken = errors.New("broken store")

func acceptFirst(_ context.Context, h ocppws.Handshake) (string, error) {
	for _, subprotocol := range h.Subprotocols {
		return subprotocol, nil
	}

	return "", nil
}

func echo(ctx context.Context, conn *ocppws.Conn) {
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

func newHandler(
	accept ocppws.AcceptFunc,
	serve ocppws.ServeFunc,
) *ocppws.Handler {
	return &ocppws.Handler{
		Accept:       accept,
		Serve:        serve,
		ReadLimit:    defaultLimit,
		PingInterval: noPing,
	}
}

func refuseWith(err error) ocppws.AcceptFunc {
	return func(context.Context, ocppws.Handshake) (string, error) {
		return "", err
	}
}

func dialOptions(subprotocols ...string) *websocket.DialOptions {
	return &websocket.DialOptions{
		HTTPClient:           nil,
		HTTPHeader:           nil,
		Host:                 "",
		Subprotocols:         subprotocols,
		CompressionMode:      websocket.CompressionDisabled,
		CompressionThreshold: defaultLimit,
		OnPingReceived:       nil,
		OnPongReceived:       nil,
	}
}

// facts holds what a Conn tells about itself.
type facts struct {
	identity    string
	subprotocol string
}

// answer holds the HTTP answer to an opening handshake.
type answer struct {
	header http.Header
	status int
}

// dial connects a test station.
func dial(
	t *testing.T,
	server *httptest.Server,
	path string,
	options *websocket.DialOptions,
) (*websocket.Conn, answer, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	url := "ws" + strings.TrimPrefix(server.URL, "http") + path

	conn, response, err := websocket.Dial(ctx, url, options)

	var got answer
	if response != nil {
		got = answer{header: response.Header, status: response.StatusCode}

		if response.Body != nil {
			_ = response.Body.Close()
		}
	}

	if conn != nil {
		t.Cleanup(func() { _ = conn.CloseNow() })
	}

	//nolint:wrapcheck // The tests inspect the error that Dial returns.
	return conn, got, err
}

func get(
	t *testing.T,
	server *httptest.Server,
	header http.Header,
) answer {
	t.Helper()

	request, err := http.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		server.URL+stationPath,
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	request.Header = header

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}

	_ = response.Body.Close()

	return answer{header: response.Header, status: response.StatusCode}
}

func TestHandlerRefusesPlainHTTP(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(newHandler(acceptFirst, echo))
	defer server.Close()

	response := get(t, server, http.Header{})

	if response.status != http.StatusUpgradeRequired {
		t.Errorf(formatStatus, response.status, http.StatusUpgradeRequired)
	}

	if got := response.header.Get(headerUpgrade); got != headerWebSocket {
		t.Errorf("Upgrade header = %q, want %q", got, headerWebSocket)
	}
}

// A request that breaks RFC 6455 section 4.2 never reaches Accept: Accept can
// end the open connection of the station.
func TestHandlerBrokenHandshake(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		header, value string
		status        int
	}{
		"no key": {"Sec-WebSocket-Key", "", http.StatusBadRequest},
		"wrong version": {
			"Sec-WebSocket-Version", "8", http.StatusBadRequest,
		},
		"foreign Origin": {
			"Origin", "https://other.example.com", http.StatusForbidden,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			header := handshakeHeader()
			header.Set(test.header, test.value)

			checkNotAsked(t, header, test.status)
		})
	}
}

// handshakeHeader returns the header of a good handshake.
func handshakeHeader() http.Header {
	header := http.Header{}
	header.Set("Connection", headerUpgrade)
	header.Set(headerUpgrade, headerWebSocket)
	header.Set("Sec-WebSocket-Version", "13")
	header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	header.Set("Sec-WebSocket-Protocol", ocpp16)

	return header
}

// A WebSocket handshake is a GET (RFC 6455 section 4.1).
func TestHandlerWrongMethod(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(newHandler(acceptFirst, echo))
	defer server.Close()

	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+stationPath, http.NoBody,
	)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	request.Header = handshakeHeader()

	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}

	_ = response.Body.Close()

	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf(
			formatStatus, response.StatusCode, http.StatusMethodNotAllowed,
		)
	}
}

// checkNotAsked fails the test unless a request with header gets status and
// does not reach Accept.
func checkNotAsked(t *testing.T, header http.Header, status int) {
	t.Helper()

	var asked atomic.Bool

	accept := func(context.Context, ocppws.Handshake) (string, error) {
		asked.Store(true)

		return ocpp16, nil
	}

	server := httptest.NewServer(newHandler(accept, echo))
	defer server.Close()

	response := get(t, server, header)

	if response.status != status {
		t.Errorf(formatStatus, response.status, status)
	}

	if asked.Load() {
		t.Error("Accept was called")
	}
}

// refusedCase is a request that the Handler answers before the upgrade.
type refusedCase struct {
	handler *ocppws.Handler
	name    string
	path    string
	want    int
}

func TestHandlerStatusBeforeUpgrade(t *testing.T) {
	t.Parallel()

	for _, test := range refusedCases() {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			checkRefused(t, test.handler, test.path, test.want)
		})
	}
}

func refusedCases() []refusedCase {
	pickOther := func(context.Context, ocppws.Handshake) (string, error) {
		return ocpp201, nil
	}

	return []refusedCase{
		{
			name:    "no identity",
			handler: newHandler(acceptFirst, echo),
			path:    "/ocpp/",
			want:    http.StatusNotFound,
		},
		{
			name:    "no path",
			handler: newHandler(acceptFirst, echo),
			path:    "",
			want:    http.StatusNotFound,
		},
		{
			name:    "no Accept",
			handler: newHandler(nil, echo),
			path:    stationPath,
			want:    http.StatusInternalServerError,
		},
		{
			name:    "no Serve",
			handler: newHandler(acceptFirst, nil),
			path:    stationPath,
			want:    http.StatusInternalServerError,
		},
		{
			name: "refusal",
			handler: newHandler(refuseWith(&ocppws.RefusalError{
				StatusCode: http.StatusUnauthorized,
			}), echo),
			path: stationPath,
			want: http.StatusUnauthorized,
		},
		{
			name: "refusal with a status outside 4xx and 5xx",
			handler: newHandler(refuseWith(&ocppws.RefusalError{
				StatusCode: http.StatusOK,
			}), echo),
			path: stationPath,
			want: http.StatusInternalServerError,
		},
		{
			name:    "other error",
			handler: newHandler(refuseWith(errBroken), echo),
			path:    stationPath,
			want:    http.StatusInternalServerError,
		},
		{
			name:    "subprotocol not offered",
			handler: newHandler(pickOther, echo),
			path:    stationPath,
			want:    http.StatusInternalServerError,
		},
	}
}

func checkRefused(
	t *testing.T,
	handler *ocppws.Handler,
	path string,
	want int,
) {
	t.Helper()

	server := httptest.NewServer(handler)
	defer server.Close()

	_, response, err := dial(t, server, path, dialOptions(ocpp16))
	if err == nil {
		t.Fatal("Dial: got no error, want a refused handshake")
	}

	if response.status != want {
		t.Errorf(formatStatus, response.status, want)
	}
}

func TestHandlerHandshakeFacts(t *testing.T) {
	t.Parallel()

	got := make(chan ocppws.Handshake, oneHandshake)
	record := func(ctx context.Context, h ocppws.Handshake) (string, error) {
		got <- h

		return acceptFirst(ctx, h)
	}

	server := httptest.NewServer(newHandler(record, echo))
	defer server.Close()

	options := dialOptions(ocpp201, ocpp16)
	options.HTTPHeader = http.Header{}
	options.HTTPHeader.Set("Authorization", "Basic Q1AwMDE6c2VjcmV0")
	options.CompressionMode = websocket.CompressionNoContextTakeover
	options.Host = "operator-a.example.com"

	conn, response, err := dial(t, server, "/ocpp/RDAM%20123", options)
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	handshake := <-got
	checkPlainHandshake(t, handshake)

	if handshake.Host != options.Host {
		t.Errorf("Host = %q, want %q", handshake.Host, options.Host)
	}

	if conn.Subprotocol() != ocpp201 {
		t.Errorf("subprotocol = %q, want %q", conn.Subprotocol(), ocpp201)
	}

	// RFC 7692; OCPP-J 2.1 section 3.4: the CSMS SHALL support it.
	extensions := response.header.Get("Sec-WebSocket-Extensions")
	if !strings.Contains(extensions, "permessage-deflate") {
		t.Errorf("Sec-WebSocket-Extensions = %q, want permessage-deflate",
			extensions)
	}
}

func checkPlainHandshake(t *testing.T, handshake ocppws.Handshake) {
	t.Helper()

	if handshake.Identity != "RDAM 123" {
		t.Errorf("Identity = %q, want %q", handshake.Identity, "RDAM 123")
	}

	want := []string{ocpp201, ocpp16}
	if !slices.Equal(handshake.Subprotocols, want) {
		t.Errorf("Subprotocols = %q, want %q", handshake.Subprotocols, want)
	}

	if handshake.Authorization != "Basic Q1AwMDE6c2VjcmV0" {
		t.Errorf("Authorization = %q", handshake.Authorization)
	}

	if handshake.TLS != nil || handshake.ClientCertificate != nil {
		t.Error("TLS facts set on a plain connection")
	}
}

func TestHandlerTLSFacts(t *testing.T) {
	t.Parallel()

	got := make(chan ocppws.Handshake, oneHandshake)
	record := func(ctx context.Context, h ocppws.Handshake) (string, error) {
		got <- h

		return acceptFirst(ctx, h)
	}

	server := httptest.NewUnstartedServer(newHandler(record, echo))
	server.TLS = &tls.Config{ //nolint:exhaustruct_v5 // Only these matter.
		ClientAuth: tls.RequestClientCert,
		MinVersion: tls.VersionTLS12,
	}
	server.StartTLS()

	defer server.Close()

	transport, ok := server.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatal("test server client has no *http.Transport")
	}

	transport.TLSClientConfig.Certificates = []tls.Certificate{
		newClientCertificate(t),
	}

	options := dialOptions(ocpp16)
	options.HTTPClient = server.Client()

	_, _, err := dial(t, server, stationPath, options)
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	handshake := <-got

	if handshake.TLS == nil {
		t.Fatal("TLS = nil on a wss connection")
	}

	if handshake.ClientCertificate == nil {
		t.Fatal("ClientCertificate = nil, want the station's certificate")
	}

	commonName := handshake.ClientCertificate.Subject.CommonName
	if commonName != identity {
		t.Errorf("certificate CN = %q, want %q", commonName, identity)
	}
}

func TestHandlerClosesWithoutAgreedSubprotocol(t *testing.T) {
	t.Parallel()

	served := make(chan struct{}, oneHandshake)
	agreeToNone := func(context.Context, ocppws.Handshake) (string, error) {
		return "", nil
	}
	serve := func(context.Context, *ocppws.Conn) { served <- struct{}{} }

	server := httptest.NewServer(newHandler(agreeToNone, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions("ocpp1.2"))
	if err != nil {
		t.Fatalf("Dial: %v (OCPP-J 1.6 section 3.2: the handshake completes)",
			err)
	}

	if conn.Subprotocol() != "" {
		t.Errorf("subprotocol = %q, want none", conn.Subprotocol())
	}

	_, _, err = conn.Read(t.Context())

	status := websocket.CloseStatus(err)
	if status != websocket.StatusProtocolError {
		t.Errorf(formatCloseStatus, status, websocket.StatusProtocolError)
	}

	select {
	case <-served:
		t.Error("Serve was called without an agreed subprotocol")
	default:
	}
}

func TestConnMovesTextBothWays(t *testing.T) {
	t.Parallel()

	got := make(chan facts, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		got <- facts{identity: conn.Identity(), subprotocol: conn.Subprotocol()}

		echo(ctx, conn)
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	// Not valid OCPP-J on purpose: the transport does not read the text.
	message := `[2,"19223201","BootNotification",{"not":"checked"`

	err = conn.Write(t.Context(), websocket.MessageText, []byte(message))
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	messageType, answer, err := conn.Read(t.Context())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}

	if messageType != websocket.MessageText || string(answer) != message {
		t.Errorf("got %v %q, want text %q", messageType, answer, message)
	}

	if conn := <-got; conn != (facts{identity: identity, subprotocol: ocpp16}) {
		t.Errorf("Identity, Subprotocol = %+v, want CP001, ocpp1.6", conn)
	}
}

func TestConnRefusesBinaryMessage(t *testing.T) {
	t.Parallel()

	readErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, err := conn.Read(ctx)
		readErr <- err
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	err = conn.Write(t.Context(), websocket.MessageBinary, []byte{binaryByte})
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	// The client reads first, so it answers the close handshake.
	_, _, err = conn.Read(t.Context())

	status := websocket.CloseStatus(err)
	if status != websocket.StatusUnsupportedData {
		t.Errorf(formatCloseStatus, status, websocket.StatusUnsupportedData)
	}

	err = <-readErr
	if !errors.Is(err, ocppws.ErrBinaryMessage) {
		t.Errorf("Read error = %v, want ErrBinaryMessage", err)
	}
}

// RFC 6455 section 8.1: text that is not UTF-8 fails the connection.
func TestConnRefusesTextThatIsNotUTF8(t *testing.T) {
	t.Parallel()

	readErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, err := conn.Read(ctx)
		readErr <- err
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	err = conn.Write(t.Context(), websocket.MessageText, []byte("\xff"))
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	_, _, err = conn.Read(t.Context())

	const want = websocket.StatusInvalidFramePayloadData

	status := websocket.CloseStatus(err)
	if status != want {
		t.Errorf(formatCloseStatus, status, want)
	}

	closed, ok := errors.AsType[*ocppws.CloseError](<-readErr)
	if !ok || closed.Code != int(want) {
		t.Errorf("Read error = %v, want a CloseError with 1007", closed)
	}
}

func TestConnWriteAfterClose(t *testing.T) {
	t.Parallel()

	writeErr := make(chan error, oneHandshake)
	closeErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_ = conn.Close(int(websocket.StatusPolicyViolation), reasonRefused)

		err := conn.Write(ctx, []byte(emptyArray))
		writeErr <- err

		err = conn.Close(int(websocket.StatusNormalClosure), "")
		closeErr <- err
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	_, _, err = conn.Read(t.Context())

	var frame websocket.CloseError
	if !errors.As(err, &frame) ||
		frame.Code != websocket.StatusPolicyViolation ||
		frame.Reason != reasonRefused {
		t.Errorf("close = %v, want 1008 %q", err, reasonRefused)
	}

	if <-writeErr == nil {
		t.Error("Write after Close: got no error")
	}

	if <-closeErr == nil {
		t.Error("second Close: got no error")
	}
}

// One goroutine may call Read while others call Write (Conn godoc): many
// writers on one Conn at once each deliver one whole text message.
func TestConnConcurrentWrites(t *testing.T) {
	t.Parallel()

	writeErrs := make(chan error, writers)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		writeAtOnce(ctx, conn, writeErrs)

		_, _ = conn.Read(ctx)
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	conn.SetReadLimit(oneMiB)

	got := readAll(t, conn, writers)

	for err := range writeErrs {
		if err != nil {
			t.Errorf(formatWrite, err)
		}
	}

	slices.Sort(got)

	want := writerMessages()
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Errorf("station read %q, want %q", got, want)
	}
}

// writeAtOnce writes writerMessages on conn, each from its own goroutine,
// all at once, and sends each Write error to errs, then closes it.
func writeAtOnce(ctx context.Context, conn *ocppws.Conn, errs chan<- error) {
	var group sync.WaitGroup

	for _, message := range writerMessages() {
		group.Go(func() { errs <- conn.Write(ctx, []byte(message)) })
	}

	group.Wait()
	close(errs)
}

// writerMessages returns one message per writer: its number. The last one is
// long, so that it goes out in fragments.
func writerMessages() []string {
	messages := make([]string, writers)
	for writer := range messages {
		messages[writer] = strconv.Itoa(writer)
	}

	return append(messages[oneByte:],
		strings.Repeat(letter, oneFrame+oneFrame))
}

// readAll reads count text messages as a station.
func readAll(t *testing.T, conn *websocket.Conn, count int) []string {
	t.Helper()

	got := make([]string, count)

	for index := range got {
		_, message, err := conn.Read(t.Context())
		if err != nil {
			t.Fatalf("Read: %v", err)
		}

		got[index] = string(message)
	}

	return got
}

func TestHandlerReadLimit(t *testing.T) {
	t.Parallel()

	readErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, err := conn.Read(ctx)
		readErr <- err
	}

	handler := newHandler(acceptFirst, serve)
	handler.ReadLimit = smallLimit

	server := httptest.NewServer(handler)
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	tooBig := []byte(strings.Repeat(letter, smallLimit+oneByte))

	err = conn.Write(t.Context(), websocket.MessageText, tooBig)
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	_, _, err = conn.Read(t.Context())

	status := websocket.CloseStatus(err)
	if status != websocket.StatusMessageTooBig {
		t.Errorf(formatCloseStatus, status, websocket.StatusMessageTooBig)
	}

	// RFC 6455 section 7.4.1: 1009 Message Too Big.
	err = <-readErr
	if !errors.Is(err, ocppws.ErrMessageTooBig) {
		t.Errorf("Read error = %v, want ErrMessageTooBig", err)
	}

	closed, ok := errors.AsType[*ocppws.CloseError](err)
	if !ok || closed.Code != int(websocket.StatusMessageTooBig) {
		t.Errorf("Read error = %v, want a CloseError with code 1009", err)
	}
}

func TestHandlerDefaultReadLimit(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(newHandler(acceptFirst, echo))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	conn.SetReadLimit(oneMiB + oneMiB)

	// 1 MiB fits the default limit; one byte more does not.
	fits := []byte(strings.Repeat(letter, oneMiB))

	err = conn.Write(t.Context(), websocket.MessageText, fits)
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	_, answer, err := conn.Read(t.Context())
	if err != nil || len(answer) != len(fits) {
		t.Fatalf("Read: %d bytes, %v; want %d bytes", len(answer), err, oneMiB)
	}

	err = conn.Write(t.Context(), websocket.MessageText, append(fits, 'x'))
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	_, _, err = conn.Read(t.Context())

	status := websocket.CloseStatus(err)
	if status != websocket.StatusMessageTooBig {
		t.Errorf(formatCloseStatus, status, websocket.StatusMessageTooBig)
	}
}

func TestHandlerClosesWhenServeReturns(t *testing.T) {
	t.Parallel()

	serve := func(context.Context, *ocppws.Conn) {}

	// The first ping is due long after Serve returns, so the pinger stops
	// on the end of the connection.
	handler := newHandler(acceptFirst, serve)
	handler.PingInterval = time.Minute

	server := httptest.NewServer(handler)
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	_, _, err = conn.Read(t.Context())

	status := websocket.CloseStatus(err)
	if status != websocket.StatusNormalClosure {
		t.Errorf(formatCloseStatus, status, websocket.StatusNormalClosure)
	}
}

// A ping that waits for its pong when Serve returns does not break the closing
// handshake (RFC 6455 section 7.1.2).
func TestHandlerClosesDuringPing(t *testing.T) {
	t.Parallel()

	pinged := make(chan struct{})
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, _ = conn.Read(ctx)

		<-pinged
	}

	handler := newHandler(acceptFirst, serve)
	handler.PingInterval = pingInterval

	server := httptest.NewServer(handler)
	defer server.Close()

	options := dialOptions(ocpp16)
	options.OnPingReceived = func(context.Context, []byte) bool {
		close(pinged)

		return true
	}

	conn, _, err := dial(t, server, stationPath, options)
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	// Serve no longer reads, so nobody takes the pong.
	err = conn.Write(t.Context(), websocket.MessageText, []byte(emptyArray))
	if err != nil {
		t.Fatalf(formatWrite, err)
	}

	status := readClose(t, conn)
	if status != websocket.StatusNormalClosure {
		t.Errorf(formatCloseStatus, status, websocket.StatusNormalClosure)
	}
}

func TestHandlerPingKeepsAnsweringStation(t *testing.T) {
	t.Parallel()

	handler := newHandler(acceptFirst, echo)
	handler.PingInterval = pingInterval

	server := httptest.NewServer(handler)
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	// The client answers pings while it reads. It sends a message and reads
	// the echo for several ping intervals, and the connection stays open.
	deadline := time.Now().Add(pingsToWait * pingInterval)
	for time.Now().Before(deadline) {
		err = conn.Write(t.Context(), websocket.MessageText, []byte(emptyArray))
		if err != nil {
			t.Fatalf(formatWrite, err)
		}

		_, _, err = conn.Read(t.Context())
		if err != nil {
			t.Fatalf("Read: %v, want the echo", err)
		}
	}
}

func TestHandlerPingDropsSilentStation(t *testing.T) {
	t.Parallel()

	served := make(chan struct{})
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		defer close(served)

		echo(ctx, conn)
	}

	handler := newHandler(acceptFirst, serve)
	handler.PingInterval = pingInterval

	server := httptest.NewServer(handler)
	defer server.Close()

	// The client never reads, so it never answers a ping.
	_, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	select {
	case <-served:
	case <-time.After(testTimeout):
		t.Fatal("Serve still runs: the silent station was not dropped")
	}
}

func TestRefusalError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		want   string
		status int
	}{
		{"ocppws: connection refused: Not Found", http.StatusNotFound},
		{"ocppws: connection refused: Internal Server Error", defaultLimit},
		{"ocppws: connection refused: Internal Server Error", outsideHTTP},
	}

	for _, test := range tests {
		refusal := &ocppws.RefusalError{StatusCode: test.status}
		if got := refusal.Error(); got != test.want {
			t.Errorf("RefusalError{%d}.Error() = %q, want %q",
				test.status, got, test.want)
		}
	}
}

func newClientCertificate(t *testing.T) tls.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	template := &x509.Certificate{ //nolint:exhaustruct_v5 // Only these matter.
		SerialNumber: big.NewInt(oneByte),
		//nolint:exhaustruct_v5 // The common name is enough.
		Subject:     pkix.Name{CommonName: identity},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	der, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		&key.PublicKey,
		key,
	)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}

	//nolint:exhaustruct_v5 // A certificate and its key are enough for TLS.
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestConnReadReportsStationClose(t *testing.T) {
	t.Parallel()

	readErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, err := conn.Read(ctx)
		readErr <- err
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	err = conn.Close(websocket.StatusGoingAway, reasonBye)
	if err != nil {
		t.Fatalf("Close: %v", err)
	}

	checkCloseError(t, <-readErr, int(websocket.StatusGoingAway), reasonBye)
}

func TestConnReadReportsDrop(t *testing.T) {
	t.Parallel()

	readErr := make(chan error, oneHandshake)
	serve := func(ctx context.Context, conn *ocppws.Conn) {
		_, err := conn.Read(ctx)
		readErr <- err
	}

	server := httptest.NewServer(newHandler(acceptFirst, serve))
	defer server.Close()

	conn, _, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err != nil {
		t.Fatalf(formatDial, err)
	}

	// No close frame: the TCP connection just ends.
	_ = conn.CloseNow()

	checkCloseError(t, <-readErr, ocppws.StatusAbnormalClosure, "")
}

func checkCloseError(t *testing.T, err error, code int, reason string) {
	t.Helper()

	closeErr, ok := errors.AsType[*ocppws.CloseError](err)
	if !ok {
		t.Fatalf("Read error = %v, want a *CloseError", err)
	}

	if closeErr.Code != code || closeErr.Reason != reason {
		t.Errorf("CloseError = %d %q, want %d %q",
			closeErr.Code, closeErr.Reason, code, reason)
	}

	want := fmt.Sprintf("ocppws: connection closed: %d %q", code, reason)
	if closeErr.Error() != want {
		t.Errorf("Error() = %q, want %q", closeErr.Error(), want)
	}
}

func TestHandlerUnauthorizedAsksForBasic(t *testing.T) {
	t.Parallel()

	refuse := refuseWith(&ocppws.RefusalError{
		StatusCode: http.StatusUnauthorized,
	})

	server := httptest.NewServer(newHandler(refuse, echo))
	defer server.Close()

	_, response, err := dial(t, server, stationPath, dialOptions(ocpp16))
	if err == nil {
		t.Fatal("Dial: got no error, want a refused handshake")
	}

	want := `Basic realm="OCPP", charset="UTF-8"`
	if got := response.header.Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate = %q, want %q", got, want)
	}
}
