---

description: "Task list for Side Markers on Join"
---

# Tasks: Side Markers on Join

**Input**: Design documents from `/specs/010-join-marker-gate/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, quickstart.md

**Tests**: none requested; there is no automated test harness for game code. Validation
is the quickstart, run by the operator on a dedicated server.

**Organization**: Tasks are grouped by user story. Paths are relative to the repository
root.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2, US3)

## Phase 1: Setup

No setup: the feature changes existing files.

---

## Phase 2: Foundational (Baseline)

- [ ] T001 Operator: with the current `main` build, run quickstart setup and sections 1 and 2 on the demo world on a dedicated server; record whether B sees A's markers after a reconnect and whether C sees both sides' markers without a slot. This confirms the cause before the fix is installed.

**Checkpoint**: the reported behaviour is reproduced with the current build, or the pull
request says it was not.

---

## Phase 3: User Story 1 - A reconnecting player never sees the enemy's markers (Priority: P1) 🎯 MVP

**Goal**: the join snapshot carries no side markers; a reconnecting player gets their own
side's markers only from the slot assignment.

**Independent Test**: quickstart section 1 with the new build.

- [X] T002 [US1] In `Lite Lobby/scripts/game/Modded/LL_M_SCR_MapMarkerManagerComponent.c` add `protected bool m_bLLWritingJoinData;` and `override protected bool RplSave(ScriptBitWriter writer)` that sets the flag, calls `super.RplSave(writer)`, clears the flag and returns super's result (plan Design, research R3; FR-001, FR-006).
- [X] T003 [US1] In the same file add `override array<SCR_MapMarkerBase> GetStaticMarkers()` and `override array<SCR_MapMarkerBase> GetDisabledMarkers()`: take super's copy and, while `m_bLLWritingJoinData` is set, remove every marker with `GetMarkerFactionFlags() != 0` through one shared protected helper `LL_RemoveSideMarkers(notnull array<SCR_MapMarkerBase> markers)`; return the copy. Depends on T002.
- [X] T004 [US1] In the same file, comments per constitution VI: the class header adds that the join snapshot carries only markers with no side, because `RplSave` has no recipient and a side's existing markers reach a player when a slot gives them that side; one line on the `RplSave` override saying why vanilla's write code is kept (its count and entries come from the same filtered list). Depends on T003.

**Checkpoint**: the file compiles in Workbench; User Story 1 is testable on its own.

---

## Phase 4: User Story 2 - A player without a slot sees no side's markers (Priority: P1)

**Goal**: a player with no side never holds a side marker.

**Independent Test**: quickstart section 2 with the new build.

- [X] T005 [US2] Confirm in code that a player with no side has no path that delivers side markers after T002–T003: the snapshot (filtered), `OnAskAddStaticMarker` (skips players without a faction), `SyncFactionMarkers_S` (called only with a faction), and `RPC_DoAddStaticMarker` (used only for markers with no faction) in `Lite Lobby/scripts/game/Modded/LL_M_SCR_MapMarkerManagerComponent.c`, `Lite Lobby/scripts/game/Core/LL_LobbyPlayerComponent.c` and `Lite Lobby/scripts/game/Core/LL_LobbyManager.c` (FR-003). Depends on T003.

**Checkpoint**: no delivery path for side markers to a player without a side remains.

---

## Phase 5: User Story 3 - Markers otherwise behave as before (Priority: P2)

**Goal**: placing, editing, deleting, side switches, restored markers and ages unchanged;
comments describe the new delivery correctly.

**Independent Test**: quickstart sections 3 and 4.

- [X] T006 [P] [US3] In `Lite Lobby/scripts/game/Core/LL_LobbyPlayerComponent.c`, correct the comments that described the old delivery: above `SendStaticMarker_S`/`SyncFactionMarkers_S`, the send on slot assignment is how a player gets their side's existing markers at all (the join data carries none) and again after a side switch; in `RpcDo_OwnerAddMarker`, the duplicate check guards a slot switch within the same side, where the client may still hold the markers (plan "Corrected comments"). Comments only.
- [X] T007 [P] [US3] In `Lite Lobby/scripts/game/Core/LL_LobbyManager.c` `SetPlayerEngineFaction_S`, correct the comment above the `SyncFactionMarkers_S` call: this send delivers the side's existing markers, which the join data no longer carries and the client drops on a switch. Comment only.
- [X] T008 [US3] Review the full diff against plan "Not changed": the live gate, removal broadcast, the client-side drop in `OnAddSynchedMarker`, `SyncFactionMarkers_S`, the session save (`LL_MarkerSerializer`), the replay recorder (`LL_ReplayMap`) and the marker UI are untouched, and they read the accessors outside `RplSave` (FR-005, FR-007). Depends on T004, T006, T007.

**Checkpoint**: no behaviour other than the join snapshot differs in the diff.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [X] T009 [P] Add the changelog line under `## 1.2.1 {#v1-2-1}` in `docs/src/content/docs/changelog.mdx` and the Russian line in `docs/src/content/docs/ru/changelog.mdx`: a reconnecting player no longer sees the other side's placed markers for a few seconds, and a player without a slot sees no side's placed markers.
- [ ] T010 Operator: compile in Workbench and run the quickstart (sections 1–3; 4 on a mission with **Session Saves**; 5 where possible) on a dedicated server with the demo world.
- [ ] T011 Operator: publish 1.2.1.

---

## Phase 7: Delivery on request (revision after review, 2026-12-12)

**Goal**: a player's own side's markers arrive whenever and however they get a side,
after their game has loaded and knows the side (spec FR-002, research R8–R10).

**Independent Test**: quickstart sections 1, 3 (with steps 4 and 5) and 4.

- [X] T012 [US1] In `Lite Lobby/scripts/game/Core/LL_LobbyPlayerComponent.c` add `[RplRpc(RplChannel.Reliable, RplRcver.Server)] protected void RpcAsk_SideMarkers(int factionIndex)`: return unless `SCR_FactionManager.SGetPlayerFaction(GetPlayerId())` exists and its index equals `factionIndex`; then `SyncFactionMarkers_S(faction)`. Make `SyncFactionMarkers_S` protected (plan "Delivery on request", server).
- [X] T013 [US1] In the same file add the client side per plan "Delivery on request": `m_iSideMarkersAsked = -1`, `m_bSideMarkerEventsSubscribed`, `SubscribeSideMarkerEvents()` (called in `CheckAndOpenLobby` next to `SubscribeStatsEvents()`), `RefreshSideMarkers()`, `OnFactionCountChanged_Local(Faction faction, int newCount)`, `OnControllerFactionChanged_Local(FactionAffiliationComponent owner, Faction previousFaction, Faction newFaction)`; remove the handlers and the queued refresh in `OnDelete`. Depends on T012.
- [X] T014 [P] [US1] In `Lite Lobby/scripts/game/Core/LL_LobbyManager.c` `SetPlayerEngineFaction_S`, remove the `SyncFactionMarkers_S` call and its comment; keep the map line sync.
- [X] T015 [US3] Comments per constitution VI: the header of `Lite Lobby/scripts/game/Modded/LL_M_SCR_MapMarkerManagerComponent.c` points at the request instead of `SyncFactionMarkers_S`; in `LL_LobbyPlayerComponent.c` the section comment above the marker sends describes the request, and the comment inside `RpcDo_OwnerAddMarker` moves to the method and names the overlaps it guards. Depends on T013, T014.
- [X] T017 [P] Add a second 1.2.1 changelog line in `docs/src/content/docs/changelog.mdx` and `docs/src/content/docs/ru/changelog.mdx`: a player who switched sides, or whom the Game Master moved to another side, could be left without the new side's markers.
- [X] T016 [US3] Review the full diff: `SyncFactionMarkers_S` has no caller but `RpcAsk_SideMarkers`; nothing in the request path runs on a dedicated server's own components or on a listen host's own game; plan "Not changed" holds (FR-005, FR-007). Depends on T015.

**Checkpoint**: compiles in Workbench; T010 then runs the revised quickstart.

---

## Phase 8: User Story 4 - Map lines follow the player's side (P2, added 2026-12-12)

**Goal**: a player holds exactly their side's lines however they got the side, none
without one (spec FR-007, FR-008, research R11).

**Independent Test**: quickstart sections 1, 2.3, 3.4, 3.5, 4 and 5.

- [X] T018 [US4] In `Lite Lobby/scripts/game/Core/LL_LobbyPlayerComponent.c` add `[RplRpc(RplChannel.Reliable, RplRcver.Server)] protected void RpcAsk_SideLines(int factionIndex)`: return unless the index of `SCR_FactionManager.SGetPlayerFaction(GetPlayerId())` (-1 for none) equals `factionIndex`; then `LL_LobbyManager.GetInstance().GetMapLineStore().StartSync_S(GetPlayerId(), faction, true)`.
- [X] T019 [US4] In the same file generalise the client side per plan "Delivery on request": rename `m_bSideMarkerEventsSubscribed` → `m_bSideEventsSubscribed`, `SubscribeSideMarkerEvents()` → `SubscribeSideEvents()` (the controller handler only off a listen host), `RefreshSideMarkers()` → `RefreshSide()`; add `m_iSideLinesAsked = -1`; `RefreshSide()` asks for lines on every change of the side index, none included, calling `RpcAsk_SideLines` directly on a listen host, and asks for markers as before only off a listen host. Depends on T018.
- [X] T020 [P] [US4] In `Lite Lobby/scripts/game/Core/LL_LobbyManager.c` `SetPlayerEngineFaction_S`, remove the `StartSync_S` call and the now unused line store lookup.
- [X] T021 [P] Changelog 1.2.1 (EN, RU): split the side-switch line into side switches (markers), Game Master side changes (markers and lines; the old side's lines stayed), and session resume (lines).
- [X] T022 [US4] Review the full diff: `StartSync_S` callers are `RpcAsk_SideLines` and `Restore_S` only; on a dedicated server nothing subscribes; a listen host's own player gets lines and asks for no markers. Depends on T019, T020.

---

## Dependencies & Execution Order

- T001 needs the current build only and can run any time before T010.
- T002 → T003 → T004 (same file); T005 after T003.
- T006 and T007 are independent of each other and of T002–T004.
- T008 after T004, T006, T007; T009 any time.
- T012 → T013; T014 and T017 in parallel; T015 after T013 and T014; T016 after T015.
- T018 → T019; T020 and T021 in parallel; T022 after T019 and T020.
- T010 after T016, T022 and T009; T011 last.

## Parallel Example

```text
T006 (LL_LobbyPlayerComponent.c comments)  |  T007 (LL_LobbyManager.c comment)  |  T009 (changelogs)
```

## Implementation Strategy

User Story 1 is the whole code change; Stories 2 and 3 follow from it and are confirmed
by review and the quickstart. MVP = T002–T004.
