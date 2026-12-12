# Feature Specification: Side Markers on Join

**Feature Branch**: `010-join-marker-gate`

**Created**: 2026-12-12

**Status**: Draft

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

---

### Edge Cases

- A marker placed by a player of side A in the half second between a side A player's
  connect and the return of their slot: the reconnecting player still receives it.
- A player whose character died and who reconnects: they see their side's markers if
  their slot is given back, and no side's markers if it is not.
- A Game Master or admin without a slot sees no side's markers, as already holds today
  for markers placed after they joined.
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
- **FR-002**: When a player is given a slot (taking one, getting it back on reconnect, or
  claiming it after a session resume), they MUST receive every marker of that slot's
  side that exists at that moment, restored ones included, with its position, icon,
  colour, text, author and age unchanged.
- **FR-003**: A player with no slot MUST see no marker that belongs to a side, on the
  briefing map, the in-game map and the spectator map, however and whenever they joined.
- **FR-004**: A player with a slot MUST never see, at any moment, a marker of another
  side.
- **FR-005**: Placing, editing and deleting markers, switching sides, the per-player
  marker limit and the server's marker log MUST behave as today.
- **FR-006**: The change MUST add nothing to the network: no new replicated value, no new
  message, no new setting. The amount of marker data sent to a joining or reconnecting
  player MUST NOT grow.
- **FR-007**: On a listen host, the host's own markers MUST be unaffected.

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
  change.

## Assumptions

- A player gets a side only by being given a slot by the lobby, and every way of being
  given a slot already sends that player their side's markers. This was checked in the
  current code; the plan confirms it holds for every path.
- What a player receives at join is the same for every joining player and cannot be
  tailored to the player; the plan confirms this from the official scripts.
- Players who reconnect today receive their own side's markers twice (once at join, once
  when the slot returns); after the change they receive them once.
- The demo world has slots on two sides, or the plan names what to place there so that
  it does.
- Out of scope: squad leader markers, squad start markers, trackers, mission-maker
  markers, map lines, and the frozen icons the game leaves on an open map when a player
  switches sides.
- Ships in Workshop version 1.2.1, which is not published yet; the changelog line goes
  under that version in English and Russian.
