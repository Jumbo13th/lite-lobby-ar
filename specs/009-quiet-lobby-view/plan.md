# Implementation Plan: Quiet Lobby View

**Branch**: `009-quiet-lobby-view` | **Date**: 2026-12-12 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/009-quiet-lobby-view/spec.md`

## Summary

A player without a body is sent whatever lies within the server's streaming reach of
their camera, and today every waiting player's lobby camera stands at the same spot
inside the map and then hops onto a slot body. The lobby camera is placed once, 2,000 m
beyond the minimum corner of the world bounding box (the outer limit the game allows its
own Game Master camera), 300 m above the higher of surface and zero, looking at the
middle of the world, and never moves. Every point of the world is then at least 2,828 m
away, beyond the default reach of 1,500 m. The move onto a slot body is deleted. One
script changes; nothing is added to the network.

## Technical Context

**Language/Version**: Enforce Script, Arma Reforger 1.9.0.42

**Primary Dependencies**: official game scripts: `SCR_ManualCamera` (base of
`LL_SpectatorCamera`), `CameraManager`, `BaseWorld.GetBoundBox` / `GetSurfaceY`

**Storage**: N/A

**Testing**: manual, per the constitution: the demo world on a dedicated server with one
and with two to three clients, then a production lobby and GAME start at full player count
([quickstart.md](quickstart.md))

**Target Platform**: game client only; the lobby camera never exists on a dedicated
server (`LL_LobbyCamera.Show` returns there)

**Project Type**: game addon (Arma Reforger mod)

**Performance Goals**: at most 0.2 Mbit/s from the server to each waiting player (was up
to 2.9); no mass stalled-stream kick at GAME start

**Constraints**: no new replicated value, message or setting (FR-009); a camera position
the game itself produces (world box plus 2,000 m); works on any terrain without mission
or server settings (FR-003)

**Scale/Scope**: 127 players; one file, `scripts/game/Spectator/LL_LobbyCamera.c`, plus
the changelog pages

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|---|---|---|
| I. Engine fidelity | Position limit copied from vanilla's Game Master camera bounds (`SCR_LimitBoxManualCameraComponent`, world box ±2,000 m, used by `ManualCameraEdit.et`). Cameras as observers: `SCR_DefenderSpawnerComponent.c:604`, `SCR_AIGroup.c:3047`; camera drives streaming: `SCR_BaseGameMode.StartSpawnPreload`. Reach: official server configuration, `networkViewDistance`. | Pass |
| II. Ask, never assume | Fix scope (camera only) and the view (no requirement beyond "not under water") decided by the operator 2026-12-12. Open limit (servers above ~2,800 m reach) stated, not decided silently. | Pass |
| III. KISS | One fixed rule, no per-mission or per-server input, no adaptive search. | Pass |
| IV. YAGNI | No setting, no attribute, no handling for reaches above 2,800 m. | Pass |
| V. Replication | Nothing new on the wire. Visibility: local-only (the camera has no `RplComponent` and runs only on clients). Removes up to ~370 Mbit/s of lobby traffic at 127 players. | Pass |
| VI. Comments, hygiene | The re-aim code (`FindAnySlotEntity`, `Aim`, `RetryAim`, retry fields, `UNIT_*` constants) is deleted, not disabled. The class comment and the placement comment state the WHY (out of the server's streaming reach) in one or two lines. No other addon or server named. | Pass |
| VII. Optional integrations | Not touched. | Pass |
| Engine and asset constraints | No prefab, layout, config or audio change; no Workbench step beyond compiling. | Pass |
| User interface | No screen changes; players never see the view (opaque lobby background, full-screen briefing map). | Pass |
| Localization | No user-visible string; the log line is not localized. | Pass |
| Documentation | Changelog entry in `docs/src/content/docs/changelog.mdx` and `docs/src/content/docs/ru/changelog.mdx` under the next Workshop version. | Pass |
| Testability | Demo world on a dedicated server reproduces a heavy lobby (research R5); quickstart names the steps and the measurement. Production check for the 127-player outcome (SC-002, SC-003). | Pass |

Post-design re-check (after Phase 1): unchanged, all pass. No complexity to justify.

## Design

### Placement (replaces `BuildTransform`)

- `world.GetBoundBox(mins, maxs)`; position x = `mins[0] - 2000`, z = `mins[2] - 2000`.
- Height: `Math.Max(world.GetSurfaceY(x, z), 0) + 300`, the current fallback formula.
- Orientation: `LL_SpectatorCamera.LookAt(from, middle)`, with `middle` the centre of the
  world box at the surface height there.
- No world (should not happen on a client in a loaded mission): identity transform, as
  today.

### Lifetime (unchanged apart from the re-aim)

- `UpdateForState`: SLOTSELECTION or BRIEFING → `Show`, anything else → `Hide`. The retry
  counter reset goes.
- `Show`: guards on a dedicated server and on a player who controls an entity; the
  game-state re-read goes, since `Show` is now reached only from `UpdateForState` in slot
  selection or briefing. If the camera exists, nothing to do. Spawns the camera at
  the placement, disables input, makes it current, hooks the Game Master close, starts
  `KeepLobbyKeysAlive`, logs `[LL_Lobby] Lobby camera placed at <x, y, z>` (FR-010; the
  placement is now also the final position).
- `Hide`: unchanged, minus removing the no-longer-queued `Show`.
- Deleted: `FindAnySlotEntity`, `Aim`, `RetryAim`, `m_iAimRetries`, `m_bAimedAtUnit`,
  `AIM_RETRIES`, `AIM_RETRY_MS`, `UNIT_HEIGHT`, `UNIT_DISTANCE`. `WORLD_LOOK_AHEAD` goes
  (the camera looks at the middle instead); `WORLD_HEIGHT` stays.

### Not changed

`KeepLobbyKeysAlive`, `OnEditorClosed`, `RestoreAfterEditor`, the owner
(`LL_LobbyPlayerComponent.OpenMenuForState`), the spectator camera, the Game Master
camera, menu voice, GAME start.

### Known limit

A server with `networkViewDistance` above about 2,800 m can still reach content in the
world box corner nearest the camera (research, "Known limit").

## Operator steps

1. Compile in Workbench; no asset to import or check.
2. Run the quickstart baseline with the current build before installing the change.
3. Run the quickstart with the change: demo world on a dedicated server, then a formerly
   heavy mission on a test server.
4. Publish; check SC-002 and SC-003 on the first game nights.

## Project Structure

### Documentation (this feature)

```text
specs/009-quiet-lobby-view/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

`contracts/` is not created: the feature exposes no interface. The only observable output
is the existing log line, described in [data-model.md](data-model.md).

### Source Code

```text
Lite Lobby/scripts/game/Spectator/
└── LL_LobbyCamera.c        # placement rule; re-aim removed

docs/src/content/docs/
├── changelog.mdx           # entry under the next Workshop version
└── ru/changelog.mdx
```

**Structure Decision**: the change stays inside the existing lobby camera class; no new
file.

## Complexity Tracking

None.
