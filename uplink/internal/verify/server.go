package verify

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The caps bound what anything on the host holding a local secret can make the program
// send; the game server itself sends one check at a time and never reaches them.
const (
	maxInFlight   = 8
	ratePerSecond = 50
)

const (
	firstRetry = 10 * time.Second
	maxRetry   = 60 * time.Second
)

var identityPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Server answers one game server. A failure, or an answer slower than a quarter of the
// deadline, sends remembered players to memory, because the game queues its checks one at a time.
type Server struct {
	cfg     ServerConfig
	ep      Config
	up      *Upstream
	mem     *Memory
	log     *slog.Logger
	version string
	jitter  func() float64

	mu        sync.Mutex
	live      bool
	retry     time.Duration
	nextCheck time.Time
	inFlight  int
	tokens    float64
	refilled  time.Time
	reported  Counts
	logged    Counts
	lastTS    int64
}

// NewServer takes the endpoints from cfg. A development version is reported as v0.0.0,
// because the website accepts only v<n>.<n>.<n>.
func NewServer(cfg Config, sc ServerConfig, up *Upstream, mem *Memory, version string, log *slog.Logger) *Server {
	return &Server{
		cfg:      sc,
		ep:       cfg,
		up:       up,
		mem:      mem,
		log:      log,
		version:  reportVersion(version),
		jitter:   rand.Float64,
		live:     true,
		tokens:   ratePerSecond,
		refilled: up.clock(),
	}
}

// ServeHTTP never forwards anything from the incoming request but the checked identity, so
// the local secret never leaves the host.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, `{"error":"method_not_allowed"}`)
		return
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		writeJSON(w, http.StatusBadRequest, `{"error":"bad_request"}`)
		return
	}
	var endpoint string
	switch r.URL.Path {
	case "/" + s.ep.PlayerEndpoint:
		endpoint = s.ep.PlayerEndpoint
	case "/" + s.ep.UnitsEndpoint:
		endpoint = s.ep.UnitsEndpoint
	case "/" + s.ep.SeasonEndpoint:
		endpoint = s.ep.SeasonEndpoint
	default:
		writeJSON(w, http.StatusNotFound, `{"error":"not_found"}`)
		return
	}
	q, _ := url.ParseQuery(r.URL.RawQuery)
	if secret := q["secret"]; len(secret) != 1 || subtle.ConstantTimeCompare([]byte(secret[0]), []byte(s.cfg.LocalSecret)) != 1 {
		s.count(func(c *Counts) { c.LocalRefused++ })
		writeJSON(w, http.StatusUnauthorized, `{"error":"unauthorized"}`)
		return
	}
	if endpoint != s.ep.PlayerEndpoint {
		s.list(w, endpoint)
		return
	}
	ids := q["arma_id"]
	if len(ids) != 1 || !identityPattern.MatchString(ids[0]) {
		writeJSON(w, http.StatusBadRequest, `{"error":"arma_id_required"}`)
		return
	}
	s.player(w, strings.ToLower(ids[0]))
}

func (s *Server) player(w http.ResponseWriter, id string) {
	if !s.isLive() {
		if r, ok := s.mem.Get(id); ok {
			s.count(func(c *Counts) { c.FromMemory++ })
			writeJSON(w, http.StatusOK, string(r.Served()))
			return
		}
	}
	if !s.take() {
		s.fromMemory(w, id)
		return
	}
	a, kind, slow := s.ask(context.Background(), s.ep.PlayerEndpoint, "arma_id="+id, playerLimit)
	s.release()
	switch {
	case kind != "":
	case a.Status == http.StatusOK:
		if r, ok := ParsePlayer(a.Body, id); ok {
			s.mem.Remember(id, r)
			s.usedSlow(slow)
			pass(w, a)
			return
		}
		kind = KindInvalid
	case IsOwnNotFound(a.Status, a.ContentType, a.Body):
		s.mem.Forget(id)
		s.usedSlow(slow)
		pass(w, a)
		return
	case IsOwnRefusal(a.Status, a.ContentType, a.Body):
		kind = KindRefused
	default:
		kind = KindStatus
	}
	s.fail(kind)
	s.fromMemory(w, id)
}

func (s *Server) list(w http.ResponseWriter, endpoint string) {
	if s.isLive() && s.take() {
		a, kind, slow := s.ask(context.Background(), endpoint, "", listLimit)
		s.release()
		switch {
		case kind != "":
		case a.Status == http.StatusOK && json.Valid(a.Body):
			// The game sends lists through the same one-at-a-time queue as its checks.
			s.usedSlow(slow)
			pass(w, a)
			return
		case a.Status == http.StatusOK:
			kind = KindInvalid
		case IsOwnRefusal(a.Status, a.ContentType, a.Body):
			kind = KindRefused
		default:
			kind = KindStatus
		}
		s.fail(kind)
	}
	s.count(func(c *Counts) { c.Unavailable++ })
	writeJSON(w, http.StatusServiceUnavailable, `{"error":"unavailable"}`)
}

func (s *Server) fromMemory(w http.ResponseWriter, id string) {
	if r, ok := s.mem.Get(id); ok {
		s.count(func(c *Counts) { c.FromMemory++ })
		writeJSON(w, http.StatusOK, string(r.Served()))
		return
	}
	s.count(func(c *Counts) { c.Unavailable++ })
	writeJSON(w, http.StatusServiceUnavailable, `{"error":"unavailable"}`)
}

func (s *Server) ask(parent context.Context, endpoint, query string, limit int64) (Answer, Kind, bool) {
	return s.send(parent, http.MethodGet, endpoint, query, nil, s.up.Now().Unix(), limit)
}

func (s *Server) send(parent context.Context, method, endpoint, query string, body []byte, ts, limit int64) (Answer, Kind, bool) {
	deadline := time.Duration(s.cfg.DeadlineSeconds) * time.Second
	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	start := time.Now()
	a, kind := s.up.do(s.up.newRequest(ctx, s.cfg, method, endpoint, query, body, ts), limit)
	return a, kind, time.Since(start) > deadline/4
}

func (s *Server) usedSlow(slow bool) {
	if slow {
		s.fail(KindTimeout)
	}
}

func (s *Server) isLive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live
}

func (s *Server) take() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.up.clock()
	s.tokens = min(ratePerSecond, s.tokens+now.Sub(s.refilled).Seconds()*ratePerSecond)
	s.refilled = now
	if s.inFlight >= maxInFlight || s.tokens < 1 {
		s.add(func(c *Counts) { c.Failures.Capped++ })
		return false
	}
	s.inFlight++
	s.tokens--
	return true
}

func (s *Server) release() {
	s.mu.Lock()
	s.inFlight--
	s.mu.Unlock()
}

func (s *Server) fail(kind Kind) {
	s.mu.Lock()
	s.add(func(c *Counts) { c.Failures.add(kind) })
	switched := s.live
	if s.live {
		s.live = false
		s.retry = firstRetry
		s.nextCheck = s.up.clock().Add(s.jittered(firstRetry))
	}
	s.mu.Unlock()
	if switched {
		s.log.Warn("answering from memory", "server", s.cfg.Name, "kind", string(kind))
	}
}

func (s *Server) toLive() {
	s.mu.Lock()
	switched := !s.live
	s.live = true
	s.mu.Unlock()
	if switched {
		s.log.Info("website answering", "server", s.cfg.Name)
	}
}

// Run sends the background checks while answering from memory, a report every 30 seconds and
// a count line every minute until ctx ends. Counts stay until a report of them is accepted.
func (s *Server) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	nextReport := s.up.clock().Add(reportEvery)
	nextLog := s.up.clock().Add(logEvery)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := s.up.clock()
		if s.checkDue(now) {
			s.check(ctx)
		}
		if !now.Before(nextReport) {
			s.report(ctx)
			nextReport = now.Add(reportEvery)
		}
		if !now.Before(nextLog) {
			s.logCounts()
			nextLog = now.Add(logEvery)
		}
	}
}

func (s *Server) checkDue(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.live && !now.Before(s.nextCheck)
}

func (s *Server) check(ctx context.Context) {
	a, kind, slow := s.ask(ctx, s.ep.PlayerEndpoint, "", playerLimit)
	switch {
	case kind != "":
	case IsReachable(a.Status, a.Body) && !slow:
		s.toLive()
		return
	case IsReachable(a.Status, a.Body):
		kind = KindTimeout
	case IsOwnRefusal(a.Status, a.ContentType, a.Body):
		kind = KindRefused
	default:
		kind = KindStatus
	}
	s.mu.Lock()
	s.add(func(c *Counts) { c.Failures.add(kind) })
	s.retry = min(2*s.retry, maxRetry)
	s.nextCheck = s.up.clock().Add(s.jittered(s.retry))
	s.mu.Unlock()
}

func (s *Server) jittered(d time.Duration) time.Duration {
	return time.Duration(float64(d) * (0.8 + 0.4*s.jitter()))
}

func (s *Server) count(f func(*Counts)) {
	s.mu.Lock()
	s.add(f)
	s.mu.Unlock()
}

func (s *Server) add(f func(*Counts)) {
	f(&s.reported)
	f(&s.logged)
}

func pass(w http.ResponseWriter, a Answer) {
	ct := a.ContentType
	if ct == "" {
		ct = "application/json"
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(a.Status)
	w.Write(a.Body)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}
