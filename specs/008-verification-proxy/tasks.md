---
description: "Task list for the verification proxy"
---

# Tasks: Verification Proxy

**Input**: Design documents from `specs/008-verification-proxy/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: The plan requires automated `go test` coverage in CI (as feature 005), so every
story has test tasks, written next to the code they cover.

**Organization**: Tasks are grouped by user story. All paths are relative to the repository
root.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: can run in parallel (different files, no dependency on an unfinished task)
- **[Story]**: the user story the task serves (US1–US5)

## Phase 1: Setup

- [X] T001 Create the package `uplink/internal/verify` with `doc.go`. It documents the
  `ll-verify/1` protocol in short form: headers, canonical string, check order, answers,
  report. It links to `specs/008-verification-proxy/contracts/verification-protocol.md`.
- [X] T002 [P] Create the command folders `uplink/cmd/ll-verify/` and
  `uplink/cmd/ll-verify-testsite/`, each with a `main.go` carrying `var version = "dev"` and a
  `-version` flag, like `uplink/cmd/ll-uplink/main.go`.

---

## Phase 2: Foundational

**Purpose**: everything every story needs: configuration, signing, answer handling, memory,
the website client, listeners, and an in-process website for tests.

- [X] T003 [P] Implement `Load(path)` in `uplink/internal/verify/config.go` per
  `contracts/config-file.md`:
  - mode-600 check (skipped on Windows, as in `uplink/internal/config/config.go`);
  - `DisallowUnknownFields`, and nothing after the object;
  - `Website` https with a host and no user information, query or fragment, trailing `/`
    trimmed;
  - `StateDir` writable;
  - 1–16 `Servers`: unique `Name` matching `^[a-z0-9-]{1,64}$`, unique `Port` 1024–65535,
    `LocalSecret` 32–128 hex characters and unique, `Key` ≥32 characters, unique and not
    equal to any `LocalSecret`;
  - `DeadlineSeconds` 1–10, default 2;
  - endpoint defaults `api/gameserver/{player,units,season,report}`.

  Errors name the field and never print a secret.
- [X] T004 [P] Test every rule and default of T003 in `uplink/internal/verify/config_test.go`,
  including that an error message never contains the secret or key value.
- [X] T005 [P] Implement the canonical string and `Sign(key, server, method, pathAndQuery,
  timestamp, bodySHA)` in `uplink/internal/verify/sign.go`: the six fields joined by `\n`,
  HMAC-SHA256, lowercase hex. Include the empty-body hash constant.
- [X] T006 [P] Test the contract vectors V1–V3 exactly in `uplink/internal/verify/sign_test.go`.
- [X] T007 [P] Implement `uplink/internal/verify/answer.go`:
  - `ParsePlayer(body, identity)`: valid only for a JSON object with string `callsign`, an
    `arma_id` equal to the identity ignoring case, `unit` null or `{name, tag}` strings,
    `active_bans` of `{type, reason, expires_at}` (`expires_at` string or null), `badges` of
    strings. Other fields are ignored.
  - The remembered form and its served JSON, per data-model.md.
  - `IsOwnNotFound(status, contentType, body)` and `IsOwnRefusal(...)`, matching the exact
    JSON bodies `{"error":"not_found"}` and `{"error":"unauthorized"}`.
- [X] T008 [P] Test T007 in `uplink/internal/verify/answer_test.go`:
  - a valid answer, extra fields, a case-different identity;
  - every invalid shape, an HTML body, a wrong identity;
  - the served form of a remembered answer (empty personal fields, bans unchanged including
    an expired one);
  - own versus foreign 404 and 401.
- [X] T009 [P] Implement `uplink/internal/verify/memory.go`:
  - a map keyed by lower-case identity; `Remember`, `Forget`, `Get` (nothing older than
    30 days), `Purge`;
  - `Load(dir)`: an unparseable file is renamed to `memory.json.damaged-<UTC>` and memory
    starts empty;
  - a write loop: at most one atomic write (temporary file, `Sync`, rename, mode 600) every
    10 s when something changed, plus `Flush()` for shutdown.
- [X] T010 [P] Test T009 in `uplink/internal/verify/memory_test.go`: round trip, the 30-day
  limit and purge, a damaged file set aside, write batching (fake clock), file mode 600 on
  Unix.
- [X] T011 Implement `uplink/internal/verify/upstream.go`:
  - **Transport:** standard TLS; `Proxy` nil; HTTP/2 pings through `http.HTTP2Config`
    `SendPingTimeout` and `PingTimeout`; no redirects (`ErrUseLastResponse`, any 3xx is a
    failure).
  - **Signing:** a signed request builder that sets the four `X-LL-*` headers. The timestamp
    is the host clock plus an offset updated from every answer's `Date`.
  - **`Do(ctx, req, limit)`:** reads at most limit+1 bytes and fails over the limit.
  - **Failure kinds:** `connect`, `timeout`, `status`, `invalid`, `refused`, `capped`. A
    timeout calls `CloseIdleConnections`.
  - Network error text is never kept: only the kind.
- [X] T012 Test T011 in `uplink/internal/verify/upstream_test.go` with `httptest.NewTLSServer`
  and its client's root pool injected:
  - headers and signature;
  - clock offset taken from `Date`;
  - a redirect not followed;
  - a proxy environment variable ignored;
  - the size limit;
  - a deadline met by a server that never answers;
  - the kind of each failure.
- [X] T013 [P] Implement `uplink/internal/verify/verifytest/site.go`: an `http.Handler` for the
  contract's website side.
  - It verifies the signature exactly as the contract's check order says.
  - It serves player, units, season, the reachability check and reports.
  - Switches: registered players, banned identities, unknown identities, a delay, refusing
    keys, a down state that drops connections.
  - It records every request (path, query, headers) for assertions.

---

## Phase 3: User Story 1 - Registered players get in when the website is down or slow (P1)

**Goal**: a player verified before is let in from memory when the website fails or is slower
than the deadline; unknown players get 503; a stalled route does not stall later checks.

**Independent Test**: quickstart scenarios "Website down" and "Website slow".

- [X] T014 [US1] Implement `uplink/internal/verify/server.go`:
  - **Per-server state:** mode `live`/`memory`, the background-check timer (10 → 20 → 40 →
    60 s, ±20% jitter), in-flight slots (8), token bucket (50/s), counts.
  - **The local `http.Handler`:** `GET` only, no body; the three configured paths; the local
    secret compared with `subtle.ConstantTimeCompare`; the identity pattern.
  - **The player path per data-model.md.** In `live`: a signed website check with the
    deadline; on failure, count the kind, switch to `memory`, and answer from memory or 503.
  - **The background check:** a signed `GET` of the player path without a query;
    `400 {"error":"arma_id_required"}` returns the server to `live`.
- [X] T015 [US1] Test T014 in `uplink/internal/verify/server_test.go` against
  `verifytest.Site`:
  - website down: a remembered player gets 200 in the served form, an unknown player 503;
  - website delayed past the deadline: an answer from memory at the deadline, and the next
    check is answered immediately in `memory` mode;
  - the background check returns the server to `live`;
  - a connection that stalls without failing does not delay checks after the first;
  - mode is kept per server (one server's failure leaves another `live`).
- [X] T016 [US1] Implement `uplink/internal/verify/listen.go`:
  - inherited sockets when `LISTEN_PID` equals the process id and `LISTEN_FDS` is set
    (descriptors from 3; environment cleared afterwards), matched to servers by local port;
  - otherwise bind `tcp4 127.0.0.1:<Port>`;
  - refuse any socket not bound to `127.0.0.1`, any port without a socket, and any socket
    without a port;
  - a listener wrapper limiting open connections to 32 per port.
- [X] T017 [US1] Implement `uplink/cmd/ll-verify/main.go`:
  - `-config` and `-version` flags;
  - load the configuration and memory, open the listeners;
  - serve each port with an `http.Server`: `ReadHeaderTimeout` 2 s, `MaxHeaderBytes` 4096,
    `WriteTimeout` deadline + 5 s, keep-alive off;
  - start the per-server loops and the memory writer;
  - on `SIGTERM`/`SIGINT`, shut down within the deadline and flush memory;
  - start-up log: version, server count, ports.
- [X] T018 [US1] Test T016–T017 in `uplink/cmd/ll-verify/main_test.go`:
  - binds only `127.0.0.1`;
  - refuses an inherited socket bound to `0.0.0.0` (simulated with a listener file and the
    environment);
  - refuses a configuration readable by others;
  - starts and answers a check end to end against `verifytest.Site`.
- [X] T019 [US1] Implement `uplink/cmd/ll-verify-testsite/main.go`:
  - serves `verifytest.Site` over https on `-listen`;
  - writes a self-signed certificate for `127.0.0.1` and `localhost` to `-dir/testsite.crt`;
  - switches as flags: `-key name=key` (repeatable), `-player id=callsign[:TAG]`,
    `-ban id=reason`, `-unknown id`, `-delay 25s`, `-refuse`;
  - logs each request's method, path, auth result, and whether a `secret` appeared anywhere
    in it.

---

## Phase 4: User Story 2 - Bans keep working (P1)

**Goal**: while the website answers, its verdict is final; remembered answers are never
altered; "not registered" forgets the player.

**Independent Test**: quickstart scenarios "Banned" and "Not registered".

- [X] T020 [US2] In `uplink/internal/verify/server.go`:
  - a valid 200 passes through byte for byte and is remembered;
  - the website's own 404 passes through and forgets the identity;
  - remembered answers are served with their bans unchanged, expired ones included.
- [X] T021 [US2] Test T020 in `uplink/internal/verify/server_test.go`:
  - banned on the website while remembered unbanned → the website's ban answer;
  - own 404 → 404 and forgotten (a later outage gives 503);
  - a foreign 404 (HTML) → memory;
  - a remembered expired ban is still served;
  - an invalid 200 is never remembered.

---

## Phase 5: User Story 3 - The website secret stays on the host (P1)

**Goal**: the local secret never leaves the host; the website sees signed requests built only
from checked values; refusals do not blame the local secret.

**Independent Test**: quickstart scenario "Normal join" (the test website logs a signed
request with no secret) and "Key refused".

- [X] T022 [US3] In `uplink/internal/verify/server.go`:
  - a wrong or missing local secret gives 401 `{"error":"unauthorized"}`, counts
    `localRefused`, and sends nothing;
  - a malformed identity gives 400 and sends nothing;
  - the upstream address is rebuilt as `<Website>/<endpoint>?arma_id=<lowercase identity>`
    only;
  - the website's own 401 counts `refused` and is answered from memory or with 503, never
    401;
  - units and season pass through a 200 JSON body and are never remembered; on failure or in
    `memory` mode they give 503.
- [X] T023 [US3] Test T022 in `uplink/internal/verify/server_test.go`:
  - `verifytest.Site` records that no upstream request contains `secret`, the local secret or
    any incoming query parameter other than `arma_id`;
  - the signature verifies with the server's key and fails with another server's key;
  - a refused key leads to memory answers and never a 401 to the game side;
  - units and season pass through, give 503, and are never remembered.

---

## Phase 6: User Story 4 - The program leaves the host as it was (P1)

**Goal**: bounded resource use and outbound work, nothing sensitive in logs or reports, and
counts reported to the website.

**Independent Test**: quickstart "Host footprint" checks.

- [X] T024 [US4] In `uplink/internal/verify/server.go`:
  - checks over 8 in flight or 50 per second are answered locally and counted as `capped`,
    without changing the mode;
  - background checks and reports bypass the caps.
- [X] T025 [US4] Implement `uplink/internal/verify/report.go`:
  - every 30 s per server, a signed `POST` of the counts per the contract (version
    `v<n>.<n>.<n>`, or `v0.0.0` for development builds, body ≤1,024 bytes);
  - `204` resets the counts and, in `memory` mode, returns the server to `live`; any other
    outcome keeps them for the next report;
  - timestamps always increase per server;
  - a once-a-minute log line per server with nonzero counts, plus a line on every mode switch
    (server name, direction, failure kind);
  - no other log content.
- [X] T026 [US4] Test T024–T025 in `uplink/internal/verify/report_test.go` and
  `server_test.go`:
  - the caps (`capped` counted, mode unchanged);
  - report body and signature;
  - counts roll over after a refused report;
  - increasing timestamps;
  - captured log output contains no identity, secret, key, `Website` host or error text
    after connection failures.
- [X] T027 [P] [US4] Implement the load generator `uplink/internal/verify/verifytest/load/main.go`:
  `-url`, `-secret`, `-rate`, `-duration`; it prints answers by status and latency
  percentiles (quickstart SC-006).

---

## Phase 7: User Story 5 - Going back is a configuration change (P3)

**Goal**: server owners know how to switch to the program and back.

**Independent Test**: quickstart scenario "Rollback".

- [X] T028 [US5] Add an `ll-verify` section to `uplink/README.md`:
  - **Build:** what it is, and building it.
  - **Configure:** a configuration example with placeholders.
  - **Units:** the `ll-verify.socket` and `ll-verify.service` units with the limits from
    plan.md, and the user and folders.
  - **Pairing with the game server:** `ApiUrl`, `Secret`, `TimeoutSeconds 30`, and why the
    timeout matters.
  - **Rollback:** restore the saved file and restart; it works while the website accepts the
    previous secret.
  - Neutral wording, placeholders only.

---

## Phase 8: Polish

- [X] T029 [P] Extend `.github/workflows/uplink.yml` so the release job also builds
  `ll-verify-linux-amd64` from `./cmd/ll-verify`, with the version in ldflags as for
  `ll-uplink`, and attaches it with its `.sha256`.
- [X] T030 [P] Add one line for the program to `docs/src/content/docs/changelog.mdx` and
  `docs/src/content/docs/ru/changelog.mdx` under the next Workshop version, in the existing
  style.
- [X] T031 Run `gofmt -l .`, `go vet ./...` and `go test ./...` in `uplink/`, and fix what they
  report.
- [X] T032 Review every new file against the constitution (WHY-only comments, no names of
  other projects or websites, placeholders only), mark the tasks done in this file, and update
  the checklist notes.

---

## Phase 9: Fixes from verification

- [X] T033 [US1] Answer every connection a restart catches, in `uplink/cmd/ll-verify/main.go`:
  - stop serving by closing the limited listeners;
  - wait for the `Serve` loops to return;
  - wait until the open-connection count (via `ConnState`) reaches 0, bounded by the
    deadline + 5 s;
  - then `Close`, never `Shutdown`, which drops requests read after it began;
  - cover it in `uplink/cmd/ll-verify/main_test.go` with repeated restarts on a held socket.
- [X] T034 [US1] Implement FR-016's slow-answer rule and FR-014's live check for unknown
  players in `uplink/internal/verify/server.go`, per data-model.md:
  - a valid live answer slower than a quarter of the deadline is used, counted as `timeout`,
    and switches the server to `memory`;
  - in `memory` mode only remembered players are answered from memory, and others are checked
    live with the deadline;
  - a background check or report returns the server to `live` only when answered within a
    quarter of the deadline;
  - tests in `uplink/internal/verify/server_test.go`.
- [X] T035 [P] [US4] In `uplink/internal/verify/report.go`, advance the last report timestamp
  only when a report is answered `204`; test that a refused report does not push later
  timestamps forward.
- [X] T036 [P] [US5] In `uplink/README.md`, add `StartLimitIntervalSec=0` to the service's
  `[Unit]` (ten quick restarts otherwise trip the start limit and close the socket), set
  `Nice=19` to match "lowest scheduling priority", and note the effective header-size cap.
- [X] T037 [P] Move the comment inside `parseBan` in `uplink/internal/verify/answer.go` onto the
  `Ban` type's doc comment (comments sit at the level of public members).
- [X] T038 [US4] Keep unreported counts across restarts, per data-model.md "Counts" and
  contracts/config-file.md:
  - on stop, `uplink/internal/verify/report.go` writes every server's counts not yet accepted
    to `<StateDir>/counts.json`, atomically with mode 600, keyed by server name;
  - at start they are added back and the file is removed;
  - a damaged file is ignored and removed, and entries for servers no longer configured are
    dropped;
  - wired in `uplink/cmd/ll-verify/main.go`;
  - tests in `uplink/internal/verify/report_test.go`.

## Phase 10: Fixes from review

- [X] T039 [US4] In `uplink/cmd/ll-verify/main.go`, set each port's `ReadTimeout` to its
  `WriteTimeout`: net/http drains a refused request's declared body with no read deadline, so
  a client that never sends it held a connection slot. Test it in
  `uplink/cmd/ll-verify/main_test.go`.
- [X] T040 [P] [US1] In `uplink/internal/verify/memory.go`, log "memory written again" only
  after a write happened, not after a tick the batching skipped. Test it in
  `uplink/internal/verify/memory_test.go`.
- [X] T041 [P] [US1] Apply FR-016's slow-answer rule to the units and season paths in
  `uplink/internal/verify/server.go` and data-model.md; test it in
  `uplink/internal/verify/server_test.go`.
- [X] T042 [P] Make `ll-verify-testsite` create `-dir` and reuse its certificate and key across
  restarts, with a test; fix the quickstart's build command (releases carry only
  `ll-verify`), register the tagged test account at the first start, and keep the setup's
  switches on scenario restarts.
- [X] T043 [P] Document the endpoint syntax and uniqueness in contracts/config-file.md; the
  install step after a source build in `uplink/README.md`; the accepted loss of counts on a
  crash (data-model.md) and the accepted double count after a lost `204`
  (contracts/verification-protocol.md); qualify the changelog lines in English and Russian.

---

## Dependencies & Execution Order

**Phases:**
- **Phase 1 → Phase 2:** T003–T013 depend only on T001–T002. T011 needs T005. T013 needs
  T005 and T007.
- **Phase 3 (US1)** depends on Phase 2. T014 needs T007, T009, T011, T013. T016–T019
  follow T014.
- **US2–US4** extend `server.go` after T014, so they run in order: T020 → T022 → T024. Their
  tests follow each change.
- **T025** (reports) needs T011 and T014.
- **US5 and Phase 8** can follow once US1–US4 are complete.

**Parallel opportunities:**
- In Phase 2, T003/T004, T005/T006, T007/T008, T009/T010 and T013 touch different files.
- T027, T029 and T030 are independent of the server code.

**Parallel example (Phase 2):**

```text
T003 config.go + T004 config_test.go
T005 sign.go + T006 sign_test.go
T007 answer.go + T008 answer_test.go
T009 memory.go + T010 memory_test.go
```

## Implementation Strategy

1. **MVP:** Phases 1–3. A host can run the program, answer from memory when the website fails,
   and stay on loopback. Validate with the quickstart's "Website down" and "Website slow".
2. **Then** US2 and US3, which complete the ban rules and the signing guarantees (both P1:
   nothing ships without them).
3. **Then** US4: caps and reports.
4. **Then** US5 docs and the polish phase.

Everything ships in the one pull request.
