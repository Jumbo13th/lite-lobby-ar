# Quickstart: validating the verification proxy

## 1. Automated tests (every change, in CI)

```sh
cd uplink
gofmt -l . && go vet ./... && go test ./...
```

**`internal/verify` covers:**
- the contract's test vectors;
- every row of the local request handling in [data-model.md](data-model.md);
- mode transitions and the background check;
- deadline answers from memory;
- the stalled-connection case;
- caps;
- the memory file (atomic writes, batching, a damaged file, purge);
- the clock offset;
- reports (counts roll over when not accepted).

**`cmd/ll-verify` covers:** configuration refusals, and listening only on `127.0.0.1`,
including inherited sockets bound elsewhere.

## 2. Demo world on a dedicated test server

**Prerequisites:**
- A Linux test host running the demo world (`Missions/LobbyDemo.conf`) on a dedicated
  server with the player-verification integration enabled.
- One test account.
- `ll-verify` from a release, and `ll-verify-testsite`, which releases do not carry. Build
  both in `uplink/` with
  `mkdir -p bin && CGO_ENABLED=0 GOOS=linux go build -trimpath -o bin/ ./cmd/ll-verify ./cmd/ll-verify-testsite`.

**Setup:**
1. Start the test website with the test account registered. It serves the contract on
   `https://127.0.0.1:8443`, creates `/tmp/ts` if needed and keeps its certificate there
   across restarts, so a running `ll-verify` keeps trusting it:
   `ll-verify-testsite -listen 127.0.0.1:8443 -dir /tmp/ts -key server-1=<key> -player <identity>=<callsign>:<TAG>`
2. Write the program's configuration per [contracts/config-file.md](contracts/config-file.md)
   (`Website` `https://127.0.0.1:8443`, one server `server-1`, port `18101`), and start it
   with `SSL_CERT_FILE=/tmp/ts/testsite.crt`.
3. Point the game server at it: `ApiUrl http://127.0.0.1:18101`, `Secret` = the local
   secret, `TimeoutSeconds 30`. Restart the game server.

**Scenarios** (restart `ll-verify-testsite` between them, with the switches from step 1 plus
the scenario's own):

| Scenario | Switch | Expected | Proves |
|----------|--------|----------|--------|
| Normal join | none | renamed `[TAG]callsign`; the test website logs a signed request with no secret in its address | US3, SC-004 |
| Banned | `-ban <identity>=<reason>` | kicked with the ban reason, though remembered unbanned | US2.1, SC-002 |
| Not registered | `-unknown <identity>` | kicked as not registered; the program forgets the identity | US2.2 |
| Website down | stop the test website | the verified account joins and is renamed within 5 s; a never-seen account is kicked, and the server log shows HTTP 503 | US1.1–1.2, SC-001 |
| Website slow | `-delay 25s` | the verified account joins from memory; repeated joins do not wait 2 s each | US1.3–1.4, SC-003 |
| Website slow but answering | `-delay 1s` | the first check passes live after 1 s; the next checks of remembered accounts are answered at once from memory; a never-seen account is still checked live | FR-016 |
| Key refused | wrong key on the test website | answers from memory; the reports show `refused` | FR-013 |
| Restarts | `systemctl restart ll-verify` ×10 while reconnecting | no refusal | SC-007 |
| `/verify on` | in admin chat, with the website up | every connected player is re-checked with no refusal | SC-009 |
| Rollback | restore the saved game-server file, restart | verification goes straight to the website | SC-010 |

**Host footprint (test host only):**
- **SC-005:** `ss -ltnp` and `nft list ruleset` before and after installation differ only by
  `127.0.0.1` sockets.
- **SC-006:** during a game, run `go run ./internal/verify/verifytest/load -rate 1000
  -duration 60s` twice, with and without the right secret.
  - The game server's frame rate stays within 5% of its baseline.
  - `systemctl status ll-verify` stays inside the unit's limits.
  - The test website sees no more than 50 checks per second.
- **SC-008:** after 24 hours, `journalctl -u ll-verify`, the test website's report log and
  `memory.json` contain no secret, no key, no address and no error text.
