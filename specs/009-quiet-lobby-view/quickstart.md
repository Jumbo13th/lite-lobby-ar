# Quickstart: Validating the Quiet Lobby View

Every step runs twice: once with the current build (baseline), once with the change.

## Prerequisites

- A dedicated server and a client on the same machine or LAN, both with the addon built
  from this branch (and, for the baseline, from `main`).
- Scenario `Missions/LobbyDemo.conf` (`worlds/Arland/LobbyDemo.ent`).
- A way to read the server's send rate to one client:
  - Windows: Resource Monitor, Network tab, the server process, "Send (B/sec)";
  - Linux host: the network interface transmit rate over 90 s, with no other game server
    running on the host.
- For the magnitude check: a test server running a mission whose lobby measured at least
  1 Mbit/s per player in production.

## 1. One client, lobby traffic (SC-001, User Story 1)

1. Start the dedicated server on the demo scenario; connect one client.
2. In the client's `console.log`, note every `[LL_Lobby] Lobby camera placed at` line.
3. Stay in slot selection without taking a slot for 90 s; read the average send rate.
4. Take a slot; when the admin moves the mission to briefing, stay 90 s; read the
   average send rate.

Expected with the change:

- One placement line per lobby entry, with x and z about 2,000 m below the world's
  minimum (negative on terrains that start at 0); no later camera move.
- At most 0.2 Mbit/s in both stages.
- Baseline for comparison: noticeably higher than that if the demo world reproduces a
  heavy lobby (research R5).

Repeat steps 1 to 4 on the test server's formerly heavy mission: the baseline should be
1 Mbit/s or more, the result at most 0.2 Mbit/s.

## 2. Lobby behaviour (SC-004, User Story 2)

Demo world, dedicated server, two or three clients, one of them an admin:

1. The admin closes the lobby with the lobby key and presses, in turn, the lobby key,
   chat, voice push-to-talk, the Game Master key and Escape: each works.
2. Listen with the lobby closed: no underwater sound.
3. The admin opens the Game Master editor in slot selection, then closes it: the view
   returns to the lobby view, and the client log shows no new placement elsewhere.
4. Two clients in the same voice room hear each other; a client in another room hears
   neither. Repeat in briefing.
5. Start GAME: the lobby view is removed, slotted players are in their bodies, an
   unslotted player is in spectator.
6. Restart the mission back to slot selection: a new placement line, at the same
   position as before.

## 3. Production (SC-002, SC-003, User Story 3)

On the first game nights with 100 or more players on missions that had heavy lobbies:

1. Server output per waiting player over the last 90 s before GAME: the interface
   transmit rate divided by the player count. Expected at most 0.2 Mbit/s.
2. Stalled-stream kicks within two minutes of GAME, from the server console:

   ```text
   grep -a "State changed to: GAME" console.log
   grep -a "Reliable channel's order sequence appears to be stalled" console.log
   ```

   Count the second kind within 120 s of the first. Expected: fewer than 5 % of the
   players present at GAME.
