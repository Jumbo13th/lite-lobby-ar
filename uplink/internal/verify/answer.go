package verify

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"
)

// Remembered keeps only the fields the game server reads, so no account identifier is ever
// stored on a game host.
type Remembered struct {
	Callsign   string    `json:"callsign"`
	Unit       *Unit     `json:"unit"`
	ActiveBans []Ban     `json:"active_bans"`
	Badges     []string  `json:"badges"`
	Received   time.Time `json:"received"`
}

type Unit struct {
	Name string `json:"name"`
	Tag  string `json:"tag"`
}

// Ban keeps ExpiresAt as written and never reads it: a remembered ban applies even after that
// time, and a new format on the website cannot turn a live ban into an invalid answer.
type Ban struct {
	Type      string  `json:"type"`
	Reason    string  `json:"reason"`
	ExpiresAt *string `json:"expires_at"`
}

// ParsePlayer accepts a player answer only in the contract's shape and for the requested
// identity, so an edge page or another player's answer is never passed on or remembered.
func ParsePlayer(body []byte, identity string) (Remembered, bool) {
	obj, ok := object(body)
	if !ok {
		return Remembered{}, false
	}
	var r Remembered
	var armaID string
	if !str(obj["callsign"], &r.Callsign) || !str(obj["arma_id"], &armaID) || !strings.EqualFold(armaID, identity) {
		return Remembered{}, false
	}
	if raw := obj["unit"]; !isNull(raw) {
		u, ok := object(raw)
		if !ok {
			return Remembered{}, false
		}
		r.Unit = &Unit{}
		if !str(u["name"], &r.Unit.Name) || !str(u["tag"], &r.Unit.Tag) {
			return Remembered{}, false
		}
	}
	bans, ok := array(obj["active_bans"])
	if !ok {
		return Remembered{}, false
	}
	r.ActiveBans = []Ban{}
	for _, raw := range bans {
		b, ok := parseBan(raw)
		if !ok {
			return Remembered{}, false
		}
		r.ActiveBans = append(r.ActiveBans, b)
	}
	badges, ok := array(obj["badges"])
	if !ok {
		return Remembered{}, false
	}
	r.Badges = []string{}
	for _, raw := range badges {
		var s string
		if !str(raw, &s) {
			return Remembered{}, false
		}
		r.Badges = append(r.Badges, s)
	}
	return r, true
}

func parseBan(raw json.RawMessage) (Ban, bool) {
	obj, ok := object(raw)
	if !ok {
		return Ban{}, false
	}
	var b Ban
	if !str(obj["type"], &b.Type) || !str(obj["reason"], &b.Reason) {
		return Ban{}, false
	}
	if raw := obj["expires_at"]; !isNull(raw) {
		var at string
		if !str(raw, &at) {
			return Ban{}, false
		}
		b.ExpiresAt = &at
	}
	return b, true
}

type servedPlayer struct {
	Callsign   string      `json:"callsign"`
	SteamID    string      `json:"steam_id"`
	DiscordID  *string     `json:"discord_id"`
	ArmaID     string      `json:"arma_id"`
	Badges     []string    `json:"badges"`
	Unit       *servedUnit `json:"unit"`
	ActiveBans []Ban       `json:"active_bans"`
}

type servedUnit struct {
	Name string `json:"name"`
	Tag  string `json:"tag"`
	Role string `json:"role"`
}

// Served is the remembered answer in the website's shape, with every field the host does
// not keep left empty.
func (r Remembered) Served() []byte {
	p := servedPlayer{
		Callsign:   r.Callsign,
		Badges:     r.Badges,
		ActiveBans: r.ActiveBans,
	}
	if p.Badges == nil {
		p.Badges = []string{}
	}
	if p.ActiveBans == nil {
		p.ActiveBans = []Ban{}
	}
	if r.Unit != nil {
		p.Unit = &servedUnit{Name: r.Unit.Name, Tag: r.Unit.Tag}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(p)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// IsOwnNotFound tells the website's "not registered" from a 404 an edge or proxy made.
func IsOwnNotFound(status int, contentType string, body []byte) bool {
	return status == http.StatusNotFound && isJSON(contentType) && ownError(body, "not_found")
}

// IsOwnRefusal tells the website's refusal of this server's signature or time from a 401
// that something in front of it made.
func IsOwnRefusal(status int, contentType string, body []byte) bool {
	return status == http.StatusUnauthorized && isJSON(contentType) && ownError(body, "unauthorized")
}

// IsReachable is the website's answer to a signed player check without an identity: it
// proves both the route and the key.
func IsReachable(status int, body []byte) bool {
	return status == http.StatusBadRequest && ownError(body, "arma_id_required")
}

func ownError(body []byte, code string) bool {
	obj, ok := object(body)
	if !ok || len(obj) != 1 {
		return false
	}
	var got string
	return str(obj["error"], &got) && got == code
}

func isJSON(contentType string) bool {
	media, _, err := mime.ParseMediaType(contentType)
	return err == nil && media == "application/json"
}

func object(raw []byte) (map[string]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return nil, false
	}
	return obj, true
}

func array(raw []byte) ([]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	return items, true
}

func str(raw []byte, dst *string) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

func isNull(raw []byte) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
