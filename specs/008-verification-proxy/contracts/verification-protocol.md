# Contract: verification protocol `ll-verify/1`

This contract covers what the verification program sends to the website and what the
website answers. A website can implement its side from this document alone.

The program is the only client. The website never calls it, and nothing outside the host
can reach it.

## Transport

- **Address:** HTTPS only, to the website address in the program's configuration (for
  example `https://example.org`). Every path below is relative to that address and is
  configurable; the defaults are shown.
- **Redirects and proxies:** the program never follows a redirect and ignores proxy
  settings. A 3xx is a failure.
- **Request size:** a request carries a body only on `POST`, and that body is at most
  1,024 bytes.
- **Answer size:** answers up to 65,536 bytes are read for the player check, and up to
  1,048,576 bytes for the units list and the season standings. A larger answer is
  refused, never truncated.
- **Answers the website must send:** every answer carries a `Date` header, because the
  program corrects its clock from it. Every answer also carries
  `Cache-Control: private, no-store`.

## Authentication

Every request carries four headers:

| Header | Value |
|--------|-------|
| `X-LL-Server` | the game server's name: 1 to 64 characters of `a-z`, `0-9`, `-` |
| `X-LL-Timestamp` | Unix seconds: the host clock plus the offset measured from the website's `Date` |
| `X-LL-Content-SHA256` | lowercase hex SHA-256 of the body; of the empty string when there is none |
| `X-LL-Signature` | lowercase hex HMAC-SHA256 of the canonical string, keyed with that server's key |

**The canonical string** is six fields joined with a single line feed, with no final line
feed:

1. the literal `ll-verify/1`;
2. the server name;
3. the method;
4. the path from the root of the website's host, with its query exactly as sent (no `?`
   when there is no query);
5. the timestamp;
6. the content hash.

The protocol identifier keeps a signature from ever matching one made for another
protocol.

**Keys:**
- One key per game server.
- At least 32 characters, used as UTF-8 bytes.
- Never the same as any key used for another protocol.

**The website checks, in this order, from the headers alone and before reading any body:**
1. If any `X-LL-` header is present, the request is judged by this section alone. Any
   other credential it carries is ignored.
2. All four headers are present and well formed.
3. The server name is configured. For an unknown name, the website still computes the
   signature with a dummy key, so the timing does not tell names apart.
4. The timestamp is within 300 seconds of the website's clock.
5. The signature matches, compared in constant time.
6. On `POST`, `Content-Length` is present and at most 1,024.

Failures of checks 2–5 are all answered `401` with the body `{"error":"unauthorized"}`
(`application/json`). A failure of check 6 is answered `413`.

The length is checked after the signature, so only a correctly signed request can ever get a
`413`, and no answer tells a known name from an unknown one.

After reading a body, the website checks its SHA-256 against `X-LL-Content-SHA256`, and
answers `400` if they differ. The server name is never echoed in an answer.

**Test vectors**, all with key `test-key-0123456789abcdef0123456789ab` and server
`server-1`:

| # | Method | Path | Timestamp | Content hash | Signature |
|---|--------|------|-----------|--------------|-----------|
| V1 | `GET` | `/api/gameserver/player?arma_id=6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10` | `1796774400` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | `04a5e784828be05e0f38bbd6af748f08a3dbeb71d6566f75a049fe63263838d9` |
| V2 | `POST` | `/api/gameserver/report` | `1796774430` | `ed5a6cd237f0e3edd3f2c8fbf96204ad56d3b20ec70002bb841305d8f7c1a31b` | `cf5f31997829968da9ea291c8bab54e81675977bf3e303f7bda9f567e8c13045` |
| V3 | `GET` | `/api/gameserver/player` | `1796774460` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | `bc4194a75f4aba6855afc897975d03c788e5e4823c3926b8748721c039f7c4e6` |

The V2 body is these 151 bytes:

```text
{"version":"v1.2.3","fromMemory":2,"unavailable":1,"localRefused":0,"failures":{"connect":0,"timeout":1,"status":0,"invalid":0,"refused":0,"capped":0}}
```

## Player check: `GET /api/gameserver/player?arma_id={identity}`

The identity matches `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`. The
program sends it in lower case, without percent-encoding, and with no other parameter.

| Answer | Meaning to the program |
|--------|------------------------|
| `200` with a valid player answer (below) for the same identity, letter case ignored | the website's verdict: passed to the game server unchanged and remembered |
| `404` with `application/json` body `{"error":"not_found"}` | not registered: passed to the game server, and the player is forgotten |
| `401` with `application/json` body `{"error":"unauthorized"}` | the website refused this server's signature or time: treated as unreachable |
| anything else, including another 401, 403 or 404, any 3xx, 429 or 5xx, an invalid 200, a timeout or a connection failure | unreachable |

**A valid player answer** is a JSON object with at least these fields; others are
ignored:

| Field | Type |
|-------|------|
| `callsign` | string |
| `arma_id` | string, equal to the requested identity ignoring letter case |
| `unit` | `null`, or an object with string `name` and string `tag` |
| `active_bans` | array of objects with string `type`, string `reason`, and `expires_at` as a string or `null` (the program keeps it as written and never interprets it) |
| `badges` | array of strings |

## Reachability check: `GET /api/gameserver/player`

The program sends this signed request, with no query, while it answers from memory.

- `400` with body `{"error":"arma_id_required"}` means the website is reachable and
  accepts the signature.
- Anything else means it is still unreachable.

## Units list and season standings

`GET /api/gameserver/units` and `GET /api/gameserver/season` take no query. A `200` with a
JSON body is passed to the game server unchanged, and never remembered. Anything else is
unreachable.

## Report: `POST /api/gameserver/report`

Sent every 30 seconds for each game server. The body is `application/json` of at most
1,024 bytes, with exactly these fields:

| Field | Type | Meaning, counted since the last accepted report |
|-------|------|------------------------------------------------|
| `version` | string `v<n>.<n>.<n>` | the program's version |
| `fromMemory` | integer ≥ 0 | player checks answered from memory |
| `unavailable` | integer ≥ 0 | checks answered 503 (unknown player, or the units or season list) |
| `localRefused` | integer ≥ 0 | requests from the game side refused for a wrong local secret |
| `failures` | object | website failures, each an integer ≥ 0: `connect`, `timeout`, `status`, `invalid`, `refused`, `capped` |

**Failure kinds:**
- `connect`: name resolution, connection or TLS failure.
- `timeout`: no complete answer before the deadline, or a live answer that took longer than
  a quarter of the deadline. The slow answer is still used for its check, but switches the
  server to answering remembered players from memory.
- `status`: an answer that is not one of the website's own (see the player check).
- `invalid`: a 200 that is not a valid answer.
- `refused`: the website's own 401.
- `capped`: a check answered locally because this server's limit on website requests was
  reached.

| Answer | Meaning |
|--------|---------|
| `204` | accepted; the counts start again from zero |
| `400` | the body is not exactly the schema above |
| `401` | authentication failed |
| `409` | the timestamp is not later than this server's last accepted report |
| `413` | `Content-Length` is missing or over 1,024 |
| `429` | a report from this server was accepted less than 10 seconds ago |

A report that is not accepted is not sent again; its counts are added to the next one. A
`204` lost on the way counts as not accepted, so the website may count those events twice.
This is accepted: the counts only feed alerts.

What the website does with reports (when it alerts, and whom) is up to the website. The
program never contacts anything but the website.
