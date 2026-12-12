# Feature Specification: Quiet Lobby View

**Feature Branch**: `009-quiet-lobby-view`

**Created**: 2026-12-12

**Status**: Draft

**Input**: User description: "Before GAME, a player who has no body must not pull mission content from the server. The lobby camera must stand where no replicated mission content is within reach, on every terrain and for every mission, and must no longer move onto a slot body. Everything the camera is for keeps working."

## Current State

Nobody has a body before GAME, so the engine has no camera for the player. Lite Lobby
creates a local camera on each client for slot selection and briefing. It gives the
view and the audio listener a place (without it, some terrains put the listener under
the sea, with underwater sound), and it keeps a small set of keys alive while no menu
is open: the lobby key, chat, voice, the Game Master key and Escape. It is deleted when
GAME starts.

The camera is first placed 300 m above the middle of the world. Over the next ten
seconds it retries five times to move to 30 m above and 40 m behind the first slot body
the client knows, and once it finds one it stays there. The move onto a slot body exists
only to keep the camera over dry land, because the middle of a world is often open sea;
what the view shows was never a goal. Only the first position is written to the log.

The server sends each player the part of the world near what that player observes, and
the official scripts count cameras among those observers ("cameras, connected players,
the Game Master free camera"). A player without a body is therefore sent everything
within reach of their lobby camera, and every player's lobby camera stands at the same
spot. The reach is over a kilometre. A vehicle with a configuration fault, which
disconnected every client that received it, stood 1,085 m from the camera's first
position: every client that entered the lobby was disconnected 12 seconds after its
camera was placed.

Measured on a production server on game version 1.9:

- On missions with units near the middle of the map, the server sends 1.0 to 2.9 Mbit/s
  to every player for the whole lobby. On the others it sends 0.09 to 0.17 Mbit/s. With
  127 players that is up to about 370 Mbit/s for players who have no body and see a
  menu.
- Every GAME start after such a heavy lobby, 17 of 17, ended in a mass kick for a
  stalled reliable stream about 30 to 80 seconds after GAME, losing 20 to 73 % of the
  players. Every start after a quiet lobby, 11 of 11 and up to 128 players, had none.
- The same heavy lobbies did not cause kicks on game version 1.8, so the engine has
  become less tolerant. The lobby view is the part Lite Lobby controls.

The likely mechanism: at GAME every fresh body created, and every pre-placed body
removed, near that one spot goes to every player in the same second, on top of each
player's own surroundings.

Players do not see the camera's view: the slot selection screen has an opaque
background and the briefing is a full-screen map. An admin who closes the lobby with
the lobby key sees it. Menu voice does not depend on where the camera stands: rooms are
decided by where the voice devices stand, about ten kilometres from the camera today.
The spectator camera and the Game Master camera are separate cameras and are not part
of this feature.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A waiting player is sent nothing from the mission (Priority: P1)

A player in slot selection or briefing receives only what the lobby itself needs (slot
list, names, voice, markers), whatever the mission places near the middle of the map or
near any slot.

**Why this priority**: it removes the condition that every GAME-start mass kick had in
common, and it cuts the largest part of the server's lobby traffic.

**Independent Test**: on a dedicated server with one client, on a mission whose lobby
sent that client more than 1 Mbit/s before the change, measure what the server sends to
the client over 90 seconds of slot selection and of briefing, before and after the
change.

**Acceptance Scenarios**:

1. **Given** a mission with units and vehicles near the middle of the map, **When** a
   player waits in slot selection, **Then** none of those units or vehicles are created
   on that player's machine.
2. **Given** the same mission, **When** the player has taken a slot and waits on the
   briefing, **Then** still nothing from the mission is created on their machine.
3. **Given** a terrain smaller than the reach (about four kilometres across), **When** a
   player waits in the lobby, **Then** nothing from the mission is sent to them either.
4. **Given** a player in the lobby, **When** ten minutes pass, **Then** the lobby view
   has not moved from where it was first placed.

---

### User Story 2 - Everything else in the lobby works as before (Priority: P1)

The change is invisible to players: the keys, voice, the Game Master editor and the
start of the game behave exactly as they do now.

**Why this priority**: the camera exists for these jobs; losing one of them turns a
network fix into a lobby regression.

**Independent Test**: in the demo world on a dedicated server with two clients, run the
lobby checks below before and after the change and compare.

**Acceptance Scenarios**:

1. **Given** an admin has closed the lobby with the lobby key, **When** they press the
   lobby key, chat, voice push-to-talk, the Game Master key or Escape, **Then** each
   works as it does today.
2. **Given** a player waits in the lobby on a terrain whose middle or edge is sea,
   **When** they listen, **Then** they hear no underwater sound.
3. **Given** an admin opens the Game Master editor in the lobby, **When** they close it,
   **Then** the view returns to the lobby view.
4. **Given** two players in the same voice room and a third in another, **When** they
   talk in slot selection and in briefing, **Then** the first two hear each other and
   the third hears neither.
5. **Given** players wait on the briefing, **When** GAME starts, **Then** the lobby view
   is removed and each player's view passes to their body, or to spectator, as today.

---

### User Story 3 - The game starts without a mass kick (Priority: P2)

On a full server, a mission that used to have a heavy lobby starts GAME without losing
players to stalled-stream kicks.

**Why this priority**: it is the reason for the feature, but it can only be confirmed
with a full server of real players; Story 1 is its testable precondition.

**Independent Test**: the first game nights after release, on missions whose lobbies
were heavy before; count stalled-stream kicks within two minutes of GAME from the
server log.

**Acceptance Scenarios**:

1. **Given** 100 or more players and a mission whose lobby was heavy before, **When**
   GAME starts, **Then** fewer than 5 % of the players are kicked for a stalled stream
   within two minutes.

---

### Edge Cases

- A terrain smaller than the reach: no point on the terrain is out of reach of every
  unit, so the place cannot be chosen by distance from units alone.
- Mission content at the edge or in a corner of the terrain.
- A terrain whose middle, edges or corners are open sea.
- A player who joins while the briefing is already running gets the lobby view at the
  same quiet place.
- A mission restart returns everyone to slot selection; the view is placed again at the
  quiet place.
- An admin with Game Master rights flies the editor camera over the map in the lobby:
  that camera is sent what it looks at, as today. Only admins do this.
- An admin who previews the lobby screens during GAME keeps their view on their own
  character, as today.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: During slot selection and briefing, the lobby view of a player without a
  body MUST stand where no mission content the server sends to players is within reach,
  on every terrain and for every mission, including terrains smaller than that reach.
- **FR-002**: The lobby view MUST NOT move toward slot bodies, vehicles or any other
  mission content at any time before GAME.
- **FR-003**: Choosing the place MUST NOT need any setting from the mission maker or
  the server owner.
- **FR-004**: The lobby view MUST NOT be under water, and the player MUST NOT hear
  underwater sound in the lobby.
- **FR-005**: With no menu open in the lobby, the lobby key, chat, voice push-to-talk,
  the Game Master key and Escape MUST keep working.
- **FR-006**: When the Game Master editor closes during the lobby, the view MUST return
  to the lobby view at the same place.
- **FR-007**: At GAME the lobby view MUST be removed, and the player's view MUST pass to
  their body or to spectator, as today.
- **FR-008**: Menu voice MUST keep working in slot selection and briefing: players in
  the same room hear each other, players in different rooms do not.
- **FR-009**: The change MUST add nothing to the network: no new replicated value, no
  new message, no new setting.
- **FR-010**: Each time the lobby view is placed, the client log MUST state its final
  position, so a client log shows where a waiting player stood.
- **FR-011**: What the lobby view shows carries no requirement beyond FR-004. An admin
  who closes the lobby sees whatever lies at the quiet place.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a dedicated server with one client, on a mission whose lobby sent that
  client at least 1 Mbit/s before the change, the server sends the waiting client at
  most 0.2 Mbit/s on average over 90 seconds, in slot selection and in briefing.
- **SC-002**: On a production server with 100 or more players, the server's average
  output per waiting player over the last 90 seconds of the lobby is at most
  0.2 Mbit/s on missions that measured 1.0 to 2.9 Mbit/s before.
- **SC-003**: Across the first three GAME starts with 100 or more players on missions
  whose lobbies were heavy before, fewer than 5 % of the players are kicked for a
  stalled stream within two minutes of GAME (before: 20 to 73 %).
- **SC-004**: Every lobby check in User Story 2 gives the same result before and after
  the change in the demo world on a dedicated server.

## Assumptions

- What the server sends a player without a body follows that player's camera. This
  rests on the official scripts, which count cameras among the observers, on the
  quiet-versus-heavy lobby measurements, and on the faulty-vehicle timing. SC-001 is the
  direct proof and is measured before the first game night.
- The reach is at least 1.1 km; its exact value is not known. The plan finds out what
  it is and where a camera can stand out of it on any terrain.
- If GAME starts still lose players after quiet lobbies, the next step is to change how
  bodies are handed over at GAME start, in its own specification.
- The demo world reproduces a heavy lobby, or the plan names what to place there so
  that it does.
- Out of scope: how bodies are handed over at GAME start, server launch parameters, the
  view during debriefing, the spectator and Game Master cameras, and the repeating task
  that keeps pre-placed bodies' AI switched off.
