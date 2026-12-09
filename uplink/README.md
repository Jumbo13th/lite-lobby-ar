# ll-uplink

A server owner whose website implements the `ll-upload/1` protocol runs this program after
turning on replay recording: it sends each finished game's recording, identity file and
statistics from the game server's profile to that website.

## Build

```sh
cd uplink
CGO_ENABLED=0 go build -trimpath -o ll-uplink ./cmd/ll-uplink
```

Or take `ll-uplink-linux-amd64` and `ll-uplink-linux-amd64.sha256` from a release:

```sh
sha256sum -c ll-uplink-linux-amd64.sha256
install -m 755 ll-uplink-linux-amd64 /usr/local/bin/ll-uplink
```

## Configure

One JSON file per game server, readable by its owner only (`chmod 600`); the service refuses
to start otherwise. The fields and their rules are in
[the configuration contract](../specs/005-replay-recording/contracts/config-files.md#host-service-the-ll-uplink-configuration-file).
The website provides the server identity and the secret.

## Run

Run one instance per game server, as the user that owns that server's profile folder, since
it deletes confirmed files there. A template unit serves any number of game servers:

```ini
# /etc/systemd/system/ll-uplink@.service
[Unit]
Description=ll-uplink for %i
Wants=network-online.target
After=network-online.target

[Service]
User=gameserver
ExecStart=/usr/local/bin/ll-uplink -config /etc/ll-uplink/%i.json
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

```sh
systemctl enable --now ll-uplink@server-1
```

The service logs to standard output, opens no listening socket and connects only to the
configured website. Every 15 seconds it checks the profile; a game is sent once it is over,
that is after its server starts another game, or after it stays stopped longer than
`StoppedWaitMinutes`.

## Metrics

With `MetricsFile` set, every check rewrites that file in the Prometheus text format, for
example in the node exporter's text-file folder. Every series carries
`server="<ServerId>"`.

| Metric | Meaning |
|--------|---------|
| `ll_uplink_last_success_timestamp_seconds` | when the website last accepted a file or a game |
| `ll_uplink_pending_files` | files of finished games the website does not hold yet |
| `ll_uplink_pending_bytes` | their uncompressed size |
| `ll_uplink_failures_total{kind}` | failed attempts since start: `auth` (check the host clock and the secret), `invalid`, `rate_limited`, `transient`, `local` (a file it cannot read or a state it cannot save) |
| `ll_uplink_confirmed_games_total` | games the website confirmed since start |

## Retention

`RetentionDays`, counted from the website's latest confirmation of a game, the service
deletes that game's segment files, identity file and statistics files from the profile, and
nothing else. It never deletes a file the website has not confirmed, and keeps all of a
game's files while any of them waits to be sent.

## ll-verify

A server owner whose game servers use the player-verification integration runs this program
on each game host, once the website supports the `ll-verify/1` protocol and holds a key for
each game server. The game servers then send their player checks, units list and season
standings to `ll-verify` on `127.0.0.1` instead of to the website. The program forwards each
request signed with that server's key, so the website secret no longer travels in addresses.
When the website cannot be reached in time, it answers players it verified before from what
it remembers, and still checks the others with the website, answering 503 only when that
check fails too.

The protocol and its test vectors are in
[the verification protocol](../specs/008-verification-proxy/contracts/verification-protocol.md).

### Build

```sh
cd uplink
CGO_ENABLED=0 go build -trimpath -o ll-verify ./cmd/ll-verify
install -m 755 ll-verify /usr/local/bin/ll-verify
```

Or take `ll-verify-linux-amd64` and `ll-verify-linux-amd64.sha256` from a release:

```sh
sha256sum -c ll-verify-linux-amd64.sha256
install -m 755 ll-verify-linux-amd64 /usr/local/bin/ll-verify
```

### Configure

One JSON file per host serves every game server on it. It holds the keys, so the program
refuses to start unless only its owner can read it. The fields and their rules are in
[the configuration contract](../specs/008-verification-proxy/contracts/config-file.md).

```json
{
  "Website": "https://example.org",
  "StateDir": "/var/lib/ll-verify",
  "Servers": [
    {
      "Name": "server-1",
      "Port": 18101,
      "LocalSecret": "<64 hexadecimal characters>",
      "Key": "<the key the website holds for server-1>"
    },
    {
      "Name": "server-2",
      "Port": 18102,
      "LocalSecret": "<64 hexadecimal characters>",
      "Key": "<the key the website holds for server-2>"
    }
  ]
}
```

`Name` is the label the website knows the server by. Each local secret is new, made for
example with `openssl rand -hex 32`; it never leaves the host.

The program runs as its own account and keeps its memory of verified players in
`StateDir`:

```sh
useradd --system --no-create-home --shell /usr/sbin/nologin ll-verify
install -d -m 700 -o ll-verify -g ll-verify /etc/ll-verify /var/lib/ll-verify
install -m 600 -o ll-verify -g ll-verify config.json /etc/ll-verify/config.json
```

### Run

A socket unit holds the listening ports, one `ListenStream` per game server, so checks that
arrive while the program restarts wait and are answered by the new process. The service unit
keeps the program within fixed limits on processor share, memory, tasks and open files, at
the lowest scheduling priority, with a read-only view of the system except its state folder.

```ini
# /etc/systemd/system/ll-verify.socket
[Unit]
Description=ll-verify ports

[Socket]
ListenStream=127.0.0.1:18101
ListenStream=127.0.0.1:18102
Accept=no
ReceiveBuffer=16K
SendBuffer=64K

[Install]
WantedBy=sockets.target
```

```ini
# /etc/systemd/system/ll-verify.service
[Unit]
Description=ll-verify
Requires=ll-verify.socket
Wants=network-online.target
After=ll-verify.socket network-online.target
StartLimitIntervalSec=0

[Service]
User=ll-verify
Group=ll-verify
ExecStart=/usr/local/bin/ll-verify -config /etc/ll-verify/config.json
Restart=always
RestartSec=1

NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/var/lib/ll-verify
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
CapabilityBoundingSet=
SystemCallFilter=@system-service
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

CPUQuota=25%
CPUWeight=10
Nice=19
IOSchedulingClass=idle
MemoryMax=128M
MemorySwapMax=0
TasksMax=64
LimitNOFILE=1024
OOMScoreAdjust=500
LogRateLimitIntervalSec=30s
LogRateLimitBurst=100

[Install]
WantedBy=multi-user.target
```

```sh
systemctl daemon-reload
systemctl enable --now ll-verify.socket ll-verify.service
```

The service starts at boot rather than on the first check, because it reports to the website
every 30 seconds for each game server, and the website notices when reports stop.
`StartLimitIntervalSec=0` keeps systemd restarting it however often it stops; with the default
start limit, a few quick restarts would make systemd give up and close the ports.

It listens only on `127.0.0.1`, refuses to start if any of its sockets is bound elsewhere, and
connects only to `Website`. Each port takes at most 32 open connections, and a request's
headers must arrive within 2 seconds and fit in 4 KiB; the Go server reads 4 KiB more before
it refuses, so about 8 KiB in effect. It logs to standard output a line at start, a line
whenever a game server switches between the website's answers and its memory, and once a
minute for each game server the counts of what happened, when anything did.

### Pair the game server with it

Save each game server's `$profile:LL_PlayerVerification.json`, then change three values in
it and restart the game server:

| Key | Value |
|-----|-------|
| `ApiUrl` | `http://127.0.0.1:<Port>` of its entry |
| `Secret` | the `LocalSecret` of its entry |
| `TimeoutSeconds` | `30` |

The game server's `PlayerEndpoint`, `UnitsEndpoint` and `SeasonEndpoint` must match the
program's, which default to the same paths.

The game server sends its checks one at a time and counts its timeout from when a check is
queued, not from when it is sent, so every second one check waits is a second off every check
behind it. The program waits for the website at most the entry's `DeadlineSeconds` (2 by
default). Once the website fails, or takes longer than a quarter of that to answer, the
program answers the players it remembers at once and asks the website only about the others,
until the website answers quickly again. That keeps the queue short, so `TimeoutSeconds` 30
leaves a burst of joins, or `/verify on` with a full server, room to clear.

### Go back

Restore the saved `LL_PlayerVerification.json` and restart the game server. This works for as
long as the website still accepts the previous secret.
