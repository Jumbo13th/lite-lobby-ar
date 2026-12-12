# Implementation Plan: Side Markers on Join

**Branch**: `010-join-marker-gate` | **Date**: 2026-12-12 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/010-join-marker-gate/spec.md`

## Summary

The marker manager's join snapshot carries every placed marker of every side to each
joining player, and the client keeps them until its side changes. The snapshot cannot be
tailored per player, so it will carry only markers that belong to no side. A player's own
side's markers already reach them separately whenever a slot gives them a side. One
modded class changes; three comments that described the old delivery are corrected.

## Technical Context

**Language/Version**: Enforce Script, Arma Reforger 1.9.0.42

**Primary Dependencies**: official game scripts: `SCR_MapMarkerManagerComponent`
(`RplSave`, `GetStaticMarkers`, `GetDisabledMarkers`), `SCR_MapMarkerBase`

**Storage**: N/A

**Testing**: manual, per the constitution: the demo world on a dedicated server with two
or three clients ([quickstart.md](quickstart.md))

**Target Platform**: dedicated server (the snapshot is written by the authority); no
client code changes

**Project Type**: game addon (Arma Reforger mod)

**Performance Goals**: marker data sent to a joining or reconnecting player does not grow
(it shrinks: own-side markers are no longer sent twice)

**Constraints**: no new replicated value, message or setting (FR-006); vanilla's
snapshot format and write code stay the ones that run (research R3)

**Scale/Scope**: 127 players, up to 100 markers per player; one script,
`scripts/game/Modded/LL_M_SCR_MapMarkerManagerComponent.c`, plus comment corrections in
`LL_LobbyPlayerComponent.c` and `LL_LobbyManager.c`, plus the changelog pages

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|---|---|---|
| I. Engine fidelity | Vanilla `RplSave` keeps running; only the lists it reads are filtered. Overriding an inherited `RplSave` with a super call follows `SCR_ExtendedTask.RplSave`. | Pass |
| II. Ask, never assume | Fix on the server and "no slot, no side markers" decided by the operator 2026-12-12. The client faction-request path (research R4) is reported, not decided silently. | Pass |
| III. KISS | One flag and two accessor overrides; no new delivery path, the existing slot-assignment send covers every case. | Pass |
| IV. YAGNI | No setting, no log line, no test command; the frozen-icon and faction-request issues are reported, not built. | Pass |
| V. Replication | No new value or message. Visibility: side markers are faction-scoped and now leave the server only through the per-player sends (`RpcDo_OwnerAddMarker`, owner-only); the join snapshot keeps only public (no-faction) markers. `RplSave`/`RplLoad` still mirror: vanilla writes the count from the list it writes. | Pass |
| VI. Comments, hygiene | One or two WHY lines on the new overrides; the three comments that say markers are "re-sent" or "received before slotting" are corrected, since the slot-assignment send is now the only delivery of existing side markers. No other addon named. | Pass |
| VII. Optional integrations | Not touched. | Pass |
| Engine and asset constraints | No prefab, layout, config or audio change; no Workbench step beyond compiling. | Pass |
| User interface | No screen changes. | Pass |
| Localization | No user-visible string. | Pass |
| Documentation | Changelog line in `docs/src/content/docs/changelog.mdx` and `docs/src/content/docs/ru/changelog.mdx` under 1.2.1 (unpublished). | Pass |
| Testability | Demo world has two sides (research R7); quickstart names the steps. Markers with no faction cannot be created in the demo world; that check falls back to a mission that has them, or to reading the filter. | Pass |

Post-design re-check (after Phase 1): unchanged, all pass. No complexity to justify.

## Design

### Join snapshot (`LL_M_SCR_MapMarkerManagerComponent`)

- `protected bool m_bLLWritingJoinData;`
- `override protected bool RplSave(ScriptBitWriter writer)`: set the flag, call
  `super.RplSave(writer)`, clear the flag, return super's result.
- `override array<SCR_MapMarkerBase> GetStaticMarkers()` and
  `override array<SCR_MapMarkerBase> GetDisabledMarkers()`: take super's copy; while the
  flag is set, remove every marker whose `GetMarkerFactionFlags() != 0`; return it.
- One shared helper removes side markers from an array, used by both accessors.
- The class header comment adds the join snapshot to what the class gates.

### Corrected comments

- `LL_LobbyPlayerComponent`, above `SendStaticMarker_S` / `SyncFactionMarkers_S`: the
  send on slot assignment is how a player gets their side's existing markers at all (the
  join data carries none), as well as after a side switch.
- `LL_LobbyPlayerComponent.RpcDo_OwnerAddMarker`: the duplicate check now guards a slot
  switch within the same side, where the client may still hold the markers.
- `LL_LobbyManager.SetPlayerEngineFaction_S`: the send is the delivery of the side's
  markers, not only a re-send after pruning.

### Not changed

The live gate (`OnAskAddStaticMarker`), removal broadcast, the client-side drop in
`OnAddSynchedMarker`, `SyncFactionMarkers_S`, session save and restore, the replay
recorder, the marker dialog and age display.

## Operator steps

1. Compile in Workbench; no asset to import or check.
2. Run the quickstart on a dedicated server with the demo world, two or three clients.
3. Publish with 1.2.1.

## Project Structure

### Documentation (this feature)

```text
specs/010-join-marker-gate/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

`contracts/` is not created: the feature exposes no interface.

### Source Code

```text
Lite Lobby/scripts/game/
├── Modded/LL_M_SCR_MapMarkerManagerComponent.c   # join snapshot filter
└── Core/
    ├── LL_LobbyPlayerComponent.c                 # comments only
    └── LL_LobbyManager.c                         # comment only

docs/src/content/docs/
├── changelog.mdx           # 1.2.1 line
└── ru/changelog.mdx
```

**Structure Decision**: the change stays in the modded marker manager that already holds
the live gate.

## Complexity Tracking

None.
