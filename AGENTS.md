# AGENTS.md

This file is for people and coding agents who change `ocppws`. It lists
the tools you need, the commands to run and the rules of the project.
[CONTRIBUTING.md](CONTRIBUTING.md) explains the pull request process.

## What this repository is

`ocppws` is the WebSocket transport of OCPP-J on the CSMS side. It holds only
the transport layer:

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

The code uses the words of the OCPP spec. Reading the code should feel like
reading the spec.

| Spec term | Meaning |
| --- | --- |
| Charging Station, CSMS | The two OCPP actors. OCPP 1.6 says Charge Point and Central System |
| Identity | The Charging Station identity: the last segment of the URL path, percent-decoded |
| Subprotocol | The `Sec-WebSocket-Protocol` value, for example `ocpp1.6` or `ocpp2.0.1` |
| Opening handshake | The HTTP upgrade request and response of RFC 6455 section 4 |
| Message | One WebSocket text message; for OCPP-J it holds one JSON array |

## Prerequisites

- Go 1.26 or later (the minimum in `go.mod`).
- `make` and `git`.
- For `make lint`: [golangci-lint](https://golangci-lint.run/) v2.15.0, the
  version CI pins. It runs staticcheck, so staticcheck needs no install of
  its own.
- For `make lint-md`: [Node.js](https://nodejs.org/), for `npx`. The target
  runs markdownlint-cli at the version that CI pins.
- For `make format`: [gci](https://github.com/daixiang0/gci),
  [gofumpt](https://github.com/mvdan/gofumpt),
  [golines](https://github.com/segmentio/golines) and
  [ripgrep](https://github.com/BurntSushi/ripgrep) (`rg`).
- For `make test-integration` and `make test-coverage`: Docker. The
  integration tests start PostgreSQL 16 with Testcontainers
  (docs/testing.md section 5).

`make api-diff`, `make release-check`, `make test-coverage` and
`make lint-levels` download their tools with `go run`.

## Commands

The `Makefile` is the same in every Go repository of the engine.

| Command | What it does |
| --- | --- |
| `make build` | Compile every package, and every command under `./cmd` into `bin/` |
| `make test` | Coverage run of every level, then the fuzzers |
| `make check` | Lint, unit, functional and integration tests, and build: what CI checks |
| `make test-unit` | Unit tests only (`*_test.go`, `-tags=unit`) |
| `make test-functional` | Functional tests only (`*_functional_test.go`, `-tags=functional`) |
| `make test-integration` | Integration tests only (`*_integration_test.go`, `-tags=integration`), on PostgreSQL 16 in Docker |
| `make test-race` | Every level with the race detector |
| `make test-coverage` | Every level under `-race`, each package held to its floor (90%, `cmd/*` 50%) |
| `make test-coverage-html` | The coverage report, in `reports/coverage.html` |
| `make test-example` | The `Example` functions |
| `make test-fuzz` | Each fuzz target for `FUZZ_TIME` (default `100000x`, inputs) |
| `make test-bench` | Benchmarks, saved to `reports/bench.txt` |
| `make test-scripts` | The bats tests of the shell scripts (`scripts/*.bats`). Needs bats 1.13.0 |
| `make lint` | golangci-lint, go vet (also with `GOARCH=386`) and the test-levels check. It fails on any finding |
| `make lint-levels` | The test-levels check alone (docs/testing.md section 4) |
| `make lint-md` | markdownlint on every Markdown file. It fails on any finding |
| `make format` | Format the code |
| `make api-diff` | Exported API changes compared with `origin/main` |
| `make release-check` | Exported API changes since the latest release, and the suggested next version |

## Rules

- **Stable rules are locked.** The check "Engine / Strictness" runs the rules of
  the OCPP spec in `strict/` of `ocpp-conformance` against the engine with this
  change. When a rule fails, correct the code. Never edit, skip or delete a
  stable rule, never change `strict/stable.lock`, and never run
  `scripts/strict.sh sign` or `remove`. If the rule looks wrong, stop and show
  the maintainer the text of the spec
  ([strict.md](https://github.com/evcorehq/ocpp-conformance/blob/main/docs/strict.md)).
- **Tests follow [docs/testing.md](docs/testing.md).** Each test file has
  one level, set by its name and build constraint; a change adds the tests
  its section 3 asks for.
- **Transport only.** The package imports `github.com/coder/websocket`
  and the standard library. It imports no other piece and no OCPP library.
- **Spec first.** Every OCPP rule cites its section, table, requirement id
  or errata item. When the code and the spec differ, the spec wins. The spec
  source is the repository `aasanchez/ocpp.md` (`OCPP16.md`, `OCPP201.md`,
  `OCPP21.md`).
- **Tie-breaker.** When the spec is not conclusive, follow EVerest
  (libocpp) and cite it.
- **Standard library first.** An outside module comes in only when the plan
  lists it. Add it to `depguard` in `golangci.yml` and to the "Dependencies"
  table of the README, with its reason. Logging is `log/slog`. Tests use
  `testing` only: no testify.
- **One way imports.** Pieces import from the low pieces up to the two
  programs. No piece imports `ocpp-gateway` or `evcorehq/ocpp`.
- **Domain code is pure.** Domain packages import only the OCPP primitive
  libraries. They know no SQL, no gRPC, no queue and no websocket. Stores,
  queues and APIs are ports, with adapters in their own sub-packages.
- **Report, do not decide.** A library returns errors. It never panics, logs
  or exits. Only a `main` package under `./cmd` logs and exits.
- **Minimal API.** Export only what a caller needs. Weigh every new exported
  name.
- **Definition of done.** A change updates the tests, examples, godoc,
  `doc.go`, README and a line under `Unreleased` in `CHANGELOG.md`, in the
  same pull request.
- **Open points.** When the plan leaves a point open that changes an API,
  stored data or a certification result, write your reading as "Proposal"
  in the ADR or pull request. Do not settle it alone.
- **Generated code.** Files from sqlc or buf are generated: change the
  `.sql` or `.proto` source and generate them again. Do not edit them by
  hand. golangci-lint skips them.
- **Branches** follow [Conventional Branch](https://conventionalbranch.org/):
  `feature/`, `bugfix/`, `hotfix/`, `release/` or `chore/`, then a short
  description in lower case with hyphens.
- **Commits** follow [Conventional Commits](https://www.conventionalcommits.org/).
  Mark a breaking change with `type!:` or a `BREAKING CHANGE:` footer.
- **No AI attribution** in commits, pull requests, issues, reviews or code
  comments.
- **Plain language** (ISO 24495-1) in docs, godoc and error text: lead with
  the point, short sentences, active voice.
