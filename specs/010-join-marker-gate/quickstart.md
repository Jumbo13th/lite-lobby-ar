# Quickstart: Validating Side Markers and Lines on Join

## Prerequisites

- A dedicated server and three clients (A, B, C; A is an admin), with the addon built from
  this branch.
- Scenario `Missions/LobbyDemo.conf` (`worlds/Arland/LobbyDemo.ent`): US and USSR slots.

## Setup

1. Start the server on the demo scenario. A takes a US slot, B a USSR slot.
2. Advance to briefing. A places three markers with different text; B places three.
   Note each side's markers and their ages (hold the marker info key).
3. A and B each draw two map lines (hold **Ctrl**, click, **Enter**).

## 1. Reconnect with a slot (SC-001, User Story 1)

1. B disconnects and reconnects. Watch the briefing map from the moment it appears.
   Expected: none of A's markers at any moment; B's three markers within 5 s of the end
   of loading, with their text, colour and ages; B's two lines and none of A's (SC-006).
2. Repeat twice more (3 briefing reconnects in total).
3. Advance to GAME. B disconnects, reconnects and opens the map as soon as they control
   their character. Expected: the same. Repeat once (2 game reconnects).

## 2. No slot (SC-002, User Story 2)

1. In briefing, C joins and takes no slot. Expected: the briefing map shows none of the
   six markers, for 5 minutes.
2. C takes a US slot. Expected: A's three markers within 5 s, none of B's.
3. C leaves the slot: A's lines disappear from C's map. C reconnects. Expected: no side
   markers and no lines.
4. In GAME, C joins without a slot and goes to spectator. Expected: the spectator map
   shows no side markers.

## 3. Everyday markers unchanged (SC-004, User Story 3)

1. A places, edits and deletes a marker: US players see each change, USSR players do not.
2. A switches from the US slot to a USSR slot. Expected: all USSR markers, no US markers
   (close and reopen the map if it was open during the switch).
3. Ages shown after reconnects match the ages before them.
4. A switches sides four times in a row as fast as the lobby allows (US, USSR, US, USSR),
   then closes and reopens the briefing map. Expected: all USSR markers and lines, no US
   markers or lines (SC-005).
5. In GAME, A (admin) opens the Game Master editor and places a USSR character for C,
   who holds a US slot. Expected: C sees all USSR markers and lines and no US markers or
   lines (User Story 4, scenario 3).

## 4. Session resume (User Story 1, scenario 3; User Story 4, scenario 2)

Only on a mission with **Session Saves** on: with markers and lines of both sides placed,
stop the server, restart it with `-loadSessionSave`, and reconnect B. Expected: B sees
the USSR restored markers and lines and no US markers or lines.

## 5. Listen host

In Workbench play mode (a listen host), take a slot and draw a line, leave the slot and
take it again. Expected: the line is back (FR-007).

## 6. Markers with no faction (SC-003)

The demo world cannot create them (research R7). On a mission that has them, every
client sees them, with or without a slot. Otherwise confirm in the diff that the filter
removes only markers whose faction flags are not 0.
