# Data Model: Verification Proxy

## Configuration

Loaded once at start; rules in [contracts/config-file.md](contracts/config-file.md).

- **Config**: `Website`, `StateDir`, the four endpoint paths, `Servers`.
- **Server entry**: `Name`, `Port`, `LocalSecret`, `Key`, `DeadlineSeconds`.

## Per game server state (in memory)

| Field | Meaning |
|-------|---------|
| mode | `live`: checks go to the website. `memory`: checks are answered locally until a background check succeeds. |
| next background check | due time while in `memory`; the delay goes 10 s, 20 s, 40 s, 60 s (cap), with ±20 % jitter |
| in-flight checks | at most 8 |
| token bucket | 50 per second |
| counts | see [Counts](#counts) |
| last report timestamp | the timestamp of the last accepted report, so the next is always later; a refused report does not move it |

**Mode transitions:**

| From | Event | To |
|------|-------|----|
| `live` | a check fails: `connect`, `timeout`, `status`, `invalid` or `refused` | `memory`, with the first background check due 10 s later |
| `live` | a check succeeds but took longer than a quarter of the deadline (counted as `timeout`) | `memory`, with the first background check due 10 s later; the slow answer is still used for its check |
| `memory` | a background check gets `400 {"error":"arma_id_required"}` within a quarter of the deadline, or a report is answered `204` within a quarter of the deadline | `live` |
| `memory` | a background check fails or is slower than a quarter of the deadline | `memory`, with the next check due after the doubled delay |

A check that hits the cap is answered locally without changing the mode.

## Clock offset (one per process)

The offset is the website's `Date` minus the host clock, in whole seconds. It is updated from
every answer that carries a `Date`. Signing time is the host clock plus the offset.

## Remembered answer

Kept in a map keyed by the identity in lower case, and persisted in the memory file.

| Field | Source |
|-------|--------|
| `callsign` | string |
| `unit` | `null` or `{ "name", "tag" }` |
| `active_bans` | list of `{ "type", "reason", "expires_at" }`; `expires_at` is a string or `null` |
| `badges` | list of strings |
| `received` | UTC time of the website answer |

**Rules:**
- Stored only from a valid `200` for the same identity, letter case ignored. Each new valid
  answer replaces the old one.
- Deleted when the website answers with its own `404 {"error":"not_found"}`.
- Never used when older than 30 days. Purged at start and hourly.
- **Served** as: `{"callsign":…,"steam_id":"","discord_id":null,"arma_id":"","badges":[…],"unit":{"name":…,"tag":…,"role":""}|null,"active_bans":[…]}`.

**Memory file** (`<StateDir>/memory.json`): `{"version":1,"answers":{"<identity>":{…fields above…}}}`.
- Written atomically (temporary file, then rename) at most every 10 s when something
  changed, and once at shutdown.
- An unparseable file is set aside at start.

## Counts

Per game server, since the last accepted report:

| Count | Incremented when |
|-------|------------------|
| `fromMemory` | a player check is answered with a remembered answer |
| `unavailable` | a check is answered `503` |
| `localRefused` | a request from the game side has the wrong local secret |
| `failures.connect` | name resolution, connection or TLS fails |
| `failures.timeout` | no complete answer arrives before the deadline |
| `failures.status` | an answer is not one of the website's own |
| `failures.invalid` | a 200 is not a valid answer |
| `failures.refused` | the website answers with its own 401 |
| `failures.capped` | the server's limit on website checks is reached |

A report carries the counts. When the website accepts it (`204`), the counts start again
from zero; otherwise they keep growing into the next report. The same counts feed the
per-minute log summary.

Counts not yet accepted survive a restart:
- they are written to `<StateDir>/counts.json` (mode 600, atomically) when the program stops;
- they are added back at the next start, and the file is then removed;
- a file that does not parse is ignored and removed.

Without this, answers given from memory before a restart (for example under a refused key)
would never reach the website's alerts.

Counts are lost if the program crashes before they are written. This is accepted: a
condition that lasts shows again in the next reports, and a program that stays down stops
reporting, which the website alerts on.

## Local request handling

**Every request:**
1. **Method:** anything but `GET`, or any request body → `405` or `400`.
2. **Path:** not one of the three configured paths → `404 {"error":"not_found"}`, never
   forwarded.
3. **Secret:** a missing or wrong `secret` (constant-time compare) → `401
   {"error":"unauthorized"}`; `localRefused` + 1; nothing is sent.

**Player path:**
4. **Identity:** `arma_id` not a well-formed identity → `400 {"error":"arma_id_required"}`;
   nothing is sent.
5. **Cap reached:** a remembered answer → `200`; otherwise → `503 {"error":"unavailable"}`.
6. **Mode `memory` and the player is remembered:** the remembered answer → `200`, without
   asking the website.
7. **Otherwise** (mode `live`, or a player not remembered): a signed `GET` to the website,
   with the deadline.
   - **Valid `200`:** passed through unchanged and remembered.
   - **Its own `404`:** passed through and forgotten.
   - **Slow:** either of the two above, if it took longer than a quarter of the deadline,
     also counts `timeout` + 1 and switches the mode to `memory`.
   - **Anything else:** counted by kind, and the mode switches to `memory`. A remembered
     player → `200` from memory; otherwise → `503 {"error":"unavailable"}`.

**Units and season paths:**
8. **Mode `live`:** a signed `GET`. A `200` with a JSON body is passed through; if it took
   longer than a quarter of the deadline it also counts `timeout` + 1 and switches the mode to
   `memory`, since the game sends lists through the same one-at-a-time queue as its checks.
   Anything else is counted, switches the mode, and answers `503`.
9. **Mode `memory`:** `503`.
