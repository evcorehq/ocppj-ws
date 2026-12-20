# ocppj-ws

[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppj-ws.svg)](https://pkg.go.dev/github.com/evcorehq/ocppj-ws)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

The WebSocket transport of OCPP-J, on the CSMS side. It serves the
connection of a Charging Station and moves OCPP-J text between the station
and its caller. It understands none of that text.

> **Status:** In development. The API can change until v1.0.0.
> [CHANGELOG.md](CHANGELOG.md) lists each change.

## Overview

`ocppj-ws` is only the transport layer. The Go package is `ocppjws`,
because a Go package name cannot hold a hyphen.

It is an `http.Handler`, so its caller owns the listener and the TLS
configuration. It imports one WebSocket library
([`github.com/coder/websocket`](https://github.com/coder/websocket)) and
the standard library. It imports no OCPP library, so anyone can put it under
a CSMS, a simulator or a logger.

## What it does and never does

| `ocppj-ws` does this | Spec source |
| --- | --- |
| Serves the WebSocket on the CSMS side, as an HTTP handler | OCPP-J 1.6 section 3; OCPP-J 2.x section 3 |
| Reads the Charging Station identity from the last segment of the URL path | OCPP-J 1.6 section 3.1.1; OCPP-J 2.x section 3.1.1 |
| Shows the caller the facts of the request before the upgrade: identity, offered subprotocols, TLS state, client certificate, Authorization header | OCPP-J 1.6, 2.0.1 and 2.1 section 3.1.2 (offered subprotocols); OCPP-J 1.6 and 2.0.1 section 3.2, OCPP-J 2.1 section 3.3 (server response). The security profiles need these facts; the caller applies them |
| Accepts or refuses the connection with the caller's answer, and completes the handshake with the subprotocol the caller picked | OCPP-J 1.6 and 2.0.1 section 3.2; OCPP-J 2.1 section 3.3 |
| Moves text frames in both directions, unread | OCPP-J 1.6 section 4; OCPP-J 2.x section 4 |
| Keeps the connection healthy: ping and pong, compression (RFC 7692), a message size limit, a clean close | RFC 6455; compression: OCPP-J 1.6 section 5.1, OCPP-J 2.0.1 section 3.3, OCPP-J 2.1 section 3.4; ping: OCPP-J 1.6, 2.0.1 and 2.1 section 5.3 |

| `ocppj-ws` never does this | It lives here |
| --- | --- |
| Parse or validate an OCPP-J message | `ocpp16j`, `ocpp201j`, `ocpp21j` |
| Validate the Charging Station identity (OCPP-J 2.0.1 and 2.1 section 3.1.1: identifierString, at most 48 characters, no ":") | `ocpp201j`, `ocpp21j` |
| Track a pending CALL, apply a timeout, queue or order messages | `ocppcore` |
| Decide which connection wins when a station connects twice | `ocppcore` |
| Decide whether a station may connect | The caller. In the engine: the core, with `ocppsecurity`. The gateway only passes the facts |
| Know which stations exist | The station registry in `evcorehq/ocpp` |
| Pick the version engine for a connection | `evcorehq/ocpp` |
| Speak the gateway contract or gRPC | `ocppapi`, used by `ocpp-gateway` and `evcorehq/ocpp` |

## Requirements

- Go 1.26 or later.

## Install

```sh
go get github.com/evcorehq/ocppj-ws
```

## Contributing

[AGENTS.md](AGENTS.md) lists the tools, the commands and the rules of the
project.

## License

MIT. See [LICENSE](LICENSE).
