// Package verify answers the game server's player checks, units list and season standings
// on 127.0.0.1, and forwards them to the website signed with ll-verify/1, so the website
// secret never travels in an address. Answers are remembered so registered players still
// get in when the website cannot be reached in time.
//
// Every request to the website carries four headers:
//
//	X-LL-Server          the game server's name: 1 to 64 of a-z, 0-9 and -
//	X-LL-Timestamp       Unix seconds: the host clock plus the offset measured from the
//	                     website's Date header
//	X-LL-Content-SHA256  lowercase hex SHA-256 of the body, of the empty string for none
//	X-LL-Signature       lowercase hex HMAC-SHA256, keyed with that server's key, of
//	                     ll-verify/1 LF server LF method LF path?query LF timestamp LF
//	                     content hash (no final LF)
//
// The signed path is the one sent, from the root of the website's host, with its query
// exactly as sent and no ? when there is none. From the headers alone the website checks,
// in order: that any X-LL- header makes the request judged by these headers only, that all
// four are well formed, that the server is known (an unknown one is still hashed with a
// dummy key), that the timestamp is within 300 seconds, and the signature in constant time;
// each failure is 401 {"error":"unauthorized"}. Only then must a POST carry a
// Content-Length of at most 1,024, or it is 413. A body whose hash differs is 400.
//
//	GET  /api/gameserver/player?arma_id={id}  200 player answer, 404 {"error":"not_found"}
//	GET  /api/gameserver/player               400 {"error":"arma_id_required"}: reachable
//	GET  /api/gameserver/units                200 JSON, passed through, never remembered
//	GET  /api/gameserver/season               200 JSON, passed through, never remembered
//	POST /api/gameserver/report               204 accepted; 400, 401, 409, 413, 429 not
//
// A player answer is valid when it is a JSON object with a string callsign, an arma_id equal
// to the requested identity ignoring letter case, a unit that is null or has string name and
// tag, active_bans as objects with string type and reason and expires_at as a string
// (kept as written, never interpreted) or null, and badges as strings. Anything else from the
// website (another 401 or 404, any 3xx, 403, 429 or 5xx, an invalid 200, a timeout, a
// failed connection) is treated as unreachable, and so is a valid answer slower than a
// quarter of the deadline, though that answer is still used. Remembered players are then
// answered from memory until a reachability check or a report is answered within a quarter
// of the deadline; other players are still checked live and get 503 only if that check fails.
//
// A report is sent every 30 seconds per game server, with counts since the last accepted
// one:
//
//	{"version":"v1.2.3","fromMemory":0,"unavailable":0,"localRefused":0,
//	 "failures":{"connect":0,"timeout":0,"status":0,"invalid":0,"refused":0,"capped":0}}
//
// The full reference, with test vectors, is
// specs/008-verification-proxy/contracts/verification-protocol.md.
package verify
