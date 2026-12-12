---

description: "Task list for Quiet Lobby View"
---

# Tasks: Quiet Lobby View

**Input**: Design documents from `/specs/009-quiet-lobby-view/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, quickstart.md

**Tests**: none requested; there is no automated test harness for game code. Validation
is the quickstart, run by the operator on a dedicated server and then in production.

**Organization**: Tasks are grouped by user story. Paths are relative to the repository
root.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2, US3)

## Phase 1: Setup

No setup: the feature changes one existing file.

---

## Phase 2: Foundational (Baseline)

The constitution asks for measurement before the change (Principle V). The baseline does
not block writing code, but it must be taken with the current build before the new build
is installed anywhere it is measured.

- [ ] T001 Operator: with the current `main` build, run quickstart section 1 on the demo world (`Missions/LobbyDemo.conf`) on a dedicated server with one client, and on a test server running a mission that was heavy in production; record per stage (slot selection, briefing) the average send rate over 90 s and every `[LL_Lobby] Lobby camera placed at` line from the client log.

**Checkpoint**: baseline numbers recorded; if the demo world measures below the quiet
level (about 0.2 Mbit/s), say so in the pull request and rely on the test-server mission
for SC-001 (research R5).

---

## Phase 3: User Story 1 - A waiting player is sent nothing from the mission (Priority: P1) 🎯 MVP

**Goal**: the lobby camera stands out of the server's streaming reach and never moves.

**Independent Test**: quickstart section 1 with the new build: one placement line per
lobby entry at about world minimum − 2,000 m in x and z, no later move, at most
0.2 Mbit/s in slot selection and in briefing.

- [X] T002 [US1] In `Lite Lobby/scripts/game/Spectator/LL_LobbyCamera.c`, rewrite `BuildTransform(out vector transform[4])` to the placement rule in plan Design and data-model.md: `world.GetBoundBox(mins, maxs)`; `x = mins[0] - OUT_OF_REACH_MARGIN`, `z = mins[2] - OUT_OF_REACH_MARGIN`; `y = Math.Max(world.GetSurfaceY(x, z), 0) + WORLD_HEIGHT`; look-at point = centre of the box with `y = Math.Max(world.GetSurfaceY(centreX, centreZ), 0)`; `LL_SpectatorCamera.LookAt(from, to, transform)`; no world → `Math3D.MatrixIdentity4(transform)`, as today. Add `protected static const float OUT_OF_REACH_MARGIN = 2000.0;`, keep `WORLD_HEIGHT = 300.0` (FR-001, FR-003, FR-004, FR-011).
- [X] T003 [US1] In the same file delete the move onto a slot body and everything that only served it: `FindAnySlotEntity`, `Aim`, `RetryAim`, `m_iAimRetries`, `m_bAimedAtUnit`, `AIM_RETRIES`, `AIM_RETRY_MS`, `UNIT_HEIGHT`, `UNIT_DISTANCE`, `WORLD_LOOK_AHEAD`, the unit branch of `BuildTransform`; in `UpdateForState` drop `m_iAimRetries = 0`; in `Show` replace `if (m_Camera) { Aim(); return; }` with `if (m_Camera) return;`, drop the trailing `if (!m_bAimedAtUnit) RetryAim();`, and drop the game-mode state re-read with its comment ("A retry can land after the round started"), since `Show` is now reached only from `UpdateForState`; in `Hide` drop `GetGame().GetCallqueue().Remove(Show);`. Keep the dedicated-server and controlled-entity guards, the spawn, `SetInputEnabled(false)`, `SetCamera`, the Game Master hook, `KeepLobbyKeysAlive` and the `Lobby camera placed at %1` log line unchanged (FR-002, FR-010). Depends on T002.
- [X] T004 [US1] In the same file, comments per constitution VI, one or two lines each: the class comment says the camera stands outside the world because the server sends a player without a body whatever lies within its streaming reach of that player's camera; `OUT_OF_REACH_MARGIN` says it is the game's own limit for the Game Master camera beyond the world box, and that from there every point of the world is beyond the default reach. Remove the comments that described the slot-body aim ("Above a playable character: dry land by definition...", "Slots arrive by replication...", "Re-aim once slots have replicated...", "Pre-placed playables are part of the loaded world..."). Depends on T003.

**Checkpoint**: the file compiles in Workbench; User Story 1 is testable on its own.

---

## Phase 4: User Story 2 - Everything else in the lobby works as before (Priority: P1)

**Goal**: keys, voice, the Game Master editor and GAME start behave as before.

**Independent Test**: quickstart section 2 in the demo world on a dedicated server with
two or three clients.

- [X] T005 [US2] Review the diff of `Lite Lobby/scripts/game/Spectator/LL_LobbyCamera.c` against plan Design "Not changed": `KeepLobbyKeysAlive`, `OnEditorClosed`, `RestoreAfterEditor` and the `Hide` hand-over (`TrySwitchToControlledEntityCamera`, delete) are untouched, and `Lite Lobby/scripts/game/Core/LL_LobbyPlayerComponent.c` has no change (FR-005, FR-006, FR-007, FR-008). Depends on T004.

**Checkpoint**: no behaviour other than the placement differs in the diff.

---

## Phase 5: User Story 3 - The game starts without a mass kick (Priority: P2)

**Goal**: full-server GAME starts on formerly heavy missions lose fewer than 5 % of the
players to stalled-stream kicks.

**Independent Test**: quickstart section 3 on the first game nights after release.

No code tasks: the outcome follows from User Story 1 and is confirmed in production
(T009).

---

## Phase 6: Polish & Cross-Cutting Concerns

- [X] T006 [P] Add the entry under the next Workshop version (heading chosen by the operator; a placeholder heading if none is given) in `docs/src/content/docs/changelog.mdx` and `docs/src/content/docs/ru/changelog.mdx`: one line saying the lobby camera in slot selection and briefing now stands outside the map, beyond its south-west corner, and no longer moves to a slot's unit; no internals and no claim about kicks, which is added to the entry only once T009 confirms it; the Russian line in the community's terms (лобби, слот, брифинг), not a translation of the English sentence.
- [X] T007 Review the whole diff against the constitution: WHY-only comments, no dead code left from the aim, no other addon, server, mission or community named in code, docs or specs, no new replicated value, message, attribute or setting (FR-009). Depends on T005, T006.
- [ ] T008 Operator: compile in Workbench; run quickstart section 1 with the new build (demo world and the test-server mission) and section 2; record the numbers next to the T001 baseline in the pull request.
- [ ] T009 Operator: publish; on the first game nights with 100 or more players on formerly heavy missions, run quickstart section 3 and record the per-player lobby output and the stalled-stream kicks within two minutes of GAME (SC-002, SC-003).

---

## Dependencies & Execution Order

- T001 any time before the new build is measured (T008).
- T002 → T003 → T004 → T005 (same file).
- T006 is independent of T002 to T005.
- T007 after T005 and T006; T008 after T007; T009 last.

## Parallel Example

```text
T006 (changelog pages) alongside T002 to T005 (LL_LobbyCamera.c)
T001 (operator baseline) alongside any coding task
```

## Implementation Strategy

- MVP = User Story 1 (T002 to T004): the whole network effect is in it.
- User Story 2 is a review and a test of the same change; User Story 3 is its production
  confirmation.
- If T009 still shows a wave after quiet lobbies, the next step is a new specification for
  the GAME-start hand-over (spec Assumptions), not more changes here.

## Notes

- One file of code; tasks touching it run in order.
- Never commit or push without the operator's permission for that change.
