# Feature Specification: Side Markers on Join

**Feature Branch**: `010-join-marker-gate`

**Created**: 2026-12-12

**Status**: Draft, revised 2026-12-12 after review (see the end of Current State)

**Input**: User description: "A player who joins or reconnects must never receive or see another side's player-placed map markers. Reported: a reconnecting player sees enemy markers for a few seconds, then they disappear. Fix it on the server: what a joining player receives carries only markers that belong to no side; a player's own side's markers arrive when their slot is assigned; a player with no slot sees no side's markers."

## Current State

Players place markers on the map during briefing and the game. Each marker belongs to the
side of the player who placed it. Markers placed by the server with no side belong to
everyone.

Since August, a newly placed marker is sent only to the players of its side, and a
player who has no slot receives none. When a player takes a slot, the server sends them
every marker their side already has, because the game itself deletes a side's markers
from a player who leaves that side and never sends them again.

What a player receives at the moment they join is not covered. The game sends every
joining player one copy of all markers that exist at that moment, of every side, and the
player's machine keeps all of them without looking at sides. The game deletes other
sides' markers only when the player's own side changes. So:

- A player who reconnects starts with no side. They hold both sides' markers until the
  server gives their slot back, about half a second after they connect, and that side
  reaches their machine. Then the enemy markers are deleted. This is the reported
  "enemy markers for a few seconds".
- A player who joins without a slot (during briefing, or during the game, when they go
  to spectator) never has a side, so nothing ever deletes the enemy markers. They see
  both sides' plans on the briefing map or the spectator map for as long as they stay
  without a slot. A player can leave their slot, reconnect and read the enemy plan.
- The deletion removes markers from the player's lists but leaves their icons on a map
  that is already open, frozen in place, until that map closes.

Other kinds of map content were checked and are not affected for a player with no
side: squad leader markers hide themselves, and squad start markers, trackers,
mission-maker markers and map lines are either hidden or never sent.

Decided by the operator on 2026-12-12: the fix is on the server, so another side's
markers never reach a player's machine at all; a player with no slot sees no side's
markers, which is what the August change intended.

A review of the first version found that, once the join copy no longer carries side
markers, the send at slot assignment must be reliable on its own, and it is not:

- A slot is not the only way to get a side. A Game Master who places a character for a
  player gives that player the character's side, and the game's save system restores a
  player's side on a session resume. Neither sends any markers.
- On a session resume the slot, and with it the send, comes while the player's game is
  still connecting. Something sent to a player before their game has loaded can be lost,
  and nothing sends it again.
- On a side switch the new side's markers can reach the player before their game knows
  the new side; the game then discards them as another side's markers, and the player is
  left without their side's markers. This was possible before this feature.

Revised by the operator on 2026-12-12: the player's game asks for its side's markers
once it has loaded and every time its side changes, and the server answers with the
side it holds for that player.

Map lines have the first two gaps as well. They are sent only when the lobby sets a
player's side, so a side given by a Game Master or restored by the save system brings no
lines, and a player moved by a Game Master keeps the old side's lines. On a session
resume the lines go out while the player's game is still connecting. Added by the
operator on 2026-12-12: map lines are delivered the same way as markers.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - A reconnecting player never sees the enemy's markers (Priority: P1)

A player who drops and reconnects, in briefing or during the game, gets their slot back
and sees exactly their own side's markers, with no moment in which another side's
markers show.

**Why this priority**: it is the reported bug, and it happens every game night, since
players reconnect constantly.

**Independent Test**: in the demo world on a dedicated server, two players on different
sides each place markers; one disconnects and reconnects with the briefing map open the
whole time, and again during the game with the map opened as soon as possible.

**Acceptance Scenarios**:

1. **Given** both sides have placed markers in briefing, **When** a player of side A
   reconnects and the briefing map opens, **Then** no marker of side B is shown at any
   moment, and every marker of side A is shown once the slot is back.
2. **Given** the game is running and both sides have markers, **When** a player of
   side A reconnects and opens the map right after loading, **Then** no marker of side B
   is shown, and every marker of side A is shown with its text, colour, icon, author and
   age as before the disconnect.
3. **Given** a session was resumed after a server restart with markers of both sides
   restored, **When** a player claims their reserved slot, **Then** they see their own
   side's restored markers and none of the other side's.

---

### User Story 2 - A player without a slot sees no side's markers (Priority: P1)

A player who has no slot, whether they just joined during briefing, joined during the
game and went to spectator, or left their slot and reconnected, sees no marker that
belongs to a side.

**Why this priority**: today such a player sees both sides' plans for as long as they
like, which can be used on purpose.

**Independent Test**: in the demo world on a dedicated server, with markers of both
sides placed, a third client joins during briefing without taking a slot, then during
the game; a slotted player leaves their slot and reconnects.

**Acceptance Scenarios**:

1. **Given** both sides have markers, **When** a player joins during briefing and takes
   no slot, **Then** the briefing map shows no marker of either side.
2. **Given** both sides have markers and the game is running, **When** a player joins
   and goes to spectator without a slot, **Then** the spectator map shows no marker of
   either side.
3. **Given** a player in briefing leaves their slot and reconnects, **When** the
   briefing map opens, **Then** it shows no marker of either side.
4. **Given** a player without a slot, **When** they take a slot of side A, **Then**
   every marker of side A appears and none of side B.

---

### User Story 3 - Markers otherwise behave as before (Priority: P2)

Placing, editing and deleting markers, switching sides, markers that belong to no side,
and the marker age display all work as they do today.

**Why this priority**: the change touches the path every marker takes to a joining
player; nothing else about markers may change.

**Independent Test**: in the demo world on a dedicated server with two clients, run the
everyday marker actions before and after the change and compare.

**Acceptance Scenarios**:

1. **Given** a player with a slot, **When** they place, edit or delete a marker,
   **Then** the players of their side see the change and the other side does not, as
   today.
2. **Given** a player of side A, **When** they switch to a slot of side B, **Then** they
   see all of side B's markers and none of side A's, as today.
3. **Given** a marker that belongs to no side exists, **When** any player joins, with or
   without a slot, **Then** they see it.
4. **Given** markers of a player's side exist, **When** that player holds the key that
   shows marker ages, **Then** each marker shows the same age it would have shown
   without a reconnect.
5. **Given** a player of side A, **When** a Game Master places a character of side B for
   them, **Then** they see all of side B's markers and none of side A's.

---

### User Story 4 - Map lines follow the player's side (Priority: P2)

A player holds exactly their side's map lines, however they got the side, and none
after losing it.

**Why this priority**: lines are the same intel as markers; a player moved by a Game
Master keeps the old side's lines today.

**Independent Test**: in the demo world on a dedicated server, both sides draw lines in
briefing; reconnects, a session resume and a Game Master side change are checked as for
markers.

**Acceptance Scenarios**:

1. **Given** both sides have drawn lines, **When** a player of side A reconnects, **Then**
   they see all of side A's lines and none of side B's.
2. **Given** a session was resumed with lines of both sides, **When** a player claims
   their reserved slot, **Then** they see their side's lines and none of the other's.
3. **Given** a player of side A, **When** a Game Master places a character of side B for
   them, **Then** they see all of side B's lines and none of side A's.
4. **Given** a player with a slot, **When** they leave it, **Then** they see no lines.

---

### Edge Cases

- A marker placed by a player of side A in the half second between a side A player's
  connect and the return of their slot: the reconnecting player still receives it.
- A player whose character died and who reconnects: they see their side's markers if
  their slot is given back, and no side's markers if it is not.
- A Game Master or admin without a slot sees no side's markers, as already holds today
  for markers placed after they joined.
- A Game Master places a character of another side for a player: the player gets that
  side's markers and loses the old side's.
- The side's markers reach the player before their game knows the new side: the player
  still ends up with all of them.
- A player switches sides several times within a few seconds: they end up with the
  last side's markers only.
- A side with many markers (each player may place up to 100): the reconnecting player
  receives each of their side's markers once.
- A listen host: the host's own markers and lists are unchanged; only what is sent to
  joining players changes.
- Markers that are off screen (the game keeps those in a separate list): they follow the
  same rule as visible ones.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: What a player receives at the moment they join MUST contain no marker that
  belongs to a side; it MUST still contain every marker that belongs to no side.
- **FR-002**: Whenever a player has a side, however they got it (taking a slot, getting
  it back on reconnect, claiming it after a session resume, a Game Master placing a
  character for them, the game restoring it), they MUST end up holding every marker of
  that side that exists, restored ones included, with its position, icon, colour, text,
  author and age unchanged. This MUST hold when the side was given while their game was
  still loading, and after any number of side switches.
- **FR-003**: A player with no slot MUST see no marker that belongs to a side, on the
  briefing map, the in-game map and the spectator map, however and whenever they joined.
- **FR-004**: A player with a slot MUST never see, at any moment, a marker of another
  side.
- **FR-005**: Placing, editing and deleting markers, switching sides, the per-player
  marker limit and the server's marker log MUST behave as today.
- **FR-006**: The change MUST add no new replicated value and no new setting. It adds two
  requests from a player to the server, naming the side whose markers, and whose lines,
  the player wants; the server answers each only when that is the side it holds for the
  player, and the requests replace the server's own sends at slot assignment. The amount
  of marker and line data sent to a joining or reconnecting player MUST NOT grow.
- **FR-007**: On a listen host, the host's own markers MUST be unaffected, and the host
  player MUST still get their side's lines.
- **FR-008**: Whenever a player has a side, however they got it, they MUST end up holding
  exactly that side's map lines; a player who loses their side MUST hold none. This MUST
  hold when the side was given while their game was still loading.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: In the demo world on a dedicated server, across 5 reconnects of a slotted
  player (3 in briefing with the map open, 2 in the game with the map opened right after
  loading), 0 markers of the other side are seen at any moment, and 100 % of the
  player's own side's markers are shown within 5 seconds of the end of loading.
- **SC-002**: A player who joins without a slot sees 0 side markers on the briefing map
  and on the spectator map over 5 minutes, and after taking a slot sees 100 % of that
  side's markers within 5 seconds.
- **SC-003**: Markers that belong to no side are seen by 100 % of players, with or
  without a slot, whenever they joined.
- **SC-004**: Every check in User Story 3 gives the same result before and after the
  change, except scenario 5, which holds after it.
- **SC-005**: After 4 side switches in a row in briefing, the player holds 100 % of the
  last side's markers and none of the others.
- **SC-006**: Every scenario of User Story 4 holds: 100 % of the side's lines, 0 of
  another side's, within 5 seconds of the end of loading or of the side change.

## Assumptions

- A player's game can tell when its own side changes and can ask the server for that
  side's markers; the server knows which side it holds for each player. The plan names
  the official events this rests on.
- What a player receives at join is the same for every joining player and cannot be
  tailored to the player; the plan confirms this from the official scripts.
- Players who reconnect today receive their own side's markers twice (once at join, once
  when the slot returns); after the change they receive them once.
- The demo world has slots on two sides, or the plan names what to place there so that
  it does.
- Out of scope: squad leader markers, squad start markers, trackers, mission-maker
  markers, and the frozen icons the game leaves on an open map when a player switches
  sides.
- Ships in Workshop version 1.2.1, which is not published yet; the changelog line goes
  under that version in English and Russian.
