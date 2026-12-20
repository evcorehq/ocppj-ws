# Changelog

All notable changes to this project are listed in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
with the section names of Conventional Changelog. The project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Build System

- Add the shared tooling of the evcore Go repositories: CI (lint, tests with
  the race detector, API diff), Makefile, release script, docs layout,
  AGENTS.md and the license files.
- Restore the Dependency Review workflow: it checks the dependencies a pull
  request adds or changes, now that the dependency graph is on.
- Rename the PostgreSQL test setting `DATABASE_URL` to
  `OCPP_DATABASE_URL` in the Makefile and CI, the name the other evcore
  repositories use.

### Features

- The module `github.com/evcorehq/ocppj-ws` and the package `ocppjws`,
  with its scope: the WebSocket transport of OCPP-J on the CSMS side.
- `Handler`, the HTTP handler that serves the WebSocket of a Charging
  Station: the identity from the last URL path segment, the `Handshake`
  facts (identity, offered subprotocols, TLS state, client certificate,
  Authorization header) for the caller's `AcceptFunc`, refusal by
  `RefusalError` (a 401 carries a Basic `WWW-Authenticate` challenge),
  compression (RFC 7692), `ReadLimit` and `PingInterval`.
- `Conn`, an accepted connection that moves text messages unread and closes
  with the caller's code and reason; `CloseError` with the station's close
  code and reason (1006, `StatusAbnormalClosure`, for a drop); and
  `ErrBinaryMessage`.
