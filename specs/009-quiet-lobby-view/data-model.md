# Data Model: Quiet Lobby View

The feature stores, saves and replicates nothing. Its one value is computed on each client.

## Lobby view placement

| Field | Value |
|---|---|
| Position x | world bounding box minimum x − 2,000 m |
| Position z | world bounding box minimum z − 2,000 m |
| Position y | higher of the surface height at (x, z) and 0, plus 300 m |
| Direction | toward the middle of the world bounding box, at its surface height |

- Computed once when the lobby camera is created (slot selection or briefing, on a
  client); never recomputed while the camera exists.
- Depends only on the loaded world, so every client in a mission computes the same
  placement.
- Never sent over the network; no `RplComponent` on the camera.

## Log line

Written once per placement on the client:

```text
[LL_Lobby] Lobby camera placed at <x, y, z>
```

The format is unchanged from today. What changes is that the logged position is now final:
no later move follows it.
