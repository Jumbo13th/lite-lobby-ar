// Package verifytest is the website side of ll-verify/1 for tests. It checks signatures with
// its own code, so tests check the program against the contract rather than against itself.
package verifytest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	PlayerPath = "/api/gameserver/player"
	UnitsPath  = "/api/gameserver/units"
	SeasonPath = "/api/gameserver/season"
	ReportPath = "/api/gameserver/report"
)

const (
	window        = 300
	maxReport     = 1024
	reportSpacing = 10 * time.Second
	dummyKey      = "unknown-server-key-0123456789abcdef"
)

var (
	namePattern     = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	hexPattern      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	identityPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	versionPattern  = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
)

// Request is what the site saw of one request; Auth is "ok" or why it was refused.
type Request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Auth   string
}

type Player struct {
	Callsign string
	Tag      string
}

// Site answers like the website the contract describes. Its switches can be changed while
// it serves.
type Site struct {
	// OnRequest, when set before serving, sees every request after it is judged.
	OnRequest func(Request)
	// OnReport, when set before serving, sees every accepted report.
	OnReport func(server, body string)

	now func() time.Time

	mu           sync.Mutex
	keys         map[string]string
	players      map[string]Player
	banned       map[string]string
	unknown      map[string]bool
	delay        time.Duration
	refuse       bool
	down         bool
	requests     []Request
	reports      map[string][]string
	lastTS       map[string]int64
	lastAccepted map[string]time.Time
}

// NewSite takes the key of every server name it accepts; now is its own clock, which tests
// shift to prove the program corrects its time from the Date header.
func NewSite(keys map[string]string, now func() time.Time) *Site {
	if now == nil {
		now = time.Now
	}
	return &Site{
		now:          now,
		keys:         maps.Clone(keys),
		players:      map[string]Player{},
		banned:       map[string]string{},
		unknown:      map[string]bool{},
		reports:      map[string][]string{},
		lastTS:       map[string]int64{},
		lastAccepted: map[string]time.Time{},
	}
}

func (s *Site) with(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *Site) SetKey(server, key string) { s.with(func() { s.keys[server] = key }) }

func (s *Site) AddPlayer(identity string, p Player) {
	s.with(func() { s.players[strings.ToLower(identity)] = p })
}

func (s *Site) Ban(identity, reason string) {
	s.with(func() { s.banned[strings.ToLower(identity)] = reason })
}

func (s *Site) Unban(identity string) { s.with(func() { delete(s.banned, strings.ToLower(identity)) }) }

// SetUnknown makes a registered identity answer "not registered".
func (s *Site) SetUnknown(identity string, unknown bool) {
	s.with(func() { s.unknown[strings.ToLower(identity)] = unknown })
}

func (s *Site) SetDelay(d time.Duration) { s.with(func() { s.delay = d }) }

// SetRefuse refuses every signature, as when the site does not hold the server's key.
func (s *Site) SetRefuse(refuse bool) { s.with(func() { s.refuse = refuse }) }

// SetDown drops every connection without an answer.
func (s *Site) SetDown(down bool) { s.with(func() { s.down = down }) }

func (s *Site) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Reports are the accepted report bodies of one server, oldest first.
func (s *Site) Reports(server string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reports[server])
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var down bool
	var delay time.Duration
	s.with(func() { down, delay = s.down, s.delay })
	if down {
		panic(http.ErrAbortHandler)
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Date", s.now().UTC().Format(http.TimeFormat))
	w.Header().Set("Cache-Control", "private, no-store")

	server := r.Header.Get("X-LL-Server")
	ts, _ := strconv.ParseInt(r.Header.Get("X-LL-Timestamp"), 10, 64)
	status, auth := s.authenticate(r)
	req := Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Auth: auth}
	s.with(func() { s.requests = append(s.requests, req) })
	if s.OnRequest != nil {
		s.OnRequest(req)
	}
	switch status {
	case http.StatusUnauthorized:
		writeJSON(w, status, `{"error":"unauthorized"}`)
		return
	case http.StatusRequestEntityTooLarge:
		writeJSON(w, status, `{"error":"too_large"}`)
		return
	}

	var body []byte
	if r.Method == http.MethodPost {
		body, _ = io.ReadAll(io.LimitReader(r.Body, maxReport+1))
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != r.Header.Get("X-LL-Content-SHA256") {
			writeJSON(w, http.StatusBadRequest, `{"error":"bad_request"}`)
			return
		}
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == PlayerPath:
		s.player(w, r)
	case r.Method == http.MethodGet && r.URL.Path == UnitsPath:
		s.units(w)
	case r.Method == http.MethodGet && r.URL.Path == SeasonPath:
		writeJSON(w, http.StatusOK, `{"season":{"name":"Test season"},"standings":[]}`)
	case r.Method == http.MethodPost && r.URL.Path == ReportPath:
		s.report(w, server, ts, body)
	default:
		writeJSON(w, http.StatusNotFound, `{"error":"not_found"}`)
	}
}

func (s *Site) authenticate(r *http.Request) (int, string) {
	server := r.Header.Get("X-LL-Server")
	tsText := r.Header.Get("X-LL-Timestamp")
	hash := r.Header.Get("X-LL-Content-SHA256")
	sig := r.Header.Get("X-LL-Signature")
	if server == "" && tsText == "" && hash == "" && sig == "" {
		return http.StatusUnauthorized, "no signature headers"
	}
	ts, err := strconv.ParseInt(tsText, 10, 64)
	if !namePattern.MatchString(server) || err != nil || !hexPattern.MatchString(hash) || !hexPattern.MatchString(sig) {
		return http.StatusUnauthorized, "malformed headers"
	}
	var key string
	var known, refuse bool
	s.with(func() { key, known = s.keys[server]; refuse = s.refuse })
	if !known {
		key = dummyKey
	}
	if d := s.now().Unix() - ts; d > window || d < -window {
		return http.StatusUnauthorized, "timestamp outside the window"
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(strings.Join([]string{"ll-verify/1", server, r.Method, r.RequestURI, tsText, hash}, "\n")))
	want := hex.EncodeToString(mac.Sum(nil))
	switch {
	case !known:
		return http.StatusUnauthorized, "unknown server"
	case !hmac.Equal([]byte(want), []byte(sig)):
		return http.StatusUnauthorized, "signature"
	case refuse:
		return http.StatusUnauthorized, "refused"
	case r.Method == http.MethodPost && (r.ContentLength < 0 || r.ContentLength > maxReport):
		return http.StatusRequestEntityTooLarge, "length"
	}
	return http.StatusOK, "ok"
}

type answerUnit struct {
	Name string `json:"name"`
	Tag  string `json:"tag"`
	Role string `json:"role"`
}

type answerBan struct {
	Type      string  `json:"type"`
	Reason    string  `json:"reason"`
	ExpiresAt *string `json:"expires_at"`
}

type answer struct {
	Callsign   string      `json:"callsign"`
	SteamID    string      `json:"steam_id"`
	DiscordID  *string     `json:"discord_id"`
	ArmaID     string      `json:"arma_id"`
	Badges     []string    `json:"badges"`
	Unit       *answerUnit `json:"unit"`
	ActiveBans []answerBan `json:"active_bans"`
}

func (s *Site) player(w http.ResponseWriter, r *http.Request) {
	ids := r.URL.Query()["arma_id"]
	if len(ids) != 1 || !identityPattern.MatchString(strings.ToLower(ids[0])) {
		writeJSON(w, http.StatusBadRequest, `{"error":"arma_id_required"}`)
		return
	}
	id := strings.ToLower(ids[0])
	var p Player
	var registered, unknown bool
	var reason string
	var banned bool
	s.with(func() {
		p, registered = s.players[id]
		unknown = s.unknown[id]
		reason, banned = s.banned[id]
	})
	if !registered || unknown {
		writeJSON(w, http.StatusNotFound, `{"error":"not_found"}`)
		return
	}
	discord := "000000000000000000"
	a := answer{
		Callsign:   p.Callsign,
		SteamID:    "00000000000000000",
		DiscordID:  &discord,
		ArmaID:     ids[0],
		Badges:     []string{},
		ActiveBans: []answerBan{},
	}
	if p.Tag != "" {
		a.Unit = &answerUnit{Name: "Unit " + p.Tag, Tag: p.Tag, Role: "member"}
	}
	if banned {
		a.ActiveBans = append(a.ActiveBans, answerBan{Type: "permanent", Reason: reason})
	}
	data, _ := json.Marshal(a)
	writeJSON(w, http.StatusOK, string(data))
}

func (s *Site) units(w http.ResponseWriter) {
	type unit struct {
		Name string `json:"name"`
		Tag  string `json:"tag"`
	}
	units := []unit{}
	s.with(func() {
		tags := map[string]bool{}
		for _, p := range s.players {
			if p.Tag != "" && !tags[p.Tag] {
				tags[p.Tag] = true
				units = append(units, unit{Name: "Unit " + p.Tag, Tag: p.Tag})
			}
		}
	})
	slices.SortFunc(units, func(a, b unit) int { return strings.Compare(a.Tag, b.Tag) })
	data, _ := json.Marshal(map[string]any{"units": units})
	writeJSON(w, http.StatusOK, string(data))
}

type report struct {
	Version      *string `json:"version"`
	FromMemory   *int64  `json:"fromMemory"`
	Unavailable  *int64  `json:"unavailable"`
	LocalRefused *int64  `json:"localRefused"`
	Failures     *struct {
		Connect *int64 `json:"connect"`
		Timeout *int64 `json:"timeout"`
		Status  *int64 `json:"status"`
		Invalid *int64 `json:"invalid"`
		Refused *int64 `json:"refused"`
		Capped  *int64 `json:"capped"`
	} `json:"failures"`
}

func (rep report) valid() bool {
	if rep.Version == nil || !versionPattern.MatchString(*rep.Version) || rep.Failures == nil {
		return false
	}
	f := rep.Failures
	for _, n := range []*int64{rep.FromMemory, rep.Unavailable, rep.LocalRefused, f.Connect, f.Timeout, f.Status, f.Invalid, f.Refused, f.Capped} {
		if n == nil || *n < 0 {
			return false
		}
	}
	return true
}

func (s *Site) report(w http.ResponseWriter, server string, ts int64, body []byte) {
	var rep report
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if dec.Decode(&rep) != nil || !rep.valid() {
		writeJSON(w, http.StatusBadRequest, `{"error":"bad_request"}`)
		return
	}
	if _, err := dec.Token(); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, `{"error":"bad_request"}`)
		return
	}
	s.mu.Lock()
	switch last, ok := s.lastAccepted[server]; {
	case ts <= s.lastTS[server]:
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, `{"error":"stale"}`)
		return
	case ok && s.now().Sub(last) < reportSpacing:
		s.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, `{"error":"too_many"}`)
		return
	}
	s.lastTS[server] = ts
	s.lastAccepted[server] = s.now()
	s.reports[server] = append(s.reports[server], string(body))
	s.mu.Unlock()
	if s.OnReport != nil {
		s.OnReport(server, string(body))
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}
