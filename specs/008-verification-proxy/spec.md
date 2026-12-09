# Feature Specification: Verification Proxy

**Feature Branch**: `008-verification-proxy`

**Created**: 2026-12-09

**Status**: Draft

**Input**: User description: "A host program, kept in this repository next to the replay
upload service, that sits between the game server and the website for the
player-verification integration and its units and season lists.

The game server talks to it on the host's loopback interface using exactly the website's
existing contract, so the addon does not change and pointing a server back at the website
is a configuration change. The program forwards every check to the website and signs each
request with the key of the game server it speaks for, so the website secret no longer
travels inside addresses. While the website answers, its answer passes through unchanged
and bans apply at connect.

When the website cannot be reached or does not answer in time, the program answers players
it verified before from what it remembers, and tells unknown players that the check is
unavailable. The website learns about it and alerts its operators.

The program keeps a small footprint on the host:
- no port reachable from outside;
- outbound connections only to the configured website;
- bounded resource use;
- nothing that reveals more about the host than the game server's checks already do.

Operator decisions already made:
- the addon's response contract does not change;
- the engine's custom request headers do not work at runtime;
- one key per game server;
- alerts reach people through the website, never directly from a game host;
- the work ships as one pull request in this repository."

## Current State

- **Verification today.** `LL_PlayerVerificationComponent` (`scripts/game/Core/LL_PlayerVerification.c`)
  is configured by `$profile:LL_PlayerVerification.json`: `Enabled`, `ApiUrl`,
  `PlayerEndpoint`, `UnitsEndpoint`, `SeasonEndpoint`, `Secret`, `TimeoutSeconds` (default 10,
  clamped 1–120), `EnforceBans`, `Whitelist`.
  - The file is read when the game mode initialises.
  - Without `Enabled` the integration is inert.
- **When a check runs.** One REST GET per player when the engine reports the player's
  identity audit as successful, and one per connected player on `/verify on`.
  - The request is `<ApiUrl>/<PlayerEndpoint>?arma_id=<identity>&secret=<Secret>`.
  - The check is asynchronous. The join is not held; a late answer delays only the rename
    and any kick.
- **How the answer is handled.**
  - A 200 renames the player from `callsign` and `unit`. With `EnforceBans`, it kicks a
    player whose `active_bans` is not empty and who is not whitelisted.
  - Any 200 body is accepted without validation.
  - A 404 kicks as "not registered". A 401 kicks as "API rejected our secret".
  - Every other outcome, a timeout included, kicks under the fail-closed rule. The log reads
    "unexpected HTTP <code>" or "request failed (rest result <n>)".
  - Whitelisted identities are never kicked; they only fetch their name.
  - `/verify off` suspends checks for the session. `/verify on` resumes them and re-checks
    every connected player.
- **Units and season.** The same secret serves the units list and the season standings that
  the statistics panel fetches at session start and on each admin refresh.
  - If the units list fails, the panel falls back to the units seen in the game.
  - If the season standings fail, that tab stays unavailable.
- **The secret travels in the query string.** The official REST documentation states that
  custom headers are not supported, and the operator has ruled that `RestContext.SetHeaders`
  does not work at runtime. Every proxy, edge and access log between the game server and the
  website can therefore record the secret. That secret returns account details for any
  identity.
- **Observed in production over 30 days:**
  - 186 fail-closed kicks in total.
    - 181 came from one seven-minute outage of the network route between a game host and
      the website, while the website itself was healthy.
    - 5 came from the website answering after 13–21 s while it was overloaded.
  - Every refused player reconnected within 50–99 s.
  - Both kinds were logged as `request failed (rest result 8)`, which is
    `EREST_ERROR_CREATE`, not `EREST_ERROR_TIMEOUT`.
- **Measured on a Linux dedicated server on 2026-12-09, with the integration pointed at a
  local test endpoint and no players connected:**
  - The engine reaches a plain-text address on `127.0.0.1`. It speaks HTTP/1.1 and offers an
    HTTP/2 upgrade, which the endpoint may ignore.
  - The REST context sends one request at a time; the next leaves only when the previous one
    has ended.
  - The timeout counts from when a request is queued, not from when it is sent. With
    `TimeoutSeconds` 10, a request queued behind a slow one was dropped 10.0 s after it was
    queued, 2 s after it was sent. With 30, the same happened at 30.0 s.
  - So every slow answer delays every check queued behind it. That is how a slow website
    turned into refused players.
  - 78–88% of each game day's verified players had been verified on an earlier day.
- **The replay upload service** (feature 005, `uplink/`) runs one instance per game server.
  - It is outbound only: its FR-030 forbids a listening port.
  - It refuses redirects and ignores proxy settings.
  - It signs uploads with headers, with one shared key or one key per server. The server
    name is not part of the signature.
  - A listening program is therefore a separate program in the same Go module, and 005's
    FR-030 stays true for the uploader.

## Clarifications

### Session 2026-12-09

- Q: Does the addon change? → A: No. The program answers the addon's existing requests, and
  only the server's `$profile:` configuration points at it.
- Q: Can the addon send the secret in a request header? → A: No; the operator ruled that
  runtime custom headers do not work.
- Q: May the program trim or reshape answers? → A: No. Live answers pass through unchanged,
  and a remembered answer is never altered: a ban in it still applies, even after its expiry
  time, until the website answers again.
- Q: Signing identity: per game server or per host? → A: Per game server, each with its own
  key, as already decided. How many processes a host runs is a plan decision.
- Q: How do people learn about problems? → A: Through the website, which alerts its
  operators. A game host contacts nothing but the configured website.
- Q: What may the program change on the host? → A: Nothing reachable from outside, outbound only to a
  website address the host already uses today, bounded resource use, nothing that reveals
  the host beyond what its checks reveal today.
- Q: When the website refuses the program's own signature or time, what do players get?
  → A: The same as when the website is unreachable: remembered players are answered from
  memory, and unknown players get 503 (FR-013).
- Q: What does a remembered answer hold? → A: Only the fields the addon reads, in the
  website's shape, with the other fields empty. No personal account identifiers are stored
  on game hosts (FR-017).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Registered players get in when the website is down or slow (Priority: P1)

A player who was verified before connects while the game server cannot reach the website,
or while the website is too slow. They are let in and renamed as usual. A player the
program has never verified is refused, as today.

**Why this priority**: every refused player observed in the last month was refused because
of the website or the route to it, not because of the player.

**Independent Test**: on a dedicated server running the demo world against the test
website, verify a test account once. Then make the website unreachable from the host and
reconnect that account and a never-seen account.

**Acceptance Scenarios**:

1. **Given** an account verified before and the website unreachable, **When** it connects,
   **Then** it is let in and renamed exactly as the website's last answer said.
2. **Given** an account never verified by the program and the website unreachable, **When**
   it connects, **Then** it is kicked under the fail-closed rule, and the server log shows
   HTTP 503.
3. **Given** the website answering only after 25 s, **When** a verified account connects,
   **Then** it is let in from memory before the addon's timeout runs out.
4. **Given** the route to the website hanging without failing, **When** accounts connect one
   after another, **Then** none waits the full deadline after the first.

---

### User Story 2 - Bans keep working (Priority: P1)

A ban set on the website refuses the player at their next connect, exactly as today.
Remembered answers never let a banned player in while the website can say otherwise.

**Why this priority**: remembering answers must not become a way around a ban.

**Independent Test**: with the test website up, ban the test account and reconnect it; lift
the ban and reconnect it again.

**Acceptance Scenarios**:

1. **Given** the website up and the account banned there, **When** it connects, **Then** it
   is refused with the website's ban reason, even though the program remembers it unbanned.
2. **Given** the website up and the account no longer registered, **When** it connects,
   **Then** it is refused as not registered, and the program forgets it.
3. **Given** a remembered answer that carries a ban, **When** the account connects while the
   website is unreachable, **Then** the ban is applied, even if its expiry time has passed.
4. **Given** a ban issued while the website was unreachable, **When** the program reaches
   the website again and an admin runs `/verify on`, **Then** the banned player is refused.

---

### User Story 3 - The website secret stays on the host (Priority: P1)

The secret the game server sends only works with the program on the same host. What
travels to the website is a signature per request, made with that game server's key.

**Why this priority**: the secret currently appears in addresses that intermediaries log,
and it unlocks account details for any identity.

**Independent Test**: run checks through the program and inspect the requests that reach the
test website.

**Acceptance Scenarios**:

1. **Given** a check through the program, **When** the request reaches the website, **Then**
   its address contains no secret, and it carries the server's name and signature.
2. **Given** a request to the program without the right local secret, **When** it arrives,
   **Then** it is refused with 401, and nothing is sent to the website.
3. **Given** a captured request to the website, **When** its signed text is compared with any
   other request, **Then** the signature covers the server name, the path with the
   identity, the time and the body.

---

### User Story 4 - The program leaves the host as it was (Priority: P1)

Installing the program opens nothing to the outside and contacts nothing new. It cannot slow
the game server down, and nothing it does reveals the host's address.

**Why this priority**: the game server shares the host; nothing the program does may cost it
players.

**Independent Test**: on the test host, compare the listening sockets and the firewall
ruleset before and after installation. Then put the program under heavy local load during a
game and compare the game server's frame rate.

**Acceptance Scenarios**:

1. **Given** the program installed, **When** the host's listening sockets and firewall
   ruleset are listed, **Then** only loopback sockets were added, and no rule changed.
2. **Given** heavy local request load, with and without the right local secret, during a
   game, **When** it runs:
   - the game server's frame rate and connections are unaffected;
   - the program stays within its limits;
   - requests to the website stay within FR-024.
3. **Given** anything the program sends, logs or stores, **When** it is inspected, **Then**
   it contains no host address, no local secret and no key.

---

### User Story 5 - Going back is a configuration change (Priority: P3)

A server owner can stop using the program at any time: restore the previous verification
configuration and restart the game server. This works until the website stops accepting the
old secret.

**Independent Test**: on the demo world, switch a server to the program and back.

**Acceptance Scenarios**:

1. **Given** a server using the program, **When** its saved previous configuration is
   restored and the server restarts, **Then** verification works directly against the
   website.

### Edge Cases

- **The program restarts while players connect:** requests arriving during the restart
  wait, and are answered within the deadline.
- **The program is stopped or crashed:** checks fail closed as today. The website notices
  the missing reports and alerts.
- **First start with empty memory during an outage:** every player is unknown and refused,
  as today.
- **The website answers 200 with a body that is not a valid answer for that identity** (an
  edge page, truncated or malformed data): treated as unreachable. It is never passed on
  and never remembered.
- **Answers that are not the website's own:**
  - a 404 that is not its "not found" body, a 401 that is not its own refusal, any 403, 3xx,
    429, other 4xx or 5xx: treated as unreachable;
  - a 3xx is never followed.
- **The identity's letter case differs between request and answer:** it is the same
  identity.
- **The memory file is damaged:** it is set aside, and the program starts with empty memory.
- **Two game servers on one host:** each has its own local port, local secret, key and
  name. Remembered answers are shared, because an answer does not depend on the server.
- **The host clock drifts:** the program signs with host time corrected by the offset it
  measures from the website's answers. It needs no time-sync or firewall change.
- **An answer larger than any valid answer:** it is refused, never cut short.
- **The units or season list fails:** the game server gets 503; these lists are never
  remembered.
- **The configuration is missing or unsafe** (readable by others, no game servers, a listen
  address other than 127.0.0.1, an upstream that is not https): the program refuses to
  start and says why.
- **`/verify on` with 127 players:** every check is answered within the deadline.

## Requirements *(mandatory)*

### Functional Requirements

**Contract with the game server**

- **FR-001**: The program MUST accept the paths and parameters the addon sends for the
  player check, the units list and the season standings, as listed in its configuration.
  It MUST answer only with responses the addon already handles:
  - 200 in the website's shape;
  - 404 for "not registered";
  - 401 for a wrong local secret;
  - 503 for unavailable.
- **FR-002**: Every listening socket MUST be bound to the literal address `127.0.0.1`: no host
  name, no wildcard, no IPv6. At start the program MUST check every socket it creates or
  inherits, and refuse to start if any is bound elsewhere. Each game server it serves has its
  own local port and local secret.
- **FR-003**: A request without the right local secret MUST be refused with 401, and nothing
  MUST be sent to the website.
- **FR-004**: A request whose identity is not well formed MUST be refused with 400, and
  nothing MUST be sent to the website.
- **FR-005**: A request arriving while the program restarts MUST be answered once the
  restart completes, within the deadline.

**Contract with the website**

- **FR-006**: The program MUST connect, outbound only, to the configured website address,
  resolving it through the host's resolver. On each host that address MUST be one the host
  already contacts today.
- **FR-007**: The website address MUST use https with certificate verification. The program
  MUST NOT follow redirects (a 3xx is a failure) and MUST ignore proxy settings from the
  environment.
- **FR-008**: Every request to the website MUST carry the server's name and a signature made
  with that server's key. The signature covers a protocol identifier, the server name, the
  method, the path with its query, the time and the body.
  - A request replayed more than five minutes later, or changed in any of these, fails the
    website's check.
  - The key is never the replay upload key.
- **FR-009**: The address sent to the website MUST be rebuilt from the checked parameters
  only. It never contains the local secret or anything else from the incoming request.
- **FR-010**: The protocol MUST be documented in this repository's `contracts/` with test
  vectors, in terms any website can implement, as feature 005 documents its upload protocol.
  The protocol covers the signed requests, the answers the program relies on, and the
  report of FR-020.

**Answers**

- **FR-011**: When the website answers a player check with 200 and a valid answer for the
  same identity (letter case ignored), the program MUST pass the body through unchanged, and
  remember it with the time it was received.
- **FR-012**: When the website answers with its own "not found", the program MUST pass it
  through and forget the player.
- **FR-013**: When the website answers with its own refusal of the signature or time, the
  program MUST NOT pass that refusal on, because the addon would blame its local secret. It
  MUST answer as when the website cannot be reached (FR-014): remembered players from memory,
  unknown players with 503. The fault is the host's, not the player's, and the website
  alerts from its own refusals.
- **FR-014**: When the website cannot be reached, the program MUST answer from memory. That
  covers a connection failure, no complete answer within the deadline, any answer listed
  under Edge Cases as not the website's own, or an invalid 200.
  - A remembered player gets the remembered body, unchanged.
  - A player the program does not remember is still checked against the website within the
    deadline. Only if that check fails does the player get 503.
- **FR-015**: Each game server entry MUST set the program's deadline for a website answer:
  2 s by default, at most 10 s.
  - The game server sends its checks one at a time and counts its timeout from when a check
    is queued, so every second spent on one check is a second off every check behind it.
  - The documentation tells server owners to pair the program with `TimeoutSeconds` 30.
- **FR-016**: After a failed request, or a live answer that took longer than a quarter of the
  deadline (0.5 s at the default), remembered players MUST be answered from memory without
  asking the website.
  - A slow answer is still used for its own check.
  - A slow units list or season standings counts too: the game sends them through the same
    queue.
  - This lasts until a background check of the website succeeds within a quarter of the
    deadline.
  - A website that answers, but slowly, would otherwise hold the game's one-at-a-time queue
    for every remembered player behind it.
  - That check runs at most every 10 s at first and backs off to 60 s, with jitter.
  - The program keeps one such check per game server, so one server's refused key does not
    hold back the others.
- **FR-017**: A remembered answer MUST hold only the fields the addon reads: `callsign`,
  `unit`, `active_bans` (type, reason, expiry) and `badges`. It is served in the website's
  shape, with every other field empty. No personal account identifiers are stored on the
  host. Live answers still pass through unchanged.
- **FR-018**: The units list and season standings MUST be passed through and never
  remembered. When the website cannot be reached, they get 503.
- **FR-019**: A remembered answer older than 30 days MUST NOT be used and MUST be deleted.

**Visibility**

- **FR-020**: Every 30 seconds, for each game server, the program MUST send the website one
  signed report.
  - It contains: the program version (`v<n>.<n>.<n>`), and integer counts since the previous
    report of answers from memory, 503 answers, local-secret refusals, and website failures
    by fixed kind.
  - It contains no text from errors, no address, no identity and no secret, and is at most
    1 KiB.
  - A failed report is not resent; its counts roll into the next one.
- **FR-021**: Logs MUST NOT contain secrets, keys, request addresses, identities or network
  error text. They are aggregated, not one line per request.

**Host footprint**

- **FR-022**: The program MUST NOT require any inbound firewall rule, port reachable from
  outside, time-sync change, or kernel setting change.
- **FR-023**: The program MUST run as its own unprivileged account under operating-system
  limits on processor share, memory, tasks and open files, at the lowest scheduling priority,
  with a read-only view of the system except its own state.
  - It never reads or writes the game server's profile.
  - Its configuration and memory are readable only by its own account.
- **FR-024**: Website requests MUST be capped per game server at 8 in flight and 50 per
  second. Requests beyond the cap are answered per FR-014.
- **FR-025**: Local requests MUST be capped:
  - connections per port;
  - header size and header-read time;
  - no request bodies.

  Answers from the website above the largest valid size are refused. Writes of the memory
  file are batched to at most one per 10 s.
- **FR-026**: Server names MUST be neutral labels: no provider, place, host name or address.
  Documentation, examples and tests use placeholders.

**Coexistence**

- **FR-027**: The program MUST be separate from the replay upload service. Feature 005's rule
  that the upload service never listens stays true, and stopping either one leaves the other
  unaffected.
- **FR-028**: Without a configuration file the program MUST NOT start. The addon's own
  behaviour without `Enabled` stays inert.

### Key Entities

- **Game server entry**: a neutral name, local port, local secret, signing key, deadline,
  and the endpoint paths the addon uses.
- **Remembered answer**: an identity in lower case, the fields listed in FR-017, and the time
  they were received.
- **Report**: a game server name, the program version, the counts of FR-020, the time.

## Success Criteria *(mandatory)*

### Measurable Outcomes

These are measured on a dedicated server running the demo world against a test website.
Socket listings and load tests run only on a test host.

- **SC-001**: With the website unreachable for 10 minutes:
  - every account verified before is let in and renamed within 5 s of connecting;
  - every unknown account is refused.
- **SC-002**: With the website up, a ban refuses the account at 10 of 10 connects, as today.
- **SC-003**: With the website answering only after 25 s, no account verified before is
  refused.
- **SC-004**: During a 10-minute run of checks, no address that reaches the website contains
  a secret.
- **SC-005**: The listening sockets and the firewall ruleset differ before and after
  installation only by loopback sockets.
- **SC-006**: Under 1,000 local requests per second for 60 s during a game, with and without
  the right secret:
  - the game server's frame rate stays within 5% of its rate without that load;
  - the program stays within its operating-system limits;
  - website requests stay within FR-024.
- **SC-007**: Restarting the program ten times during a stream of checks refuses no player.
- **SC-008**: Over a 24-hour run, the reports, logs and memory contain no secret, key, host
  address or network error text.
- **SC-009**: `/verify on` with 127 players is answered in full with no refusal.
- **SC-010**: Switching a server from the program back to the website takes one restored file
  and one restart.

## Assumptions

- The game server shares the host's network namespace, as the measurement above did.
- A runnable test website implementing `contracts/` is part of this feature's test tooling,
  alongside the in-process receiver used by the Go tests, as in feature 005.
- The website implements the protocol in its own repository. Its alerts, including those
  raised from its own refusals of a server's signatures, are that repository's concern.
- Any proxy or edge in front of the website passes the signature headers and the query
  string unchanged. This was confirmed on 2026-12-09 for the operator's route.
- Once every server uses the program, the website stops accepting the shared secret.
- Banned players already connected when a ban is issued are handled as today, by an admin
  running `/verify on` once the website answers again.
- The changelog entry and the setup section of `uplink/README.md` are part of this feature.
