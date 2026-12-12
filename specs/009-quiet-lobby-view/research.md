# Research: Quiet Lobby View

All references are to the official scripts and game data at game version 1.9.0.42 and to
the official server configuration page.

## R1. What decides what a player without a body is sent

**Decision**: Treat the client's active camera as that player's observer on the server.
Moving the lobby camera moves what the server sends.

**Rationale**:

- The server keeps per-connection observers in `ObserversSystem`. Vanilla server code
  describes them as "cameras + connected players + GM free-camera"
  (`SCR_DefenderSpawnerComponent.c:604`) and notes that "GM and spectator cameras count
  as observers too" (`SCR_AIGroup.c:3047`). A spectator is a player without a body, so
  a body-less client's camera reaches the server as an observer.
- Vanilla's own spawn moves the engine camera to the spawn point "so streaming and
  rendering during the preload work around the spawn position"
  (`SCR_BaseGameMode.StartSpawnPreload`, `SCR_BaseGameMode.c:2273`).
- Lite Lobby code never touches observers; the lobby camera is the only position a
  waiting player has.
- Measured: quiet and heavy lobbies split by whether units stand within reach of the
  lobby camera's first position, and a faulty vehicle 1,085 m from that position reached
  every joining client 12 s after the camera was placed.

**Alternatives considered**:

- Server-side observer control (`ObserversSystem.InsertObserverMP` at a far point,
  `RplComponent.EnableStreamingForConnection`): `InsertObserverMP` adds an observer
  rather than replacing the camera, and `EnableStreamingForConnection` "ignores
  Connection/Node rules" with a performance warning; neither removes the camera's reach.
- Removing the camera: the engine then keeps a default camera at a position script
  cannot reach (proven in game when the lobby camera was introduced), so the reach
  would sit wherever the engine left it, under the sea on some terrains.

## R2. How far the reach goes

**Decision**: The reach is the server setting `networkViewDistance`; design for the
default and for this project's servers (1,500 m), and document the limit for larger
values.

**Rationale**: The server configuration page defines `gameProperties.networkViewDistance`
as "Maximum network streaming range of replicated entities", range 500 to 5,000,
default 1,500. The production servers measured for this feature run 1,500.
The 1,085 m vehicle fits it. No script API returns the server's value to a client
(only `SCR_DSGameProperties.networkViewDistance` in the hosting menu), so the client
cannot adapt the distance at runtime.

**Alternatives considered**: Reading the value on the server and replicating it, to
place the camera exactly out of reach: adds a replicated value for a setting almost no
server raises, against FR-009.

## R3. Where a camera can stand out of reach on any terrain

**Decision**: 2,000 m beyond the minimum corner of the world bounding box on both
horizontal axes (`BaseWorld.GetBoundBox` mins minus 2,000 in x and z), 300 m above the
higher of the surface and zero at that point, looking at the middle of the world. The
camera is placed once and never moves.

**Rationale**:

- Inside the terrain no point can be guaranteed out of reach: a 4 km terrain is smaller
  than two reaches, and missions place content anywhere on it.
- Vanilla lets its own Game Master camera fly to exactly that limit:
  `SCR_LimitBoxManualCameraComponent` clamps it to the world box extended by 2,000 m on
  every side (`m_vBoundsMin` default `-2000 -2000 -2000`, `m_vBoundsMax` default
  `2000 2000 2000`, relative to `world.GetBoundBox`), and `ManualCameraEdit.et` uses that
  component. A camera entity at that point is therefore a position the game itself
  produces in normal play.
- From that corner every point of the world box is at least 2,828 m away
  (√(2,000² + 2,000²)), so nothing inside the box is in reach on any server with
  `networkViewDistance` up to 2,800 m, the default and this project's servers included.
- The base manual camera prefab the lobby camera inherits (`ManualCameraBase.et`)
  carries no limit box, and its terrain and height components act only while the
  camera moves; the lobby camera has input disabled.
- 300 m above the higher of surface and zero is the current fallback height and keeps
  the listener above water (FR-004), including over open sea outside the terrain.
- Looking toward the middle keeps the map in view for an admin who closes the lobby;
  the operator ruled that what the view shows carries no requirement beyond not being
  under water (spec FR-011).

**Alternatives considered**:

- Further than 2,000 m out, to cover a 5,000 m reach: no vanilla camera goes there, and
  entities far outside the world hit "Entity out of world bounds" (seen at y = 50,000
  with the voice proxies). Unsanctioned for a benefit only servers above 2,800 m would
  see.
- Choosing the corner farthest from mission content: the client cannot see content that
  is not sent to it, and slot bodies out of reach do not resolve; it needs server data
  on the wire (FR-009) for a case the fixed corner already covers.
- Keeping the middle of the world but higher: observers are two-dimensional
  (`ObserversSystem` takes x and z), so height changes nothing.
- The engine camera alone (`BaseWorld.SetCamera` as in `StartSpawnPreload`) without a
  camera entity: the lobby keys and the Game Master restore hang off the camera entity;
  replacing it is a larger change with no network gain.

## R4. What the current re-aim does and why it goes

**Decision**: Delete the move onto a slot body (`FindAnySlotEntity`, `Aim`, `RetryAim`,
the retry counters and the `UNIT_*` constants).

**Rationale**: The move exists only to keep the camera over dry land (the operator,
2026-12-12), which the new height rule guarantees everywhere. It is also what puts the
camera inside a base: a slot body resolves on a client only once it has been sent to that
client, so the camera hops onto exactly the units already in reach. With the camera out
of reach no body ever resolves, so the code would be dead (Principle VI).

## R5. Does the demo world reproduce a heavy lobby

**Decision**: Yes, as far as reading the layers can tell; the quickstart measures it
before the change.

**Rationale**: `worlds/Arland/LobbyDemo.ent` places the USSR squad, a BTR-70 and a
UAZ-452 at about (1800, 1930) and the US squad with two M1025 at about (1670, 2585),
both within about a kilometre of the middle of Arland, so the current camera starts
within reach of them and then hops onto a slot body. The baseline
measurement in the quickstart confirms it. If the demo world's lobby measures below
1 Mbit/s, it still shows the change (baseline above the quiet level, result at it), and
the magnitude check runs on a formerly heavy mission on a test server.

## R6. Things the change must not disturb

**Decision**: No other code depends on where the lobby camera stands.

**Rationale**:

- Menu voice: rooms are proxy positions at y = 10,000 and the gate is proxy-to-proxy
  distance; the listener is already about ten kilometres from the proxies today.
- The no-menu input context (`KeepLobbyKeysAlive`), the Game Master restore
  (`OnEditorClosed`, `RestoreAfterEditor`) and the hand-over at GAME (`Hide`) use the
  camera entity, not its position.
- The camera is client-local (`Show` returns on a dedicated server) and has no
  `RplComponent`, so nothing new is replicated.

## Known limit

A server that raises `networkViewDistance` above about 2,800 m can still reach content
standing in the world box corner nearest the camera. Recorded in the plan; not handled.
