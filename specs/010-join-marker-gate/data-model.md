# Data Model: Side Markers on Join

The feature adds no stored, saved or replicated value. It changes which markers the
existing join snapshot contains.

## Placed marker (`SCR_MapMarkerBase`, unchanged)

| Field | Use here |
|---|---|
| Faction flags | 0 = belongs to no side (public); anything else = belongs to the flagged side(s) |
| Marker id | server-assigned; the client skips a marker it already holds |

## Who receives a marker

| Marker | Join snapshot | When a slot gives the player a side | Placed later |
|---|---|---|---|
| No faction | every joining player (unchanged) | not sent | broadcast to everyone (unchanged) |
| Side marker | **no longer included** | sent to that player if it is the slot's side (unchanged) | sent to that side's players only (unchanged) |

## Server flag

`m_bLLWritingJoinData` (server-local, never replicated): true only during the manager's
`RplSave`; while true, the static and disabled marker accessors return their copies
without side markers.
