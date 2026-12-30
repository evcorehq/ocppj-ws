// Package ocppws is the WebSocket transport of OCPP-J on the CSMS side.
//
// It serves the WebSocket connection of a Charging Station and moves OCPP-J
// text between the station and its caller. It understands none of that
// text: it parses no message, tracks no CALL and holds no session.
//
// # What it does
//
//   - It is an [net/http.Handler]. The caller owns the listener and the TLS
//     configuration.
//   - It reads the Charging Station identity from the last segment of the
//     URL path (OCPP-J 1.6 section 3.1.1; OCPP-J 2.0.1 and 2.1 section
//     3.1.1).
//   - Before the upgrade, it shows the caller the facts of the request: the
//     identity, the host name, the offered subprotocols, the TLS state, the
//     client certificate and the Authorization header. The caller accepts
//     or refuses the connection and picks the subprotocol (OCPP-J 1.6 and
//     2.0.1 section 3.2; OCPP-J 2.1 section 3.3). [Negotiate] picks it in
//     the station's order of preference.
//   - It moves text frames in both directions. It checks that the text is
//     UTF-8 (RFC 6455 section 8.1), and nothing else.
//   - It keeps the connection healthy: ping and pong (OCPP-J section 5.3),
//     compression (RFC 7692; OCPP-J 1.6 section 5.1, OCPP-J 2.0.1 section
//     3.3, OCPP-J 2.1 section 3.4), a message size limit and a clean close.
//   - It drains: [Handler.Shutdown] closes every open connection with the
//     caller's close code and waits for each Serve function to return.
//
// # Getting started
//
// Mount a [Handler] at the OCPP-J endpoint URL. Its Accept function gets
// the [Handshake] and returns the subprotocol it picks, or a [*RefusalError].
// Its Serve function gets each accepted [Conn] and calls [Conn.Read] and
// [Conn.Write] until Read returns an error. ExampleHandler shows the whole
// round trip.
//
// # What it never does
//
// Parsing and validating OCPP-J messages belongs to ocpp16j, ocpp201j and
// ocpp21j. Pending CALLs, timeouts, queues and the choice between two
// connections of one station belong to ocppcore. Whether a station may
// connect is the caller's decision. The package imports one WebSocket
// library, github.com/coder/websocket, and the standard library.
package ocppws
