# Implementation Plan: Side Markers on Join

**Branch**: `010-join-marker-gate` | **Date**: 2026-12-12, revised 2026-12-12 after review | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/010-join-marker-gate/spec.md`

## Summary

The marker manager's join snapshot carries every placed marker of every side to each
joining player, and the client keeps them until its side changes. The snapshot cannot be
tailored per player, so it carries only markers that belong to no side. A player's own
side's markers are then delivered on request: the player's game asks once its controller
is ready and whenever its side changes, and the server answers with the markers of the
side it holds for that player. The request replaces the server's send at slot assignment,
which could be lost at connect time, missed sides given by the game itself, and could
arrive before the player's game knew the new side (research R4, R8, R9). Map lines,
which had the first two gaps, move to the same request model through the line store's
existing paced sync (research R11).

## Technical Context

**Language/Version**: Enforce Script, Arma Reforger 1.9.0.42

**Primary Dependencies**: official game scripts: `SCR_MapMarkerManagerComponent`
(`RplSave`, `GetStaticMarkers`, `GetDisabledMarkers`), `SCR_MapMarkerBase`,
`SCR_FactionManager` (`SGetLocalPlayerFaction`, `SGetPlayerFaction`,
`GetOnPlayerFactionCountChanged`), `SCR_FactionAffiliationComponent.GetOnFactionChanged`

**Storage**: N/A

**Testing**: manual, per the constitution: the demo world on a dedicated server with two
or three clients ([quickstart.md](quickstart.md))

**Target Platform**: dedicated server (the snapshot and the answer) and game clients (the
request)

**Project Type**: game addon (Arma Reforger mod)

**Performance Goals**: marker data sent to a joining or reconnecting player does not grow
(it shrinks: own-side markers are no longer sent twice); one answer per side change

**Constraints**: no new replicated value or setting; one new request (FR-006); vanilla's
snapshot format and write code stay the ones that run (research R3)

**Scale/Scope**: 127 players, up to 100 markers per player;
`scripts/game/Modded/LL_M_SCR_MapMarkerManagerComponent.c`,
`scripts/game/Core/LL_LobbyPlayerComponent.c`, `scripts/game/Core/LL_LobbyManager.c`, the
changelog pages

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|---|---|---|
| I. Engine fidelity | Vanilla `RplSave` keeps running; only the lists it reads are filtered. Overriding an inherited `RplSave` with a super call follows `SCR_ExtendedTask.RplSave`. The request follows Lite Lobby's roster pull (`AskSyncRoster`); the side events are the official ones vanilla's marker manager uses (`GetOnFactionChanged`) and the faction manager raises (`GetOnPlayerFactionCountChanged`). | Pass |
| II. Ask, never assume | Fix on the server and "no slot, no side markers" decided by the operator 2026-12-12; delivery on request approved by the operator 2026-12-12 after review. The client faction-request path (research R4) is reported, not decided silently. | Pass |
| III. KISS | One flag and two accessor overrides for the snapshot; one request, one answer, one client-side value; no server-side state. | Pass |
| IV. YAGNI | No setting, no log line, no test command, no throttle (research R10); the frozen-icon and faction-request issues are reported, not built. | Pass |
| V. Replication | New: `RpcAsk_SideMarkers(int)` and `RpcAsk_SideLines(int)`, client → server, reliable. Visibility of the answers: the requesting player only (`RpcDo_OwnerAddMarker`, the existing owner line RPCs); the server validates that the asked side is the side it holds for that player, so a client never names a side it may see. Lines keep the store's pacing (10 per player, 100 per tick). The join snapshot keeps only public (no-faction) markers. `RplSave`/`RplLoad` still mirror. | Pass |
| VI. Comments, hygiene | One or two WHY lines on the new overrides and handlers; comments that describe the old slot push are corrected or removed with it; no comment inside a method body is added. No other addon named. | Pass |
| VII. Optional integrations | Not touched. | Pass |
| Engine and asset constraints | No prefab, layout, config or audio change; no Workbench step beyond compiling. | Pass |
| User interface | No screen changes. | Pass |
| Localization | No user-visible string. | Pass |
| Documentation | Changelog line in `docs/src/content/docs/changelog.mdx` and `docs/src/content/docs/ru/changelog.mdx` under 1.2.1 (Workshop version unpublished; the GitHub release v1.2.1 notes gain the line when this merges, with the operator's OK). | Pass |
| Testability | Demo world has two sides (research R7); quickstart names the steps, side switches and the Game Master case included. Markers with no faction cannot be created in the demo world; that check falls back to a mission that has them, or to reading the filter. | Pass |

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
- The class header comment says side markers reach a player through the request.

### Delivery on request (`LL_LobbyPlayerComponent`)

Client (the local controller's component; on a dedicated server `CheckAndOpenLobby`
never reaches it):

- `protected int m_iSideMarkersAsked = -1;` the side index last asked for markers (-1:
  none, -2: unknown after a purge kept another side).
- `protected int m_iSideLinesAsked = -1;` the side index last asked for lines.
- `protected bool m_bSideEventsSubscribed;`
- `SubscribeSideEvents()`, called from `CheckAndOpenLobby` next to
  `SubscribeStatsEvents()`: once, insert `OnFactionCountChanged_Local` into
  `SCR_FactionManager.GetOnPlayerFactionCountChanged()` and, except on a listen host,
  `OnControllerFactionChanged_Local` into the own controller's
  `SCR_PlayerFactionAffiliationComponent.GetOnFactionChanged()`; then `RefreshSide()`.
- `RefreshSide()`: index of `SCR_FactionManager.SGetLocalPlayerFaction()` (-1 without
  one).
  - Lines: differs from `m_iSideLinesAsked` → store it and ask `RpcAsk_SideLines(index)`,
    none included; on a listen host call the handler directly.
  - Markers (not on a listen host, whose lists hold every marker): differs from
    `m_iSideMarkersAsked` → store it; not -1 → `Rpc(RpcAsk_SideMarkers, index)`.
- `OnFactionCountChanged_Local(Faction faction, int newCount)` → `RefreshSide()`.
- `OnControllerFactionChanged_Local(FactionAffiliationComponent owner, Faction previousFaction,
  Faction newFaction)`: vanilla's purge runs on the same event; if `newFaction`'s index is
  not `m_iSideMarkersAsked`, set `m_iSideMarkersAsked = -2` and call `RefreshSide()` one
  frame later (`CallLater`, 0). Lines are untouched by the purge.
- `OnDelete`: remove the faction manager handler and the queued refresh.

Server:

- `[RplRpc(RplChannel.Reliable, RplRcver.Server)] protected void RpcAsk_SideMarkers(int
  factionIndex)`: the side the server holds for `GetPlayerId()`
  (`SCR_FactionManager.SGetPlayerFaction`); none, or its index differs from
  `factionIndex` → return; else `SyncFactionMarkers_S(faction)`.
- `SyncFactionMarkers_S` becomes protected (its only caller is the request).
- `RpcDo_OwnerAddMarker` keeps the id check: an answer can overlap with markers already
  held (a live send, an earlier answer, a slot switch within the same side).
- `[RplRpc(RplChannel.Reliable, RplRcver.Server)] protected void RpcAsk_SideLines(int
  factionIndex)`: the side the server holds for `GetPlayerId()`, -1 for none; differs from
  `factionIndex` → return; else `LL_LobbyManager.GetMapLineStore().StartSync_S(playerId,
  faction, true)` (research R11).

### Slot pushes removed (`LL_LobbyManager.SetPlayerEngineFaction_S`)

The `SyncFactionMarkers_S` call and its comment, and the `StartSync_S` call, are removed.
`LL_MapLineStore.Restore_S` keeps its own `StartSync_S` for players connected at restore.

### Not changed

The live gate (`OnAskAddStaticMarker`, `SendStaticMarker_S`), removal broadcast, the
client-side drop and trusted add in `OnAddSynchedMarker`, session save and restore, the
replay recorder, the marker dialog and age display; the line store's checks, storage,
pacing, live sends and `ForgetPlayer_S`.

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

`contracts/` is not created: the feature exposes no interface outside the addon.

### Source Code

```text
Lite Lobby/scripts/game/
├── Modded/LL_M_SCR_MapMarkerManagerComponent.c   # join snapshot filter
└── Core/
    ├── LL_LobbyPlayerComponent.c                 # request, answer, client triggers
    └── LL_LobbyManager.c                         # slot pushes removed

docs/src/content/docs/
├── changelog.mdx           # 1.2.1 line
└── ru/changelog.mdx
```

**Structure Decision**: the snapshot filter stays in the modded marker manager; the
request and answer live in the player component, the only client-server channel.

## Complexity Tracking

None.
