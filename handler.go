package ocppws

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

const (
	// defaultReadLimit is the largest message, in bytes, that a [Handler]
	// reads when its ReadLimit is zero. The OCPP-J specs set no limit;
	// 1 MiB holds the largest reports that stations send in practice.
	defaultReadLimit int64 = 1 << 20

	// lastServerError is the highest HTTP status of the 5xx class.
	lastServerError = 599

	// noLimit is the zero value of ReadLimit and PingInterval: the
	// Handler uses its default.
	noLimit = 0

	// pathSeparator separates the segments of a URL path (RFC 3986
	// section 3.3).
	pathSeparator = '/'

	// headerValueSeparator separates the values of a list header, such as
	// Sec-WebSocket-Protocol (RFC 9110 section 5.6.1).
	headerValueSeparator = ","

	// pathSeparatorLength is the length of pathSeparator in bytes.
	pathSeparatorLength = 1

	// leafCertificate is the index of the station's own certificate in the
	// chain it sends: it comes first (RFC 8446 section 4.4.2).
	leafCertificate = 0

	// basicChallenge is the WWW-Authenticate value of a 401 answer. RFC
	// 9110 section 15.5.2 requires the header on a 401. Security profiles
	// 1 and 2 use HTTP Basic authentication (OCPP 2.0.1 and 2.1 A00.FR.202;
	// OCPP 1.6 Security Whitepaper), with the password as UTF-8 (OCPP 2.0.1
	// A00.FR.205), so the challenge names charset UTF-8 (RFC 7617 section
	// 2.1).
	basicChallenge = `Basic realm="OCPP", charset="UTF-8"`

	// closeReasonNoSubprotocol is the close reason when the CSMS agrees to
	// none of the offered subprotocols.
	closeReasonNoSubprotocol = "no agreed subprotocol"

	// closeReasonShutdown is the close reason of a connection that opens
	// while Shutdown runs.
	closeReasonShutdown = "shutting down"

	// oneRequest is the count of one request that ServeHTTP serves.
	oneRequest = 1
)

// Handshake holds the facts of an opening handshake (RFC 6455 section 4)
// that a caller needs to accept or refuse a Charging Station. A [Handler]
// reads them before the upgrade and passes them to its [AcceptFunc].
type Handshake struct {
	// TLS is the TLS state of the connection, or nil for a plain "ws"
	// connection.
	TLS *tls.ConnectionState

	// ClientCertificate is the first certificate that the station sent in
	// the TLS handshake, or nil when it sent none. Security profile 3
	// needs it. The whole chain is in TLS.PeerCertificates.
	ClientCertificate *x509.Certificate

	// Identity is the Charging Station identity: the last segment of the
	// URL path, percent-decoded (OCPP-J 1.6, 2.0.1 and 2.1 section
	// 3.1.1). It is never empty and always valid UTF-8.
	Identity string

	// Host is the host name that the station connects to, from the Host
	// header (RFC 9112 section 3.2), with the port when the header has one.
	// The caller can read from it which OCPP-J endpoint URL the station
	// uses, when it serves more than one (section 3.1.1).
	Host string

	// Authorization is the value of the Authorization header, or "" when
	// the header is missing. Security profiles 1 and 2 need it.
	Authorization string

	// Subprotocols lists the values of the Sec-WebSocket-Protocol header,
	// in the order of the station's preference (RFC 6455 section 4.1;
	// OCPP-J 1.6, 2.0.1 and 2.1 section 3.1.2 name the values). It is
	// empty when the station offers none.
	Subprotocols []string
}

// AcceptFunc decides on a connection before the upgrade.
//
// To accept the connection it returns the subprotocol it picks, which must
// be one of h.Subprotocols, and a nil error. To refuse the connection it
// returns a non-nil error: a [*RefusalError] sets the HTTP status of the
// answer, and any other error gives 500 Internal Server Error.
//
// When it returns "" and a nil error, the CSMS does not agree to any of the
// offered subprotocols. The [Handler] then completes the handshake without
// a Sec-WebSocket-Protocol header and closes the connection at once
// (OCPP-J 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section 3.3).
type AcceptFunc func(
	ctx context.Context,
	h Handshake,
) (subprotocol string, err error)

// ServeFunc serves one accepted connection. The connection stays open
// while ServeFunc runs. When ServeFunc returns, the [Handler] closes the
// connection.
//
// ServeFunc must keep calling [Conn.Read] until it returns an error: Read
// also handles the control frames, such as the answer to a ping.
type ServeFunc func(ctx context.Context, conn *Conn)

// RefusalError is the error an [AcceptFunc] returns to refuse a connection
// with a given HTTP status, for example 404 Not Found for an unknown
// Charging Station (OCPP-J 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section
// 3.3) or 401 Unauthorized for wrong credentials. A 401 answer carries
// the header WWW-Authenticate: Basic realm="OCPP", charset="UTF-8"
// (RFC 9110 section 15.5.2; security profiles 1 and 2).
type RefusalError struct {
	// StatusCode is the HTTP status of the answer, from 400 to 599. Any
	// other value gives 500 Internal Server Error.
	StatusCode int
}

// Error returns the HTTP status text of the refusal.
func (r *RefusalError) Error() string {
	return "ocppws: connection refused: " + http.StatusText(r.statusCode())
}

func (r *RefusalError) statusCode() int {
	if r.StatusCode < http.StatusBadRequest ||
		r.StatusCode > lastServerError {
		return http.StatusInternalServerError
	}

	return r.StatusCode
}

// Handler serves the WebSocket of Charging Stations on the CSMS side. It is
// an [http.Handler]: the caller owns the listener and the TLS
// configuration, and mounts the Handler at its OCPP-J endpoint URL.
//
// For each request the Handler:
//
//  1. answers 426 Upgrade Required when the request is not a WebSocket
//     upgrade;
//  2. answers 404 Not Found when the URL path holds no Charging Station
//     identity, or one that is not valid UTF-8 once percent-decoded;
//  3. answers 400 Bad Request, 403 Forbidden or 405 Method Not Allowed when
//     the rest of the opening handshake is wrong (RFC 6455 section 4.2);
//  4. calls Accept with the [Handshake];
//  5. completes the upgrade with the subprotocol Accept picked, with
//     compression (RFC 7692; OCPP-J 1.6 section 5.1, OCPP-J 2.0.1 section
//     3.3, OCPP-J 2.1 section 3.4) when the station offers it;
//  6. calls Serve with the [Conn], and closes the connection when Serve
//     returns.
//
// Accept and Serve are required. A Handler without them answers every
// request with 500 Internal Server Error. After [Handler.Shutdown] it
// answers every request with 503 Service Unavailable.
//
// A Handler must not be copied after first use.
type Handler struct {
	// Accept decides on each connection before the upgrade.
	Accept AcceptFunc

	// Serve serves each accepted connection.
	Serve ServeFunc

	// ReadLimit is the largest message, in bytes, that the Handler reads.
	// A larger message closes the connection with status 1009 Message Too
	// Big (RFC 6455 section 7.4.1), and [Conn.Read] returns an error that
	// wraps [ErrMessageTooBig]. Zero means 1 MiB.
	ReadLimit int64

	// PingInterval is the time between two pings that the CSMS sends. A
	// station that does not answer a ping within PingInterval is
	// disconnected. Zero means that the CSMS sends no ping; the station's
	// own ping (configuration key WebSocketPingInterval; OCPP-J section
	// 5.3) still gets its pong.
	PingInterval time.Duration

	// mu guards closing and sockets.
	mu sync.Mutex

	// sockets holds the open connections, for Shutdown.
	sockets map[*websocket.Conn]struct{}

	// serving counts the requests that ServeHTTP still serves, handshakes
	// included.
	serving sync.WaitGroup

	// closing is true once Shutdown has started.
	closing bool
}

// ServeHTTP serves one opening handshake and, once accepted, the
// connection.
func (h *Handler) ServeHTTP(
	writer http.ResponseWriter,
	request *http.Request,
) {
	if !isUpgrade(request) {
		writer.Header().Set("Upgrade", "websocket")
		httpError(writer, http.StatusUpgradeRequired)

		return
	}

	identity := identityFromPath(request.URL)
	if identity == "" {
		httpError(writer, http.StatusNotFound)

		return
	}

	if h.Accept == nil || h.Serve == nil {
		httpError(writer, http.StatusInternalServerError)

		return
	}

	// Accept can end the open connection of the station, so only a request
	// that can become a connection reaches it.
	if checkHandshake(writer, request) {
		h.decide(writer, request, identity)
	}
}

// Shutdown drains the Handler, for example before a gateway node stops.
// It refuses every new handshake with 503 Service Unavailable, closes every
// open connection with code and reason (RFC 6455 section 7.1.2; 1001 Going
// Away for a server that goes down, section 7.4.1), and waits until every
// [ServeFunc] has returned. A handshake whose [AcceptFunc] still runs gets
// 503 once Accept returns.
//
// Each [Conn.Read] then returns an error that wraps a [*CloseError]. The
// context of each ServeFunc stays open, so a ServeFunc can still report the
// close to its caller.
//
// When ctx ends first, Shutdown returns an error that wraps ctx.Err(), and
// the connections that are still open close on their own when their
// ServeFunc returns. Shutdown does not stop the listener:
// [net/http.Server.Shutdown] does that, and does not close a WebSocket
// connection, so a program calls both. The Handler refuses handshakes for
// good after Shutdown.
func (h *Handler) Shutdown(ctx context.Context, code int, reason string) error {
	h.mu.Lock()
	h.closing = true
	open := make([]*websocket.Conn, noLimit, len(h.sockets))

	for socket := range h.sockets {
		open = append(open, socket)
	}
	h.mu.Unlock()

	for _, socket := range open {
		go func() { _ = socket.Close(websocket.StatusCode(code), reason) }()
	}

	served := make(chan struct{})

	go func() {
		h.serving.Wait()
		close(served)
	}()

	select {
	case <-served:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("ocppws: shutdown: %w", ctx.Err())
	}
}

// decide asks Accept, then completes or refuses the handshake.
func (h *Handler) decide(
	writer http.ResponseWriter,
	request *http.Request,
	identity string,
) {
	if !h.begin() {
		httpError(writer, http.StatusServiceUnavailable)

		return
	}
	defer h.serving.Done()

	handshake := newHandshake(request, identity)

	subprotocol, err := h.Accept(request.Context(), handshake)
	if err != nil {
		refuse(writer, refusalStatus(err))

		return
	}

	if subprotocol != "" &&
		!slices.Contains(handshake.Subprotocols, subprotocol) {
		httpError(writer, http.StatusInternalServerError)

		return
	}

	if h.isClosing() {
		httpError(writer, http.StatusServiceUnavailable)

		return
	}

	h.upgrade(writer, request, identity, subprotocol)
}

func (h *Handler) upgrade(
	writer http.ResponseWriter,
	request *http.Request,
	identity, subprotocol string,
) {
	var offer []string
	if subprotocol != "" {
		offer = []string{subprotocol}
	}

	checked := withCheckedOffer(request)

	socket, err := websocket.Accept(writer, checked, &websocket.AcceptOptions{
		Subprotocols:         offer,
		InsecureSkipVerify:   false,
		OriginPatterns:       nil,
		CompressionMode:      websocket.CompressionNoContextTakeover,
		CompressionThreshold: noLimit,
		OnPingReceived:       nil,
		OnPongReceived:       nil,
	})
	if err != nil {
		// websocket.Accept has written the HTTP answer.
		return
	}

	if subprotocol == "" {
		_ = socket.Close(
			websocket.StatusProtocolError,
			closeReasonNoSubprotocol,
		)

		return
	}

	h.serve(request.Context(), socket, identity, subprotocol)
}

// serve runs Serve on an upgraded connection with an agreed subprotocol,
// then closes the connection.
func (h *Handler) serve(
	parent context.Context,
	socket *websocket.Conn,
	identity, subprotocol string,
) {
	if !h.track(socket) {
		_ = socket.Close(websocket.StatusGoingAway, closeReasonShutdown)

		return
	}
	defer h.untrack(socket)

	socket.SetReadLimit(h.readLimit())

	ctx, cancel := context.WithCancel(parent)

	var pinger sync.WaitGroup
	if h.PingInterval > noLimit {
		pinger.Go(func() { ping(ctx, socket, h.PingInterval) })
	}

	h.Serve(ctx, &Conn{
		socket:      socket,
		identity:    identity,
		subprotocol: subprotocol,
	})

	cancel()

	// Close also ends a ping that still waits for its pong.
	_ = socket.Close(websocket.StatusNormalClosure, "")

	pinger.Wait()
}

// begin counts a request as served, or returns false once Shutdown has
// started.
func (h *Handler) begin() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closing {
		return false
	}

	h.serving.Add(oneRequest)

	return true
}

// isClosing reports whether Shutdown has started.
func (h *Handler) isClosing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.closing
}

// track adds an open connection, or returns false once Shutdown has
// started: Shutdown would not see it.
func (h *Handler) track(socket *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closing {
		return false
	}

	if h.sockets == nil {
		h.sockets = make(map[*websocket.Conn]struct{})
	}

	h.sockets[socket] = struct{}{}

	return true
}

func (h *Handler) untrack(socket *websocket.Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.sockets, socket)
}

func (h *Handler) readLimit() int64 {
	if h.ReadLimit <= noLimit {
		return defaultReadLimit
	}

	return h.ReadLimit
}

// ping sends a ping every interval until ctx ends. When the station does
// not answer within interval, ping drops the connection. The end of ctx does
// not break off a ping that is under way: that would end the connection without
// a closing handshake.
func ping(
	ctx context.Context,
	socket *websocket.Conn,
	interval time.Duration,
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(
				context.WithoutCancel(ctx), interval,
			)
			err := socket.Ping(pingCtx)

			cancel()

			if err != nil && ctx.Err() == nil {
				_ = socket.CloseNow()

				return
			}
		}
	}
}

// handshakeProbe is an [http.ResponseWriter] that cannot be hijacked. It keeps
// the answer of websocket.Accept.
type handshakeProbe struct {
	header http.Header
	status int
}

func (p *handshakeProbe) Header() http.Header { return p.header }

func (p *handshakeProbe) WriteHeader(status int) { p.status = status }

func (*handshakeProbe) Write(body []byte) (int, error) {
	return len(body), nil
}

// checkHandshake reports whether websocket.Accept takes the opening handshake
// in request. If not, it answers the request. It runs websocket.Accept without
// a connection: after its checks that gives 501 Not Implemented.
func checkHandshake(writer http.ResponseWriter, request *http.Request) bool {
	probe := &handshakeProbe{header: http.Header{}, status: http.StatusOK}

	_, _ = websocket.Accept(probe, request, nil)
	if probe.status == http.StatusNotImplemented {
		return true
	}

	maps.Copy(writer.Header(), probe.header)
	httpError(writer, probe.status)

	return false
}

func isUpgrade(request *http.Request) bool {
	return headerHasToken(request.Header, "Connection", "upgrade") &&
		headerHasToken(request.Header, "Upgrade", "websocket")
}

func headerHasToken(header http.Header, key, token string) bool {
	for _, value := range header.Values(key) {
		for part := range strings.SplitSeq(value, headerValueSeparator) {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}

	return false
}

// identityFromPath returns the last segment of the URL path,
// percent-decoded (RFC 3986), or "" when there is none or when it is not
// valid UTF-8.
func identityFromPath(location *url.URL) string {
	path := location.EscapedPath()
	start := strings.LastIndexByte(path, pathSeparator) + pathSeparatorLength
	segment := path[start:]

	// EscapedPath always returns a valid escaping, so PathUnescape cannot
	// fail here.
	identity, _ := url.PathUnescape(segment)
	if !utf8.ValidString(identity) {
		return ""
	}

	return identity
}

// Negotiate returns the first subprotocol in offered that supported also
// holds, or "" when there is none. offered is the station's list,
// [Handshake].Subprotocols, in its order of preference (RFC 6455 section
// 4.1; OCPP-J 1.6 section 3.1.3 shows it), so the station's preference wins
// over the order of supported. Names match exactly, case included.
//
// An [AcceptFunc] can return its result as the picked subprotocol: "" then
// means that the CSMS agrees to none of the offered subprotocols (OCPP-J
// 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section 3.3).
func Negotiate(offered, supported []string) string {
	for _, name := range offered {
		if slices.Contains(supported, name) {
			return name
		}
	}

	return ""
}

func newHandshake(request *http.Request, identity string) Handshake {
	var clientCertificate *x509.Certificate
	if request.TLS != nil &&
		len(request.TLS.PeerCertificates) > leafCertificate {
		clientCertificate = request.TLS.PeerCertificates[leafCertificate]
	}

	return Handshake{
		TLS:               request.TLS,
		ClientCertificate: clientCertificate,
		Identity:          identity,
		Host:              request.Host,
		Authorization:     request.Header.Get("Authorization"),
		Subprotocols:      subprotocols(request.Header),
	}
}

func subprotocols(header http.Header) []string {
	var offered []string

	for _, value := range header.Values("Sec-WebSocket-Protocol") {
		for part := range strings.SplitSeq(value, headerValueSeparator) {
			if name := strings.TrimSpace(part); name != "" {
				offered = append(offered, name)
			}
		}
	}

	return offered
}

func refusalStatus(err error) int {
	if refusal, ok := errors.AsType[*RefusalError](err); ok {
		return refusal.statusCode()
	}

	return http.StatusInternalServerError
}

// refuse answers a refused handshake with status.
func refuse(writer http.ResponseWriter, status int) {
	if status == http.StatusUnauthorized {
		writer.Header().Set("WWW-Authenticate", basicChallenge)
	}

	httpError(writer, status)
}

func httpError(writer http.ResponseWriter, status int) {
	http.Error(writer, http.StatusText(status), status)
}
