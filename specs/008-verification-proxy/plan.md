# Implementation Plan: Verification Proxy

**Branch**: `008-verification-proxy` | **Date**: 2026-12-09 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/008-verification-proxy/spec.md`

## Summary

A small host program, `ll-verify`, joins the replay uploader in the `uplink` Go module.

**Toward the game server:**
- One process per host listens on `127.0.0.1`, one port per game server.
- It answers the player check, the units list and the season standings in the website's
  exact contract, so the addon only changes its `ApiUrl`, `Secret` and `TimeoutSeconds`.

**Toward the website:** it signs every request with `ll-verify/1` (the four `X-LL-*`
headers, a key per game server) through a transport that follows no redirects and ignores
proxy settings.

**Answers:**
- While the website answers within the deadline (2 s by default), its answer passes
  through and is remembered (only the fields the addon reads).
- On any failure the server switches to answering from memory until a background check
  succeeds. Unknown players get 503.

**Reports:** every 30 s, per server, counts only, so the website can alert.

**Why the deadline is short:** the measurement in [research.md](research.md) R2 showed the
engine sends its checks one at a time and counts its timeout from queuing. So the program's
value is answering fast and never stalling the queue.

## Technical Context

**Language/Version**: Go 1.27, standard library only (as feature 005)

**Primary Dependencies**:
- **Answering the game server:** `net/http` (server with timeouts and keep-alive off).
- **Talking to the website:** `net/http` (client with `HTTP2Config` pings), `crypto/hmac`,
  `crypto/sha256`, `crypto/subtle`, `encoding/json`.
- **Logging:** `log/slog`.
- **Socket activation:** `os`/`net` (`net.FileListener`).

**Storage**: one JSON memory file in `StateDir`, written atomically

**Testing**:
- **Automated:** `go test` with the in-process test website (`internal/verify/verifytest`),
  run by the existing `uplink` CI job.
- **Manual:** the demo-world scenarios in [quickstart.md](quickstart.md) on a dedicated
  test server.

**Target Platform**: Linux game hosts (systemd), alongside the game server in the same
network namespace

**Project Type**: host program in an existing Go module; no addon change

**Performance Goals**:
- A pass-through check adds under 5 ms to the website's answer.
- A remembered or local answer takes under 5 ms.
- 127 queued checks clear within 30 s at about 0.1 s each.

**Constraints**:
- Loopback only.
- Outbound only to `Website`.
- Bounded: 8 in flight and 50 per second per server, local listener limits.
- No addon change. No secret, key, address, identity or error text in logs or reports.
- Nothing named but the official scripts.

**Scale/Scope**:
- **Code:** one command plus one test command, one package with a test sub-package, about
  1,500 lines with tests.
- **Repository changes:** one CI step, a README section, changelog entries in English and
  Russian.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|-----------|-------|--------|
| I. Engine Fidelity | No engine code. The engine behaviour the design rests on (loopback, one request at a time, timeout counted from queuing) was measured on a dedicated server, R1–R2, not assumed. The addon's contract is read from `LL_PlayerVerification.c`. | PASS |
| II. Ask, Never Assume | Every product choice was decided by the operator (spec Clarifications). The rest is research with measurements: the short deadline (R2), per-server state (R7), and pairing with `TimeoutSeconds` 30. | PASS |
| III. KISS | One process, one package, standard library, one state per server with two modes. No plugin points. | PASS |
| IV. YAGNI | Each configuration field is required by an FR (endpoints FR-001, deadline FR-015). No metrics file, no strict-mode switch, no request merging. The test command exists because the demo-world scenarios need a controllable website. | PASS |
| V. Replication | No addon change, so no replicated value. | PASS |
| VI. Comments and Hygiene | WHY-only comments. Names `ll-verify` and `ll-verify-testsite` follow `ll-uplink`. No other project, website or community named anywhere; contracts use placeholders. | PASS |
| VII. Optional Integrations | The integration stays inert without `Enabled`. The program does not start without a configuration file. The protocol is documented in the package that speaks it and in `contracts/`. | PASS |
| Engine and Asset Constraints | No prefab, layout, config or audio asset changes. | PASS |
| User Interface / Localization | No screen, no string. | PASS |
| Testability | Every story and success criterion maps to a quickstart scenario in the demo world on a dedicated server, or to an automated test. | PASS |
| Open Source Standards | No address, identity, key or secret in the repository; examples use placeholders. | PASS |

## Project Structure

### Documentation (this feature)

```text
specs/008-verification-proxy/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── verification-protocol.md
│   └── config-file.md
├── checklists/requirements.md
└── tasks.md            # /speckit-tasks
```

### Source Code (repository root)

```text
uplink/
├── cmd/ll-verify/main.go             # flags, config, listeners, signals, version
├── cmd/ll-verify/main_test.go        # config refusals, loopback-only listeners
├── cmd/ll-verify-testsite/main.go    # the contract's website side over https, for test hosts
└── internal/verify/
    ├── doc.go          # protocol documentation (ll-verify/1)
    ├── config.go       # Load and validate (mode 600, rules of the config contract)
    ├── sign.go         # canonical string and signature
    ├── answer.go       # player-answer validation, the remembered form, classification of website answers
    ├── memory.go       # remembered answers, atomic batched writes, purge, damaged file
    ├── upstream.go     # transport, signed requests, deadline, clock offset, caps
    ├── server.go       # per-server state, modes, background check, local handler
    ├── listen.go       # socket activation, own bind, 127.0.0.1 check, connection limit
    ├── report.go       # counts and the 30 s report
    ├── *_test.go
    └── verifytest/
        ├── site.go     # in-process website side with switches
        └── load/main.go  # local load generator for the quickstart
.github/workflows/uplink.yml   # release: also build and attach ll-verify
uplink/README.md               # a section on ll-verify: build, configure, run (systemd units), pairing with the game server
docs/src/content/docs/changelog.mdx and ru/changelog.mdx   # one line each
```

**Structure Decision**:
- **Module:** the program lives in the existing `uplink` module, because it shares that
  module's patterns, CI and releases.
- **Package:** its code is one package, `internal/verify`, so it touches nothing the replay
  uploader uses.
- **Test code:** the test website and the load generator are test tooling under
  `verifytest`; only `ll-verify-testsite` is a command, because test hosts run it.

## Design

**Startup:**
- Load and validate the configuration; refuse to start on any violation.
- Open the listeners and check each is bound to `127.0.0.1`.
- Load the memory and purge expired entries.
- Start one goroutine per server for its background checks and reports, and one for
  memory writes.
- On `SIGTERM`/`SIGINT`: stop listening, let in-flight requests finish within the
  deadline, write the memory, exit.

**A player check in `live` mode:**
1. Take an in-flight slot and a token; if either is unavailable, the check is `capped`.
2. Build `GET <Website>/<PlayerEndpoint>?arma_id=<lowercase identity>`, signed at host time
   plus offset.
3. Wait up to `DeadlineSeconds` for the complete answer, reading at most 64 KiB + 1 byte.

**Classifying the answer** (`answer.go`), in this order:
- **Valid 200** with a matching identity: pass the bytes through and remember.
- **The website's own 404 body:** pass it through and forget.
- **The website's own 401 body:** `refused`.
- **Anything else:** `status`, or `invalid` for a 200 that does not validate.
- **Transport failures:** a deadline is `timeout` (and the client drops its idle
  connections); dial, TLS or name errors are `connect`.

Every failure switches the server to `memory` and answers from it.

**Background check:**
- In `memory` mode, a signed `GET <Website>/<PlayerEndpoint>` without a query is sent after
  10, 20, 40, then 60 s (±20 %).
- `400 {"error":"arma_id_required"}` switches the server back to `live`.

**Report:**
- Every 30 s per server: a signed `POST <Website>/<ReportEndpoint>` with the counts.
- `204` resets them; any other outcome keeps them for the next report.
- A `204` while in `memory` also switches the server back to `live`.
- Reports and background checks do not take in-flight slots or tokens.

**Logging:**
- **At start:** the version, the number of servers, the ports.
- **On each mode switch:** the server name, the direction and the failure kind.
- **Once a minute per server:** the counts, when nonzero.
- Network error text is never logged.

**Deployment (documented in the README, installed by the operator):**
- **Socket unit:** `ll-verify.socket`, with one `ListenStream=127.0.0.1:<port>` per server.
  `Accept=no`, small buffers.
- **Service unit:** `ll-verify.service`, as user `ll-verify`, with:
  - `NoNewPrivileges`, `ProtectSystem=strict` with `ReadWritePaths=` the state folder,
    `ProtectHome`, `PrivateTmp`, `PrivateDevices`, `ProtectKernel*`,
    `ProtectControlGroups`, `RestrictNamespaces`;
  - an empty `CapabilityBoundingSet`, `SystemCallFilter=@system-service`,
    `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`;
  - `CPUQuota=25%`, `CPUWeight=10`, `Nice=19`, `IOSchedulingClass=idle`;
  - `MemoryMax=128M`, `MemorySwapMax=0`, `TasksMax=64`, `LimitNOFILE=1024`;
  - `OOMScoreAdjust=500`, log rate limiting.
- Configuration in `/etc/ll-verify/config.json` (600); state in `/var/lib/ll-verify` (700).
- **Each game server's file:** `ApiUrl http://127.0.0.1:<port>`, `Secret` the local secret,
  `TimeoutSeconds 30`.

## Operator steps

- Merge, then publish a release. The CI attaches `ll-verify-linux-amd64` and its checksum.
- **Website side**, in its own repository, before any host switches: signing keys
  configured per server name, and the website deployed with `ll-verify/1` support.
- **On each host** (one at a time, between games):
  1. Install the binary and units from the README.
  2. Write the configuration and start the socket.
  3. Save the current `LL_PlayerVerification.json`.
  4. Set the three values above and restart the game server.
- **Rollback:** restore the saved file and restart.
- No Workbench step: the addon does not change.

## Constitution Check (post-design)

Unchanged: all PASS.
- The design adds no addon code, no knob without an FR, and no dependency.
- The two commands follow the uploader's naming.
- The only spec change from planning is FR-016 per server (R7), and the measured engine
  behaviour added to the current state.

## Complexity Tracking

None.
