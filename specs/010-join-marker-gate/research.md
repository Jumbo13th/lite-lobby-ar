# Research: Side Markers on Join

All references are to the official scripts at game version 1.9.0.42 (unchanged in
1.9.0.47 for every file below) and to the official replication documentation.

## R1. How placed markers reach a joining player

**Decision**: The join snapshot of `SCR_MapMarkerManagerComponent` is the leak; it is the
only path that delivers side markers to a player without a side.

**Rationale**:

- `RplSave` (`SCR_MapMarkerManagerComponent.c:767`) writes every marker of
  `GetStaticMarkers()` plus `GetDisabledMarkers()` with an id, faction flags included.
- `RplLoad` (`:828-877`) inserts every entry into `m_aStaticMarkers` with no faction test.
  It never calls `OnAddSynchedMarker`, so neither vanilla's receipt filter (`:548-560`)
  nor Lite Lobby's client-side drop sees these markers.
- Other sides' markers leave the client only in `OnPlayerFactionChanged` (`:920`), through
  `RemoveMarkersOfOtherFactions` (`:904`), registered for the local controller in
  `SCR_PlayerController.OnOwnershipChanged` (`SCR_PlayerController.c:102`). A player whose
  side never changes keeps them.
- Live adds are already gated per player on the server
  (`LL_M_SCR_MapMarkerManagerComponent.OnAskAddStaticMarker`).

**Alternatives considered**: none; the other map content was checked in R4.

## R2. Can the join snapshot be tailored per player?

**Decision**: No. The snapshot carries only markers with no faction; side markers go to
each player separately when their slot gives them a side.

**Rationale**: `RplSave(ScriptBitWriter writer)` receives no recipient. The official
documentation describes it as "the method called on the authority's side to write custom
synchronisation data", read back by `RplLoad` "on the streamed entity"; nothing in it
identifies the connection. Faction-scoped data therefore cannot be in it (constitution,
Principle V: "Faction-scoped data is filtered on the server before it is sent").

**Alternatives considered**:

- Drop other sides' markers in a modded `RplLoad` on the client: the data still reaches
  every machine, which is the leak the August change removed for live markers.
- Drop the data and keep vanilla's snapshot, relying on the later purge: that is today's
  behaviour, the reported bug.

## R3. How to leave side markers out of the snapshot

**Decision**: Override `RplSave` in the modded manager to set a flag around
`super.RplSave(writer)`, and override `GetStaticMarkers()` and `GetDisabledMarkers()` to
remove markers with faction flags from the copies they return while the flag is set.

**Rationale**:

- Vanilla `RplSave` builds its list only from those two accessors and computes the count
  from the same list it writes (`:771-797`), so a filtered list keeps the count and the
  entries consistent, and vanilla's own write code stays the one that runs.
- Both accessors return a new array (`:48-68`), so filtering never touches the stored
  lists.
- Other callers of the accessors (Lite Lobby's session save `LL_MarkerSerializer`, the
  replay recorder `LL_ReplayMap`, the marker age display `LL_MapMarkersUI`) run outside
  `RplSave` and see the full lists.
- Overriding an inherited `RplSave` and calling super is a vanilla pattern:
  `SCR_ExtendedTask.RplSave` over `SCR_Task.RplSave`, both
  `override protected bool RplSave(ScriptBitWriter writer)`.
- The rule "has faction flags" is the same one the live gate uses
  (`GetMarkerFactionFlags() == 0` is public).

**Alternatives considered**: a full `RplSave` override that writes vanilla's format with
a filter. Rejected: it copies the format that vanilla `RplLoad` reads, so a format change
in a game update would corrupt the snapshot silently.

## R4. Does every way of getting a side deliver that side's markers?

**Decision** (revised after review): No. Delivery moves to a request from the player's
game (R10).

**Rationale**:

- Lite Lobby sets a side in `LL_LobbyManager.SetPlayerEngineFaction_S` (from `TakeSlot_S`,
  which also serves `ReconnectPlayer`, from `ClaimResumedSlot_S` and from `LeaveSlot_S`),
  and that was the only place that sent a side's markers (`SyncFactionMarkers_S`).
- The official scripts set a player's side in other places too, all through
  `SCR_PlayerFactionAffiliationComponent.SetFaction_S`:
  - `SCR_PlacingEditorComponent.UpdatePlayerFactionFromEditableEntity`: a Game Master
    placing a character for a player;
  - `SCR_PlayerFactionAffiliationComponentSerializer.Deserialize`: the save system
    restoring a player's side (in the stock `Configuration/PlayerController.conf`; Lite
    Lobby disables the controller's own serializer but not this one). If it runs before
    the slot claim, `SetPlayerEngineFaction_S` sees no change and returns early;
  - `SCR_PossessSpawnHandlerComponent.OnFinalizeDone_S` (a possession spawn of another
    side's character).
  `SCR_ReconnectComponent.ApplyData` also sets the side, but Lite Lobby's override of
  `HandlePlayerDisconnect` stores no reconnect data, so it never runs.
- A marker sent per player carries the same fields as the snapshot entry, the timestamp
  for the age display included (`SCR_MapMarkerBase.Extract`).
- Before this feature a reconnecting player received their own side's markers twice (in
  the snapshot and again from `SyncFactionMarkers_S`); now once.

**Pre-existing, out of scope**: vanilla `SCR_PlayerFactionAffiliationComponent` still
accepts a faction request from the owning client (`Rpc_RequestFaction_S`, checked only by
`CanRequestFaction_S`: not the same faction, faction not full). Lite Lobby's interface
never sends it, but a modified client could take a side without a slot. Reported to the
operator, not handled here.

## R5. Other map content a player without a side could see

**Decision**: Out of scope; each already hides or withholds side content.

- Squad leader markers: `SCR_MapMarkerSquadLeader.OnCreateMarker` shows nothing without
  a local faction.
- Squad start markers (`LL_SpawnMarkers`) and trackers (`LL_TrackerManager`): drawn only
  for a matching local faction.
- Mission-maker markers (`LL_ManualMarker.IsVisibleFor`): hidden without a faction unless
  shown to every faction.
- Map lines (`LL_MapLineStore`): sent from the server to the author's side only. Their
  delivery after a side change has the gaps of R4 and R8 and is now in scope (R11).

## R6. Frozen icons after a side change

**Decision**: Not part of this feature; recorded.

`RemoveMarkersOfOtherFactions` removes markers from the lists without `OnDelete()`, and the
per-frame `Update` walks only the lists, so on a map that is open during a side change the
removed icons stay drawn and stop following the map until the map closes. After this
change, a reconnecting or joining player no longer has other sides' markers to remove, so
the reported case no longer reaches it; a side switch with a map open still does.

## R7. Testing in the demo world

**Decision**: The demo world is enough for every check except one.

- `worlds/Arland/LobbyDemo.ent` has a US and a USSR group, so two sides can place markers.
- Markers with no faction cannot be placed in the demo world: the marker dialog always
  adds the author's side, and a player without a side cannot place markers
  (`LL_M_SCR_MapMarkerSyncComponent.LL_CanEditSharedMarkers`). SC-003 is checked on a
  mission that has such markers, if one exists, and otherwise by reading the filter: it
  removes only markers whose faction flags are not 0.

## R8. Can a send at connect time be lost?

**Decision**: Treat it as possible. Nothing is sent to a player before their game asks.

**Rationale**:

- The official documentation: "Once streamed in, proxy starts receiving state updates and
  it can send and receive RPCs." Nothing says calls made before that are kept.
- `ClaimResumedSlot_S` runs inside `OnPlayerConnected` (and `OnPlayerAuditSuccess`), so a
  session-resume claim sent the markers while the player's game was still connecting.
  The ordinary reconnect waits only 500 ms.
- Lite Lobby already met this once: connect-time name broadcasts raced a joining
  client's stream-in of the manager, so the roster is now pulled by the client when its
  lobby opens (`LL_LobbyPlayerComponent.AskSyncRoster`).
- Before this feature the join snapshot covered a lost send; after it, nothing does.

## R9. Which "own side" decides whether a received marker is kept?

**Decision**: The faction manager's player list, so the player's game asks when that list
changes for it.

**Rationale**:

- A player's side exists twice on the client, replicated separately: on the controller
  (`SCR_PlayerFactionAffiliationComponent`, raising `OnFactionChanged`, which drives the
  vanilla purge `RemoveMarkersOfOtherFactions`) and in `SCR_FactionManager`'s replicated
  player list (`m_aPlayerFactionInfo`), which `SGetLocalPlayerFaction` reads.
- Vanilla's receipt filter (`OnAddSynchedMarker`, `:548-560`) and Lite Lobby's own drop
  both read `SGetLocalPlayerFaction`. Lite Lobby's trusted add (`LL_AddTrustedMarker`)
  skips only Lite Lobby's drop, then calls vanilla, which discards a marker of any side
  other than the one in the list. A marker arriving before the list shows the new side
  is lost; the server push at slot assignment allowed exactly that.
- On the client the list raises no event of its own; its update calls
  `OnPlayerFactionCountChanged`, which raises `GetOnPlayerFactionCountChanged()` for the
  sides whose count changed. A player's own side change always changes two counts (or
  one, from or to no side).
- The controller-side purge can still land after an answer (the two values arrive in no
  fixed order) and remove the asked side's markers, for example on a leave followed by a
  retake of the same side; the player's game then asks again.

## R10. Delivery on request

**Decision**:

- The player's game keeps the side it last asked for. It compares it with
  `SGetLocalPlayerFaction()` when its controller is ready (`CheckAndOpenLobby`), on
  every `GetOnPlayerFactionCountChanged()` and one frame after its controller's
  `OnFactionChanged`, which forgets the last ask unless the purge kept that side. On a
  difference it records the new side and, if there is one, sends
  `RpcAsk_SideMarkers(factionIndex)`.
- The server answers only when `factionIndex` is the side it holds for that player
  (`SCR_FactionManager.SGetPlayerFaction`), with every stored marker of that side
  (`SyncFactionMarkers_S`). A stale ask is ignored; the newer one follows.
- The push in `SetPlayerEngineFaction_S` is removed. Markers placed later still reach
  each player of the side at once (`OnAskAddStaticMarker`); a copy that is dropped or
  already held is covered by the id check and the next answer.
- No server-side throttle, as for the roster pull (`RpcAsk_SyncRoster`): an honest game
  asks once per side change, and a request only ever returns the asker's own side.
- Listen host: the host's own game holds every marker and never asks.

**Alternatives considered**:

- Push from the server's side-change event (`SCR_FactionManager.GetOnPlayerFactionChanged_S`):
  covers every way of getting a side, but not the connect-time loss (R8) nor the receipt
  race (R9).
- Keep the slot push and add the server event: same gaps, two sends per slot change.

## R11. Map lines

**Decision**: Delivered on request like markers, through the line store's existing paced
sync.

**Rationale**:

- `LL_MapLineStore.StartSync_S` (reset, then the side's lines, at most 10 per player and
  100 per 250 ms tick) is started only from `SetPlayerEngineFaction_S` and from
  `Restore_S`. A side set by the official scripts (R4) starts nothing: a player moved by
  a Game Master keeps the old side's lines in their cache and never gets the new side's;
  after a session resume, the save system can set the side first, so the lobby's call
  returns early.
- The resume claim starts the sync inside `OnPlayerConnected`; the first tick sends
  within 250 ms, possibly before the player's game has the controller (R8). The store then
  records the side as synced and never sends again.
- The client keeps every line it receives (`LL_MapLineCache`) with no side check, so the
  receipt race of R9 does not apply to lines.

**Design**:

- The player's game asks `RpcAsk_SideLines(factionIndex)` with the side from its player
  list whenever that side changes, to none included (the answer clears the cache), and
  once when its controller is ready.
- The server answers only when `factionIndex` is the side it holds for the player (-1 for
  none), with `StartSync_S(playerId, faction, true)`: forced, because a sync the player
  never received may be recorded as done.
- The `StartSync_S` call in `SetPlayerEngineFaction_S` is removed: with it a slot take
  would sync twice, and at a session resume every player would get their side's lines
  twice in the same seconds.
- Listen host: a Server-receiver RPC never runs on the server that sends it (see
  `LL_M_SCR_MapMarkerSyncComponent.ClearOwnedMarkers`), so the host's own game calls the
  handler directly; the store's sends to the host already apply locally.

**Alternatives considered**: keeping the slot push and adding the request: two syncs per
slot change, and two per player in the same seconds at a session resume.
