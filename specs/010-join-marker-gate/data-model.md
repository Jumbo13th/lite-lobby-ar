# Data Model: Side Markers on Join

The feature adds no stored, saved or replicated value. It changes which markers the
existing join snapshot contains and adds one request.

## Placed marker (`SCR_MapMarkerBase`, unchanged)

| Field | Use here |
|---|---|
| Faction flags | 0 = belongs to no side (public); anything else = belongs to the flagged side(s) |
| Marker id | server-assigned; the client skips a marker it already holds |

## Who receives a marker

| Marker | Join snapshot | When the player's game asks for its side | Placed later |
|---|---|---|---|
| No faction | every joining player (unchanged) | not sent | broadcast to everyone (unchanged) |
| Side marker | **no longer included** | sent to that player if it is the side the server holds for them (**replaces the send at slot assignment**) | sent to that side's players only (unchanged) |

## Request

`RpcAsk_SideMarkers(int factionIndex)`, client → server, reliable. `factionIndex` is the
side the asking game shows for its player. The server answers only when it equals the
side it holds for that player, with one `RpcDo_OwnerAddMarker` per stored marker of that
side.

## Local values

| Value | Where | Meaning |
|---|---|---|
| `m_bLLWritingJoinData` | server, marker manager | true only during `RplSave`; the static and disabled marker accessors then return their copies without side markers |
| `m_iSideMarkersAsked` | client, local player component | side index last asked for; -1 none, -2 unknown after a purge of another side |
