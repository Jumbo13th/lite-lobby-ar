# Contract: configuration

## The program: `ll-verify`

One JSON file per host, passed as `-config <path>`. It holds the keys, so the program
refuses to start when anyone but its owner can read it (mode 600). Unknown fields,
content after the object, and any violated rule below are refused at start, with a message
naming the field.

```json
{
  "Website": "https://example.org",
  "StateDir": "/var/lib/ll-verify",
  "Servers": [
    {
      "Name": "server-1",
      "Port": 18101,
      "LocalSecret": "<64 hex characters>",
      "Key": "<at least 32 characters>",
      "DeadlineSeconds": 2
    }
  ]
}
```

| Field | Rule |
|-------|------|
| `Website` | `https://` with a host name; no user information, query or fragment. A trailing `/` is removed. Paths are appended to it. |
| `StateDir` | an existing folder the program can write. The memory file lives there. |
| `Servers` | 1 to 16 entries, one per game server on the host. |
| `Servers[].Name` | 1 to 64 characters of `a-z`, `0-9`, `-`, unique. A neutral label, matching the name the website knows the server by. |
| `Servers[].Port` | 1024 to 65535, unique. The program listens on `127.0.0.1:<Port>` for this server. |
| `Servers[].LocalSecret` | 32 to 128 hexadecimal characters, unique. The game server sends it as its `Secret`. Hexadecimal, because the game escapes only some characters in a query. |
| `Servers[].Key` | at least 32 characters, unique, never equal to any `LocalSecret`. The website holds the same key for this name. |
| `Servers[].DeadlineSeconds` | 1 to 10, default 2. How long a check waits for the website before it is answered from memory. |
| `PlayerEndpoint` | optional, default `api/gameserver/player` |
| `UnitsEndpoint` | optional, default `api/gameserver/units` |
| `SeasonEndpoint` | optional, default `api/gameserver/season` |
| `ReportEndpoint` | optional, default `api/gameserver/report` |

The four endpoints are the paths the game server requests on the program, which are also
the paths the program requests on the website. They must match the game server's own
`PlayerEndpoint`, `UnitsEndpoint` and `SeasonEndpoint`.

Each endpoint is one or more segments of `A-Z`, `a-z`, `0-9`, `.`, `_`, `~` and `-`, joined
by single `/`: no leading or trailing `/`, no empty, `.` or `..` segment, no query. The four
must all differ.

## Listening

**Under systemd socket activation** (`LISTEN_PID` and `LISTEN_FDS` set for this process),
the program uses the inherited sockets. It matches each to a server by its local port.

**Otherwise** it binds `127.0.0.1:<Port>` itself.

**Either way**, it refuses to start if:
- a socket is bound to any address other than `127.0.0.1`;
- a configured port has no socket;
- an inherited socket matches no configured port.

## The memory file: `<StateDir>/memory.json`

The program writes this file itself, mode 600, at most once every 10 s, by writing a
temporary file and renaming it. At start, a file that does not parse is renamed to
`memory.json.damaged-<UTC timestamp>`, and the program starts with empty memory.

`<StateDir>/counts.json` holds the report counts that were not yet accepted when the program
last stopped. It is mode 600, read and removed at start, and ignored if it does not parse.

## The game server: `$profile:LL_PlayerVerification.json`

Only these values change when a game server uses the program:

| Key | Value |
|-----|-------|
| `ApiUrl` | `http://127.0.0.1:<Port>` of its server entry |
| `Secret` | the `LocalSecret` of its server entry |
| `TimeoutSeconds` | `30` |

Everything else stays as it is.

The game reads this file when its game mode initialises, so a change takes effect at the
next restart. Going back means restoring the previous file and restarting. That works for
as long as the website still accepts the previous secret.
