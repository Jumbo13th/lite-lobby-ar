# Research: Verification Proxy

## R1. Can the game server reach a plain-text loopback address?

**Decision**: Yes. The program listens with plain HTTP/1.1 on `127.0.0.1`.

**Rationale**: Measured on 2026-12-09.
- A Linux dedicated server (game 1.9.0.42, no players) had its verification `ApiUrl` set
  to `http://127.0.0.1:<port>`.
- Its season and units requests arrived at a local endpoint as `HTTP/1.1` requests with
  `Connection: Upgrade, HTTP2-Settings`.
- The endpoint ignored the upgrade and answered with HTTP/1.1, which the engine accepted.

**Alternatives considered**: https on loopback. It needs a certificate the engine trusts and
adds nothing that staying on the loopback interface does not already give.

## R2. How the engine's REST context times requests

**Decision**:
- Each check gets a deadline of 2 s by default (`DeadlineSeconds`, at most 10).
- After a failure, or a live answer slower than a quarter of the deadline, remembered
  players are answered from memory at once, until a background check succeeds within a
  quarter of the deadline.
- Players the program does not remember are still checked live.
- Server owners pair the program with `TimeoutSeconds` 30.

The slow-answer rule came from verification. With 0.9 s answers and a 1 s deadline the
program stayed live, and five queued checks took 4.5 s. At the default deadline, a website
answering in 1.9 s fits only about 15 checks of a 127-player burst into 30 s. Under load
right after a tier release the website answered in 0.2–0.6 s (median, 2026-12-02).

Checking unknown players live keeps a slow but working website able to admit new players.
They are 12–22% of a night's players, so their checks barely lengthen the queue.

**Rationale**: Same measurement.
- The season request (answer delayed 25 s) and the units request (delayed 15 s) were
  queued two seconds apart.
- The units request reached the endpoint only when the season request ended. The context
  sends one request at a time.
- With `TimeoutSeconds` 10, the season request was closed after 10.0 s. The units request
  was then closed 2.0 s after it was sent, which is 10.0 s after it was queued. With 30, the
  units request was closed 7.0 s after it was sent, 30.0 s after it was queued. Both
  failures were logged as HTTP 0.

So the timeout counts from queuing. Every second one check spends waiting is a second off
every check behind it. This is the mechanism behind the 13–21 s answers that refused
players: an overloaded website delays a queue, not one player. A short deadline keeps the
queue moving, and a long `TimeoutSeconds` gives a burst of joins (or `/verify on`) room.

With answers from the website taking about 0.1 s through an edge, 127 queued checks take
about 13 s.

**Alternatives considered**:
- Answering only after the website answers: one slow answer stalls the queue.
- Answering from memory first and checking the website later: bans would apply only on the
  next connect, which the operator rejected.

## R3. Do the signature headers and the query survive the website's edge?

**Decision**: The protocol carries its authentication in `X-LL-*` headers, and signs the path
and query exactly as sent.

**Rationale**:
- On 2026-12-09 a signed `GET` with a deliberately unordered query (`?b=2&a=1`) was sent from
  a game host to the replay protocol's file path. It went both through the website's
  content-delivery edge and directly.
- Both answered with the website's own `404 {"error":"not_found"}`, so the headers, the path
  and the query arrived unchanged.
- The edge added `Cache-Control: public, max-age=0` because the website sent none. The
  contract therefore requires `Cache-Control: private, no-store` on every answer.

**Alternatives considered**: none needed.

## R4. Clock

**Decision**:
- The program measures the offset between the host clock and the website's `Date` header
  on every answer, and signs with host time plus that offset.
- It requires no time-sync or firewall change.

**Rationale**: game hosts have been seen running seconds fast when time sync was not
reachable. The website's 300 s window absorbs drift, and the offset correction removes the
dependency entirely.

**Alternatives considered**:
- Requiring time sync: it adds a host change the feature must not require.
- A wider window: a captured request would stay usable for longer.

## R5. Listening sockets and restarts

**Decision**:
- **Socket activation:** under systemd socket activation (`LISTEN_PID`/`LISTEN_FDS`, read
  with the standard library), the program takes the inherited sockets and matches them to
  servers by local port.
- **Otherwise:** it binds `127.0.0.1:<Port>` itself.
- **Checks:** every socket is checked to be bound to `127.0.0.1`.
- **Keep-alive** is off on the local server, so a restart leaves no connection half-served.

**Rationale**: while the service restarts, the kernel keeps the listening socket and queues
connections, so a check arriving then is answered when the new process starts (FR-005).
Binding itself keeps the program usable in tests and on hosts without systemd.

**Alternatives considered**: a third-party activation library (the module has no
dependencies); named descriptors (ports already identify servers).

## R6. Outbound client

**Decision**: reuse the replay service's transport rules, as `send.Transport` does:
- proxy settings ignored;
- redirects never followed;
- standard TLS verification.

Add HTTP/2 health pings (`http.HTTP2Config` `SendPingTimeout`/`PingTimeout`), and drop idle
connections after a deadline is missed.

**Rationale**: a connection that stalls without failing must not hold every later check for a
full deadline. A redirect or a proxy would send traffic somewhere other than the configured
website.

**Alternatives considered**: per-request connections. They cost a TLS handshake per check
on a path where every 0.1 s counts (R2).

## R7. Answers from memory: one state per game server

**Decision**:
- Each game server entry has its own state: "website answering" or "answering from memory".
- Any failed check, or a refusal, switches that server to memory.
- A background check (signed `GET` of the player path without a query, answered `400`
  `arma_id_required` when all is well) or an accepted report switches it back.
- Checks back off from 10 s to 60 s, with ±20 % jitter.

**Rationale**: a refused key is a per-server fault (FR-013). Network failures hit all servers
on a host alike, and two to four checks a minute per server cost nothing. The spec was
amended from "per host" accordingly (FR-016). The reachability check reuses the player path,
so it needs no new website endpoint.

**Alternatives considered**: one state per host (a refused key on one server would degrade
its neighbours); a health endpoint (it proves neither the route nor the key).

## R8. What is remembered

**Decision** (operator, FR-017):
- A remembered answer keeps `callsign`, `unit.name`, `unit.tag`, `active_bans[].type`,
  `active_bans[].reason`, `active_bans[].expires_at` and `badges`, with the time received.
- It is served in the website's shape: `steam_id` is `""`, `discord_id` is `null`, `arma_id`
  is `""`, `unit.role` is `""`.
- Bans are served as remembered, even after their expiry time.
- Entries older than 30 days are purged at start and hourly.

**Rationale**: the addon reads exactly those fields (`LL_PlayerVerificationResponse`). Keeping
an expired ban errs on the safe side until the website answers again.

**Alternatives considered**: the whole body. It stores personal account identifiers on game
hosts; the operator rejected it.

## R9. Limits

**Decision**:
- **Per game server:** at most 8 website checks in flight and 50 per second (token bucket).
  Over that, a check is answered locally and counted as `capped`.
- **Local listener, per port:** at most 32 open connections; request headers within 2 s and
  4 KiB (the HTTP server adds its own 4 KiB allowance, so about 8 KiB in effect); only `GET`, with no body; answers written within the deadline plus 5 s.
- **Answers read:** player 64 KiB; units and season 1 MiB, refused if larger.
- **Memory file:** written at most once every 10 s.

**Rationale**:
- The addon sends one check at a time per server (R2), so the caps never touch real traffic.
  They bound what anything else on the host holding a local secret could make the program
  send.
- 50 per second clears a 127-player `/verify on` in about 3 s even at the cap.
- The answer sizes are far above the largest real answers (a full player answer is under
  1 KiB; the addon accepts units up to 64,000 characters).

**Alternatives considered**: no caps (unbounded outbound work from a local caller).

## R10. Process layout

**Decision**:
- One process per host serving every game server on it, as a separate command, `ll-verify`,
  in the existing Go module.
- It is built by the same CI workflow and attached to the same releases.
- It runs as its own system user.

**Rationale**:
- Feature 005's FR-030 forbids the replay uploader to listen.
- One process means one memory: an answer does not depend on which server asked.
- The module already carries the signing, transport and atomic-write patterns.

**Alternatives considered**: one instance per server (split memory, more units); a feature of
the uploader (breaks 005's rule and couples a best-effort uploader to every join).

## R11. Visibility

**Decision**:
- **Reports:** one signed report per server every 30 s, counts only, per the contract.
- **Logs:** one summary line per server per minute while anything happened, plus a line when
  a server switches between "website answering" and "answering from memory". Logs carry
  only counts, the failure kind and the server name.
- No local metrics file (the spec dropped it).

**Rationale**: the website is where people are told; the host cannot reach them. Network
errors carry addresses in their text, so only the failure kind is ever logged or sent.

**Alternatives considered**: per-request logs (volume, identities); a metrics file (no story
needs it).

## R12. Test tooling

**Decision**:
- **Package `uplink/internal/verify/verifytest`:** a website side for tests. It implements
  `contracts/verification-protocol.md`, with switches for unreachable, slow, banned, not
  registered and refused.
- **Command `uplink/cmd/ll-verify-testsite`:** serves that same handler over https with a
  self-signed certificate written next to it. Test hosts trust the certificate through
  `SSL_CERT_FILE`, which Go honours on Linux, so the program has no test-only setting.

**Rationale**: the demo-world scenarios on a dedicated server need a website whose behaviour
can be set (Testability).

**Alternatives considered**: a real website on the test host (too heavy, and its data is not
test data).
