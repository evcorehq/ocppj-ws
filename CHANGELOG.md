# Changelog

All notable changes to this project are listed in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
with the section names of Conventional Changelog. The project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Bug Fixes

- `Handler` declines an offer of compression that a server must not take: with a
  parameter twice, a window that is not 8 to 15, or `server_max_window_bits`
  (RFC 7692, sections 7.1 and 7.1.2.1). The station then sends its messages
  without compression, or uses its next offer.
  ([#37](https://github.com/evcorehq/ocppws/issues/37),
  [#38](https://github.com/evcorehq/ocppws/pull/38),
  [#39](https://github.com/evcorehq/ocppws/pull/39))
- A connection whose `ServeFunc` returns while a ping waits for its pong closes
  with 1000 Normal Closure (RFC 6455 section 7.1.2). Before, it ended without a
  closing handshake.
  ([#35](https://github.com/evcorehq/ocppws/pull/35))
- After `Handler.Shutdown`, a new handshake gets 503 before `Accept` runs, as
  documented, and `Shutdown` waits for an `Accept` that still runs. Before, a
  refusal of `Accept` hid the 503, and `Shutdown` could return too early.
  ([#35](https://github.com/evcorehq/ocppws/pull/35))

### Documentation

- The testing guide names PostgreSQL 16, the oldest version that EVCore supports,
  in place of 19.

## [v0.3.2] - 2026-12-31

### Bug Fixes

- `Conn.Write` sends a message above 64 KiB in fragments. The answer to a ping
  goes between two of them (RFC 6455 sections 5.4 and 5.5.2). Before, the ping of
  a slow station waited for the whole message, and the connection ended after 5
  seconds. When `ctx` ends between two fragments, `Write` closes the connection.

### Build System

- Each pull request runs the strictness suite of `ocpp-conformance`: rules of the
  OCPP spec against the real engine, built with the change. `AGENTS.md` says what
  to do when a rule fails.
- CI keeps the Go modules and the compiled code between runs, and skips its jobs
  on `main` when a pull request passed with the same files.
- `govulncheck` runs in the Test job of a pull request. The Security workflow
  runs every Sunday only.
- By default, `make test-fuzz` runs each target for a number of inputs, not for
  a time. With a time, Go can fail when no input failed.

## [v0.3.1] - 2026-12-30

### Bug Fixes

- A request with a wrong key, version, `Origin` or method gets its answer before
  `Accept` runs (RFC 6455 section 4.2). Before, `Accept` could end the open
  connection of the station for a request that then failed.
- `Conn.Read` closes the connection with 1007 when a text message is not UTF-8
  (RFC 6455 section 8.1; OCPP-J section 4.1.2). Before, it returned the message.

### Documentation

- `Conn.Write` states that it blocks while the station does not read, unless its
  context has a deadline.
- `CONTRIBUTING.md` says when the module path needs the major version, such as
  `/v2`.
- The documentation says that `Conn.Read` checks that a text message is UTF-8
  (RFC 6455, section 8.1).

### Build System

- `scripts/release.sh` stops when the Full tests workflow did not pass for the
  files that it releases.
- CI and the Weekly workflow run the tests on the latest stable Go only. The
  other CI jobs still compile the module with the minimum version in `go.mod`.
- CI runs the short checks in one job. The Weekly workflow runs on Sundays and on
  `release/` branches, not on each merge to `main`. The Dependency Review
  workflow is removed; `govulncheck` still checks each pull request.
- The workflow Weekly is now Full tests, and Weekly Security is now Security.
- `make test-coverage` and `make test-bench` fail on macOS too when a test
  fails.
- `make test-fuzz` fails when a package does not compile. Before, it left out the
  fuzz targets of that package and passed.
- CI also shows the compile errors of `go vet` at their line in the pull request.
- CI shows the last diagnostic of a tool also when its output has no line break
  at the end.
- `scripts/release.sh` also stops for an untracked file, and removes the local
  tag when a hook or a rule declines it at every push address of origin, so the
  release can run again.
- `make api-diff`, the check for a breaking change in CI and the annotations of
  CI handle a base without a `go.mod`, a long list of commits and a file name
  with a comma.

## [v0.3.0] - 2026-12-28

### BREAKING CHANGES

- The module `github.com/evcorehq/ocppj-ws` is now
  `github.com/evcorehq/ocppws`, and the package `ocppjws` is now `ocppws`. The
  import path now ends with the package name. Change the import path and the
  qualifier in your code; the API is the same. The versions up to v0.2.0 keep
  the old path.
- The text of each error starts with `ocppws:` and no longer with `ocppjws:`.

### Build System

- Dependabot looks for new versions on the first day of every other month, at
  00:00 UTC, and no longer every Monday.

## [v0.2.0] - 2026-12-26

### Build System

- A release tag must have a signature of the maintainer again.
- `scripts/annotate-go-diagnostics.sh` also works with bash 3.2, the version of
  macOS. Its tests failed there, so `scripts/release.sh` stopped before the tag.

### Features

- `Handshake` has the new field `Host`, the host name of the request, so a
  caller that serves more than one OCPP-J endpoint URL can tell which one the
  station uses.

## [v0.1.0] - 2026-12-26

The first release. The API can change in any version before v1.0.0.

### Build System

- A release tag needs no signature for now.
- Add bats tests of the release scripts (`scripts/*.bats`, from the shared
  template), the `make test-scripts` target and the CI job "Script tests",
  which the required checks now include.
- Adopt the testing policy in [docs/testing.md](docs/testing.md): each test
  file has one level (unit, functional, integration or end-to-end) set by its
  name and build constraint. CI runs every level once under `-race`, holds
  each package to 90% coverage (`cmd/*` to 50%) and checks the level of each
  test file. New `make` targets: `check`, `test-unit`, `test-functional`,
  `test-integration`, `test-coverage-html`, `lint-levels`. `make test-all`,
  `make test-postgres`, the `postgres` CI job and the `race`, `fuzz`, `bench`
  and `postgres` build tags are gone. Add fuzz targets of the station identity
  and the offered subprotocols, and a race test of concurrent writes on one
  connection.
  ([#7](https://github.com/evcorehq/ocppj-ws/pull/7))
- Add the shared tooling of the evcore Go repositories: CI (lint, tests with
  the race detector, API diff), Makefile, release script, docs layout,
  AGENTS.md and the license files.
- Restore the Dependency Review workflow: it checks the dependencies a pull
  request adds or changes, now that the dependency graph is on.
- Rename the PostgreSQL test setting `DATABASE_URL` to
  `OCPP_DATABASE_URL` in the Makefile and CI, the name the other evcore
  repositories use.

### Features

- `ErrMessageTooBig`: `Conn.Read` returns an error that wraps it, and a
  `*CloseError` with code 1009, when the station sends a message larger than
  the `ReadLimit`. Before, the error looked like a dropped connection (1006).
- `Negotiate` picks the subprotocol from the CSMS's supported list in the
  station's order of preference (RFC 6455 section 4.1; OCPP-J 1.6
  section 3.1.3 shows it; section 3.2).
- `Handler` answers 404 when the percent-decoded station identity is not
  valid UTF-8, so `Handshake.Identity` is always valid UTF-8.
- Fuzz target of the whole opening handshake (`FuzzServeHTTP`) and unit
  tests of the identity parser with the spec's example URLs.
- `Handler.Shutdown(ctx, code, reason)` drains the handler before a gateway
  node stops: it refuses new handshakes with 503, closes every open
  connection with the caller's close code (1001 Going Away) and waits until
  every `ServeFunc` has returned or `ctx` ends. `net/http.Server.Shutdown`
  does not close hijacked connections, so this was missing.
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
