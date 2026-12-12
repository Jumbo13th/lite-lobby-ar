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

**Decision**: Yes for the lobby. No new delivery path is needed.

**Rationale**:

- In Lite Lobby a side is set only by `LL_LobbyManager.SetPlayerEngineFaction_S`, called
  from `TakeSlot_S` (which also serves `ReconnectPlayer`), `ClaimResumedSlot_S` (session
  resume) and `LeaveSlot_S` (side cleared). Whenever it sets a side that differs from the
  current one, it calls `LL_LobbyPlayerComponent.SyncFactionMarkers_S`, which sends every
  stored marker of that side, the disabled list and restored markers included
  (`LL_GetStaticMarkersOfFaction`).
- A reconnecting or joining player's controller is new and has no side, so the slot
  assignment always counts as a change and always sends.
- A marker sent this way carries the same fields as the snapshot entry, the timestamp
  for the age display included (`SCR_MapMarkerBase.Extract`).
- Today a reconnecting player receives their own side's markers twice: in the snapshot
  and again from `SyncFactionMarkers_S`. After the change, once.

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
- Map lines (`LL_MapLineStore`): sent from the server to the author's side only.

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
