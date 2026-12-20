# AGENTS.md

This file is for people and coding agents who change `ocppj-ws`. It lists
the rules of the project, the words the code uses and the commands to run.

## What this package is

`ocppj-ws` (Go package `ocppjws`) is the WebSocket transport of OCPP-J on
the CSMS side. It holds only the transport layer:

- the HTTP handler that serves the WebSocket of a Charging Station;
- the Charging Station identity, read from the last segment of the URL path
  (OCPP-J 1.6 section 3.1.1; OCPP-J 2.0.1 and 2.1 section 3.1.1);
- the facts of the opening handshake, shown to the caller before the
  upgrade, and the caller's answer (OCPP-J 1.6 and 2.0.1 section 3.2;
  OCPP-J 2.1 section 3.3);
- text frames in both directions, unread;
- ping and pong, compression (RFC 7692), a message size limit and a clean
  close.

It holds nothing else:

- Parsing and validating OCPP-J messages belongs to `ocpp16j`, `ocpp201j`
  and `ocpp21j`. So do the identity rules of OCPP-J 2.0.1 and 2.1 section
  3.1.1: the handler reads the identity and does not check it.
- Pending CALLs, timeouts, queues, message order and the choice between two
  connections of one station belong to `ocppcore`.
- Whether a station may connect is the caller's decision. In the engine the
  core decides, with `ocppsecurity`.
- The station registry and the choice of the version engine belong to
  `evcorehq/ocpp`. The gateway contract belongs to `ocppapi`.

If a change needs to read the content of a frame, it belongs to another
piece.

## Terminology

| Term | Meaning |
| --- | --- |
| Charging Station, CSMS | The two OCPP actors. OCPP 1.6 says Charge Point and Central System |
| Identity | The Charging Station identity: the last segment of the URL path, percent-decoded |
| Subprotocol | The `Sec-WebSocket-Protocol` value, for example `ocpp1.6` or `ocpp2.0.1` |
| Opening handshake | The HTTP upgrade request and response of RFC 6455 section 4 |
| Message | One WebSocket text message; for OCPP-J it holds one JSON array |

## Rules

- **Transport only.** The package imports
  `github.com/coder/websocket` and the standard library. It imports no
  other piece and no OCPP library.
- **Spec first.** Every behaviour cites its section of OCPP-J 1.6, 2.0.1 or
  2.1, or of RFC 6455 or RFC 7692. The spec source is the repository
  `aasanchez/ocpp.md` (`OCPP16.md`, `OCPP201.md`, `OCPP21.md`). When the
  spec is not conclusive, follow EVerest (libocpp) and cite it.
- **Minimal API.** Export only what the transport needs. Weigh every new
  exported name.
- **Report, do not decide.** Functions return errors. The package never
  panics, logs or exits. The caller decides who may connect.
- **Tests.** Use the `testing` package and `net/http/httptest` only. The
  coverage target is 100%.
- **Definition of done.** A change updates the tests, examples, godoc,
  doc.go, README and, for an API change, a line under `Unreleased` in
  CHANGELOG.md, in the same pull request.
- **Branches** follow [Conventional Branch](https://conventionalbranch.org/):
  `feature/`, `bugfix/`, `hotfix/`, `release/` or `chore/`, then a short
  description in lower case with hyphens.
- **No AI attribution** in commits, pull requests, issues, reviews or code
  comments.
- **Plain language** (ISO 24495-1) in docs, godoc and error text.

## Commands

| Command | What it does |
| --- | --- |
| `go test -race ./...` | All tests with the race detector |
| `go vet ./...` | Static checks |

The shared Makefile, CI and lint configuration of the project come in a
later change.
