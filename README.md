# ocppws

[![CI](https://github.com/evcorehq/ocppws/actions/workflows/ci.yml/badge.svg)](https://github.com/evcorehq/ocppws/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppws.svg)](https://pkg.go.dev/github.com/evcorehq/ocppws)
[![Go version](https://img.shields.io/github/go-mod/go-version/evcorehq/ocppws?logo=go)](#requirements)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

`ocppws` is the WebSocket transport of OCPP-J on the CSMS side.

> **Status:** in development, before v1.0.0. The API can change in any
> version, so pin the one that you use.
> [CHANGELOG.md](CHANGELOG.md) lists each change.

## Overview

`ocppws` is only the transport layer. It serves the WebSocket of a
Charging Station and moves OCPP-J text between the station and its caller.
It understands none of that text: it parses no message, tracks no CALL and
holds no session. Before v0.3.0 its name was `ocppj-ws`, with the Go package
`ocppjws`.

It is an `http.Handler`, so its caller owns the listener and the TLS
configuration. It imports one WebSocket library and the standard library,
and no OCPP library, so anyone can put it under a CSMS, a simulator or a
logger.

### What it does and never does

| `ocppws` does this | Spec source |
| --- | --- |
| Serves the WebSocket on the CSMS side, as an HTTP handler | OCPP-J 1.6 section 3; OCPP-J 2.x section 3 |
| Reads the Charging Station identity from the last segment of the URL path | OCPP-J 1.6 section 3.1.1; OCPP-J 2.x section 3.1.1 |
| Shows the caller the facts of the request before the upgrade: identity, host name, offered subprotocols, TLS state, client certificate, Authorization header | OCPP-J 1.6, 2.0.1 and 2.1 section 3.1.2 (offered subprotocols); OCPP-J 1.6 and 2.0.1 section 3.2, OCPP-J 2.1 section 3.3 (server response). The security profiles need these facts; the caller applies them |
| Accepts or refuses the connection with the caller's answer, and completes the handshake with the subprotocol the caller picked | OCPP-J 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section 3.3 |
| Moves text frames in both directions. It checks that the text is UTF-8, and nothing else | OCPP-J 1.6 section 4; OCPP-J 2.x section 4; RFC 6455 section 8.1 |
| Keeps the connection healthy: ping and pong, compression (RFC 7692), a message size limit, a clean close | RFC 6455; compression: OCPP-J 1.6 section 5.1, OCPP-J 2.0.1 section 3.3, OCPP-J 2.1 section 3.4; ping: OCPP-J 1.6, 2.0.1 and 2.1 section 5.3 |

| `ocppws` never does this | It lives here |
| --- | --- |
| Parse or validate an OCPP-J message | `ocpp16j`, `ocpp201j`, `ocpp21j` |
| Validate the Charging Station identity (OCPP-J 2.0.1 and 2.1 section 3.1.1: identifierString, at most 48 characters, no ":") | `ocpp201j`, `ocpp21j` |
| Track a pending CALL, apply a timeout, queue or order messages | `ocppcore` |
| Decide which connection wins when a station connects twice | `ocppcore` |
| Decide whether a station may connect | The caller. In the engine: the core, with `ocppsecurity`. The gateway only passes the facts |
| Know which stations exist | The station registry in `evcorehq/ocpp` |
| Pick the version engine for a connection | `evcorehq/ocpp` |
| Speak the gateway contract or gRPC | `ocppapi`, used by `ocpp-gateway` and `evcorehq/ocpp` |

`ocppws` is one piece of the evcore OCPP engine. Every piece can be used
alone, by any project.

## Requirements

- Go 1.26 or later.

## Install

```sh
go get github.com/evcorehq/ocppws
```

## Usage

Mount a `Handler` at the OCPP-J endpoint URL. `Accept` sees the facts of
each opening handshake and picks the subprotocol or refuses. `Serve` gets
each accepted connection and moves its text messages.

```go
handler := &ocppws.Handler{
    Accept: func(_ context.Context, h ocppws.Handshake) (string, error) {
        if !known[h.Identity] {
            return "", &ocppws.RefusalError{StatusCode: http.StatusNotFound}
        }
        // The station's order of preference wins. "" means no agreed
        // subprotocol: the handler completes the handshake and closes.
        return ocppws.Negotiate(h.Subprotocols, []string{"ocpp1.6"}), nil
    },
    Serve: func(ctx context.Context, conn *ocppws.Conn) {
        for {
            message, err := conn.Read(ctx)
            if err != nil {
                return
            }
            // Hand message to an OCPP-J library and a session.
            _ = message
        }
    },
}
http.Handle("/ocpp/", handler)
```

`ExampleHandler` in the package documentation runs the whole round trip.

The handler sets these transport values:

| Value | Default | Source |
| --- | --- | --- |
| Compression | permessage-deflate without context takeover, when the station offers it. An offer with `server_max_window_bits`, or one that RFC 7692 section 7.1 forbids, is declined | RFC 7692; OCPP-J 1.6 section 5.1, OCPP-J 2.0.1 section 3.3, OCPP-J 2.1 section 3.4 (the CSMS SHALL support it) |
| `ReadLimit` | 1 MiB; a larger message closes with 1009, and `Read` returns `ErrMessageTooBig` | RFC 6455 section 7.4.1. No OCPP-J section sets a limit |
| `PingInterval` | 0: the CSMS sends no ping and answers the station's ping | OCPP-J 1.6, 2.0.1 and 2.1 section 5.3; configuration key `WebSocketPingInterval` |
| No agreed subprotocol | Handshake without `Sec-WebSocket-Protocol`, then close with 1002 | OCPP-J 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section 3.3 |
| Station identity | The last URL path segment, percent-decoded. An empty identity, or one that is not valid UTF-8, gets 404 before `Accept` runs | OCPP-J 1.6, 2.0.1 and 2.1 section 3.1.1 and 3.2 |
| `Origin` header | A request whose `Origin` names another host than `Host` gets 403. Stations normally send no `Origin` | RFC 6455 section 4.2.2 and 10.2; default of coder/websocket |
| Close | `Conn.Close(code, reason)` sends the caller's code. `Conn.Read` wraps a `*CloseError` with the station's code and reason, or 1006 when the connection dropped | RFC 6455 section 7.1.5, 7.1.6 and 7.4.1 |
| Drain | `Handler.Shutdown(ctx, code, reason)` refuses new handshakes with 503, closes every open connection with the caller's code (1001 Going Away for a node that stops) and waits for each `Serve` to return. `net/http.Server.Shutdown` does not close WebSocket connections, so a program calls both | RFC 6455 section 7.1.2 and 7.4.1; OCPP-J 1.6 section 5.4 (the station reconnects) |
| 401 refusal | Adds `WWW-Authenticate: Basic realm="OCPP", charset="UTF-8"` | RFC 9110 section 15.5.2; RFC 7617; security profiles 1 and 2 (OCPP 2.0.1 and 2.1 A00.FR.202, A00.FR.205) |
| Broken handshake | A wrong `Sec-WebSocket-Key`, `Sec-WebSocket-Version`, `Origin` or method gets its answer before `Accept` runs | RFC 6455 section 4.2 |
| Text that is not UTF-8 | `Read` closes with 1007 and wraps a `*CloseError` with that code | RFC 6455 section 8.1; OCPP-J 1.6, 2.0.1 and 2.1 section 4.1.2 |
| Binary message | `Read` returns `ErrBinaryMessage` and closes with 1003 | OCPP-J 1.6, 2.0.1 and 2.1 section 4.1.2 (UTF-8 JSON text) |

## Dependencies

The standard library comes first. This module uses only these outside
modules:

| Module | Why |
| --- | --- |
| [`github.com/coder/websocket`](https://github.com/coder/websocket) | The WebSocket protocol (RFC 6455) and compression (RFC 7692). The plan lists it as the one outside module of ocppws |

## Documentation

- [pkg.go.dev](https://pkg.go.dev/github.com/evcorehq/ocppws): the API
  reference and the runnable examples.
- [docs/](docs/README.md): design notes and architecture decision records.
- [docs/testing.md](docs/testing.md): the testing policy: the test
  levels, what a change owes, and how to run each level.
- [AGENTS.md](AGENTS.md): the commands and rules for people and coding
  agents who change this repository.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). By opening a pull request you accept
the [Contributor License Agreement](CLA.md).

## License

[MIT](LICENSE), copyright Alexis Sánchez.
