package verify

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify/verifytest"
)

const (
	knownID   = "6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"
	unknownID = "00000000-0000-4000-8000-000000000000"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fixture struct {
	t       *testing.T
	clock   *fakeClock
	site    *verifytest.Site
	website *httptest.Server
	mem     *Memory
	logs    *syncBuffer
	servers []*Server
}

var testServers = []ServerConfig{
	{Name: "server-1", Port: 18101, LocalSecret: testSecretA, Key: testKeyA, DeadlineSeconds: 1},
	{Name: "server-2", Port: 18102, LocalSecret: testSecretB, Key: testKeyB, DeadlineSeconds: 1},
}

func newFixture(t *testing.T) *fixture {
	return newFixtureWith(t, nil)
}

func newFixtureWith(t *testing.T, wrap func(http.Handler) http.Handler) *fixture {
	t.Helper()
	clock := newFakeClock()
	site := verifytest.NewSite(map[string]string{"server-1": testKeyA, "server-2": testKeyB}, clock.Now)
	site.AddPlayer(knownID, verifytest.Player{Callsign: "Placeholder", Tag: "TU"})
	var h http.Handler = site
	if wrap != nil {
		h = wrap(site)
	}
	website := httptest.NewTLSServer(h)
	t.Cleanup(website.Close)
	return newFixtureAt(t, clock, site, website, website.URL, newTransport(rootsOf(website)))
}

func newFixtureAt(t *testing.T, clock *fakeClock, site *verifytest.Site, website *httptest.Server, url string, transport http.RoundTripper) *fixture {
	t.Helper()
	mem, _, err := LoadMemory(t.TempDir(), clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, clock: clock, site: site, website: website, mem: mem, logs: &syncBuffer{}}
	cfg := Config{
		Website:        url,
		PlayerEndpoint: "api/gameserver/player",
		UnitsEndpoint:  "api/gameserver/units",
		SeasonEndpoint: "api/gameserver/season",
		ReportEndpoint: "api/gameserver/report",
		Servers:        testServers,
	}
	up := NewUpstream(url, transport, clock.Now)
	log := slog.New(slog.NewTextHandler(f.logs, nil))
	for _, sc := range testServers {
		s := NewServer(cfg, sc, up, mem, "v1.2.3", log)
		s.jitter = func() float64 { return 0.5 }
		f.servers = append(f.servers, s)
	}
	return f
}

func (f *fixture) get(s *Server, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18101"+target, nil))
	return w
}

func (f *fixture) check(s *Server, id string) *httptest.ResponseRecorder {
	return f.get(s, "/api/gameserver/player?arma_id="+id+"&secret="+s.cfg.LocalSecret)
}

func (f *fixture) live(s *Server) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live
}

func (f *fixture) counts(s *Server) Counts {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reported
}

func (f *fixture) playerRequests() int {
	n := 0
	for _, r := range f.site.Requests() {
		if r.Path == verifytest.PlayerPath && r.Query != "" {
			n++
		}
	}
	return n
}

func expect(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || w.Body.String() != body {
		t.Fatalf("answer %d %s, want %d %s", w.Code, w.Body.String(), status, body)
	}
}

const servedKnown = `{"callsign":"Placeholder","steam_id":"","discord_id":null,"arma_id":"","badges":[],"unit":{"name":"Unit TU","tag":"TU","role":""},"active_bans":[]}`

func TestWebsiteDownAnswersFromMemory(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	live := f.check(s, knownID)
	if live.Code != http.StatusOK || !strings.Contains(live.Body.String(), `"steam_id":"00000000000000000"`) {
		t.Fatalf("live answer %d %s", live.Code, live.Body.String())
	}

	f.site.SetDown(true)
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	if f.live(s) {
		t.Fatal("still live after a dropped connection")
	}
	expect(t, f.check(s, unknownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	expect(t, f.check(s, strings.ToUpper(knownID)), http.StatusOK, servedKnown)
	c := f.counts(s)
	if c.Failures.Connect != 2 || c.FromMemory != 2 || c.Unavailable != 1 {
		t.Fatalf("counts %+v", c)
	}
	if n := f.playerRequests(); n != 1 {
		t.Fatalf("the website answered %d checks, want only the one before it went down", n)
	}
}

func TestWebsiteSlowerThanTheDeadline(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetDelay(5 * time.Second)

	start := time.Now()
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	if took := time.Since(start); took < 900*time.Millisecond || took > 3*time.Second {
		t.Fatalf("answered after %v, want the 1 s deadline", took)
	}
	start = time.Now()
	for range 5 {
		expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("five checks in memory mode took %v", took)
	}
	if c := f.counts(s); c.Failures.Timeout != 1 || c.FromMemory != 6 {
		t.Fatalf("counts %+v", c)
	}
}

func TestBackgroundCheckReturnsToLive(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetDown(true)
	f.check(s, knownID)
	if s.checkDue(f.clock.Now()) {
		t.Fatal("a background check due at once")
	}
	f.clock.Advance(firstRetry)
	if !s.checkDue(f.clock.Now()) {
		t.Fatal("no background check due after 10 seconds")
	}
	s.check(context.Background())
	if f.live(s) {
		t.Fatal("live after a failed background check")
	}

	f.site.SetDown(false)
	before := f.playerRequests()
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	if f.playerRequests() != before {
		t.Fatal("the website was asked while answering from memory")
	}
	s.check(context.Background())
	if !f.live(s) {
		t.Fatal("not live after a successful background check")
	}
	reqs := f.site.Requests()
	last := reqs[len(reqs)-1]
	if last.Path != verifytest.PlayerPath || last.Query != "" || last.Auth != "ok" {
		t.Fatalf("background check %+v", last)
	}
	if w := f.check(s, knownID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "00000000000000000") {
		t.Fatalf("not answered by the website after returning to live: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(f.logs.String(), "website answering") {
		t.Fatalf("no line for the switch back: %s", f.logs.String())
	}
}

func TestBackgroundChecksBackOff(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.site.SetDown(true)
	f.check(s, knownID)
	for _, want := range []time.Duration{20, 40, 60, 60} {
		start := f.clock.Now()
		s.check(context.Background())
		s.mu.Lock()
		got := s.nextCheck.Sub(start)
		s.mu.Unlock()
		if got != want*time.Second {
			t.Fatalf("next check after %v, want %v", got, want*time.Second)
		}
	}
	for jitter, want := range map[float64]time.Duration{0: 8 * time.Second, 1: 12 * time.Second} {
		s.jitter = func() float64 { return jitter }
		if got := s.jittered(firstRetry); got != want {
			t.Errorf("jitter %v: %v, want %v", jitter, got, want)
		}
	}
}

func TestStalledRouteDelaysOnlyTheFirstCheck(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	defer func() {
		mu.Lock()
		for _, c := range held {
			c.Close()
		}
		mu.Unlock()
	}()
	clock := newFakeClock()
	f := newFixtureAt(t, clock, nil, nil, "https://"+ln.Addr().String(), Transport())
	s := f.servers[0]
	f.mem.Remember(knownID, Remembered{Callsign: "Placeholder", Unit: &Unit{Name: "Unit TU", Tag: "TU"}})

	start := time.Now()
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	first := time.Since(start)
	start = time.Now()
	for range 10 {
		f.check(s, knownID)
	}
	if rest := time.Since(start); first > 3*time.Second || rest > 500*time.Millisecond {
		t.Fatalf("first check %v, ten more %v", first, rest)
	}
	if c := f.counts(s); c.Failures.Timeout != 1 || c.FromMemory != 11 {
		t.Fatalf("counts %+v", c)
	}
}

func TestModeIsKeptPerServer(t *testing.T) {
	f := newFixture(t)
	one, two := f.servers[0], f.servers[1]
	f.site.SetKey("server-2", "a-key-the-program-does-not-hold-0123456789")
	expect(t, f.check(two, knownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if f.live(two) || !f.live(one) {
		t.Fatalf("live: server-1 %v, server-2 %v", f.live(one), f.live(two))
	}
	if c := f.counts(two); c.Failures.Refused != 1 {
		t.Fatalf("server-2 counts %+v", c)
	}
	if w := f.check(one, knownID); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "00000000000000000") {
		t.Fatalf("server-1 not answered by the website: %d %s", w.Code, w.Body.String())
	}
	expect(t, f.check(two, knownID), http.StatusOK, servedKnown)
}

func TestValidAnswerPassesThroughByteForByte(t *testing.T) {
	const odd = "{ \"extra\" : [1, 2],\n  \"active_bans\":[], \"badges\":[\"a&b\"],\"unit\":null,\n  \"arma_id\":\"6F1C2B7E-4B0A-4F1E-9C3D-2A5B8E7F9A10\", \"callsign\":\"Odd \u0041\" }\n"
	f := newFixtureWith(t, func(site http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == verifytest.PlayerPath && r.URL.RawQuery != "" {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Write([]byte(odd))
				return
			}
			site.ServeHTTP(w, r)
		})
	})
	w := f.check(f.servers[0], knownID)
	if w.Code != http.StatusOK || w.Body.String() != odd || w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("answer %d %q (%s)", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
	r, ok := f.mem.Get(knownID)
	if !ok || r.Callsign != "Odd A" || r.Unit != nil || len(r.Badges) != 1 {
		t.Fatalf("remembered %+v, %v", r, ok)
	}
}

func TestBanOnTheWebsiteWinsOverMemory(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.Ban(knownID, "placeholder reason")
	w := f.check(s, knownID)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"active_bans":[{"type":"permanent","reason":"placeholder reason","expires_at":null}]`) {
		t.Fatalf("answer %d %s", w.Code, w.Body.String())
	}
	f.site.SetDown(true)
	w = f.check(s, knownID)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"active_bans":[{"type":"permanent","reason":"placeholder reason","expires_at":null}]`) || !strings.Contains(w.Body.String(), `"steam_id":""`) {
		t.Fatalf("remembered ban not served: %d %s", w.Code, w.Body.String())
	}
}

func TestOwnNotFoundForgetsThePlayer(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetUnknown(knownID, true)
	expect(t, f.check(s, knownID), http.StatusNotFound, `{"error":"not_found"}`)
	if !f.live(s) {
		t.Fatal("the website's own 404 switched to memory")
	}
	if _, ok := f.mem.Get(knownID); ok {
		t.Fatal("not-registered player still remembered")
	}
	f.site.SetDown(true)
	expect(t, f.check(s, knownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
}

func TestForeignAnswersAreAnsweredFromMemory(t *testing.T) {
	cases := map[string]struct {
		status int
		ct     string
		body   string
		kind   func(Counts) int64
	}{
		"html 404":      {404, "text/html", "<html>Not Found</html>", func(c Counts) int64 { return c.Failures.Status }},
		"json 404":      {404, "application/json", `{"message":"no route"}`, func(c Counts) int64 { return c.Failures.Status }},
		"html 401":      {401, "text/html", "<html>401</html>", func(c Counts) int64 { return c.Failures.Status }},
		"403":           {403, "application/json", `{"error":"unauthorized"}`, func(c Counts) int64 { return c.Failures.Status }},
		"429":           {429, "application/json", `{}`, func(c Counts) int64 { return c.Failures.Status }},
		"502":           {502, "text/html", "<html>Bad Gateway</html>", func(c Counts) int64 { return c.Failures.Status }},
		"302":           {302, "text/html", "", func(c Counts) int64 { return c.Failures.Status }},
		"html 200":      {200, "text/html", "<html>login</html>", func(c Counts) int64 { return c.Failures.Invalid }},
		"other id 200":  {200, "application/json", `{"callsign":"x","arma_id":"11111111-1111-4111-8111-111111111111","unit":null,"active_bans":[],"badges":[]}`, func(c Counts) int64 { return c.Failures.Invalid }},
		"truncated 200": {200, "application/json", `{"callsign":"x","arma_id":"6f1c2b7e-4b0a`, func(c Counts) int64 { return c.Failures.Invalid }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var foreign bool
			var mu sync.Mutex
			f := newFixtureWith(t, func(site http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					on := foreign
					mu.Unlock()
					if on {
						if c.status == 302 {
							w.Header().Set("Location", "https://example.com/login")
						}
						w.Header().Set("Content-Type", c.ct)
						w.WriteHeader(c.status)
						w.Write([]byte(c.body))
						return
					}
					site.ServeHTTP(w, r)
				})
			})
			s := f.servers[0]
			f.check(s, knownID)
			mu.Lock()
			foreign = true
			mu.Unlock()
			expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
			expect(t, f.check(s, unknownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
			if got := c.kind(f.counts(s)); got != 2 {
				t.Fatalf("counted %d of the kind, counts %+v", got, f.counts(s))
			}
			if r, _ := f.mem.Get(knownID); r.Callsign != "Placeholder" {
				t.Fatalf("memory changed by a foreign answer: %+v", r)
			}
		})
	}
}

func TestInvalidAnswerIsNeverRemembered(t *testing.T) {
	f := newFixtureWith(t, func(site http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"callsign":"x","arma_id":"6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10","unit":"bad","active_bans":[],"badges":[]}`))
				return
			}
			site.ServeHTTP(w, r)
		})
	})
	expect(t, f.check(f.servers[0], knownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if _, ok := f.mem.Get(knownID); ok {
		t.Fatal("an invalid answer was remembered")
	}
}

func TestRememberedExpiredBanIsStillServed(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	expired := "2001-01-01 00:00:00"
	f.mem.Remember(unknownID, Remembered{Callsign: "Placeholder", ActiveBans: []Ban{{Type: "temporary", Reason: "placeholder", ExpiresAt: &expired}}})
	f.site.SetDown(true)
	expect(t, f.check(s, unknownID), http.StatusOK, `{"callsign":"Placeholder","steam_id":"","discord_id":null,"arma_id":"","badges":[],"unit":null,"active_bans":[{"type":"temporary","reason":"placeholder","expires_at":"2001-01-01 00:00:00"}]}`)
}

func TestLocalRequestsThatAreRefusedSendNothing(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	sec := "&secret=" + testSecretA
	cases := []struct {
		name, method, target string
		body                 string
		status               int
		answer               string
	}{
		{"no secret", "GET", "/api/gameserver/player?arma_id=" + knownID, "", 401, `{"error":"unauthorized"}`},
		{"wrong secret", "GET", "/api/gameserver/player?arma_id=" + knownID + "&secret=" + testSecretB, "", 401, `{"error":"unauthorized"}`},
		{"secret in another case", "GET", "/api/gameserver/player?arma_id=" + knownID + "&secret=" + strings.ToUpper(testSecretA), "", 401, `{"error":"unauthorized"}`},
		{"two secrets", "GET", "/api/gameserver/player?arma_id=" + knownID + sec + "&secret=" + testSecretB, "", 401, `{"error":"unauthorized"}`},
		{"units without secret", "GET", "/api/gameserver/units", "", 401, `{"error":"unauthorized"}`},
		{"no identity", "GET", "/api/gameserver/player?" + sec[1:], "", 400, `{"error":"arma_id_required"}`},
		{"short identity", "GET", "/api/gameserver/player?arma_id=6f1c2b7e" + sec, "", 400, `{"error":"arma_id_required"}`},
		{"identity with a path", "GET", "/api/gameserver/player?arma_id=" + knownID + "%2F..%2Fx" + sec, "", 400, `{"error":"arma_id_required"}`},
		{"two identities", "GET", "/api/gameserver/player?arma_id=" + knownID + "&arma_id=" + unknownID + sec, "", 400, `{"error":"arma_id_required"}`},
		{"post", "POST", "/api/gameserver/player?arma_id=" + knownID + sec, "", 405, `{"error":"method_not_allowed"}`},
		{"head", "HEAD", "/api/gameserver/player?arma_id=" + knownID + sec, "", 405, `{"error":"method_not_allowed"}`},
		{"get with a body", "GET", "/api/gameserver/player?arma_id=" + knownID + sec, "x", 400, `{"error":"bad_request"}`},
		{"other path", "GET", "/api/gameserver/report?arma_id=" + knownID + sec, "", 404, `{"error":"not_found"}`},
		{"path with a slash more", "GET", "//api/gameserver/player?arma_id=" + knownID + sec, "", 404, `{"error":"not_found"}`},
	}
	for _, c := range cases {
		var body *strings.Reader
		if c.body != "" {
			body = strings.NewReader(c.body)
		}
		r := httptest.NewRequest(c.method, "http://127.0.0.1:18101/", nil)
		if body != nil {
			r = httptest.NewRequest(c.method, "http://127.0.0.1:18101/", body)
		}
		r.URL.Path, r.URL.RawQuery, _ = strings.Cut(c.target, "?")
		r.URL.Path, _ = url.PathUnescape(r.URL.Path)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != c.status || (c.method != "HEAD" && w.Body.String() != c.answer) {
			t.Errorf("%s: %d %s, want %d %s", c.name, w.Code, w.Body.String(), c.status, c.answer)
		}
	}
	if n := len(f.site.Requests()); n != 0 {
		t.Fatalf("refused requests reached the website %d times", n)
	}
	if c := f.counts(s); c.LocalRefused != 5 || c.Failures != (Failures{}) {
		t.Fatalf("counts %+v", c)
	}
	if !f.live(s) {
		t.Fatal("a refused local request changed the mode")
	}
}

func TestUpstreamAddressIsRebuiltFromTheIdentityOnly(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	w := f.get(s, "/api/gameserver/player?debug=1&secret="+testSecretA+"&arma_id="+strings.ToUpper(knownID)+"&redirect=https%3A%2F%2Fexample.com")
	if w.Code != http.StatusOK {
		t.Fatalf("answer %d %s", w.Code, w.Body.String())
	}
	f.get(s, "/api/gameserver/units?secret="+testSecretA+"&page=2")
	reqs := f.site.Requests()
	if len(reqs) != 2 {
		t.Fatalf("the website saw %d requests", len(reqs))
	}
	if reqs[0].Path != verifytest.PlayerPath || reqs[0].Query != "arma_id="+knownID {
		t.Errorf("player request %s?%s", reqs[0].Path, reqs[0].Query)
	}
	if reqs[1].Path != verifytest.UnitsPath || reqs[1].Query != "" {
		t.Errorf("units request %s?%s", reqs[1].Path, reqs[1].Query)
	}
	for _, r := range reqs {
		if r.Auth != "ok" {
			t.Errorf("request judged %q", r.Auth)
		}
		for name, values := range r.Header {
			v := strings.ToLower(name + strings.Join(values, ""))
			if strings.Contains(v, "secret") || strings.Contains(v, testSecretA) {
				t.Errorf("header %s: %v", name, values)
			}
		}
	}
	path := "/api/gameserver/player?arma_id=" + knownID
	ts, _ := strconv.ParseInt(reqs[0].Header.Get("X-LL-Timestamp"), 10, 64)
	sig := reqs[0].Header.Get("X-LL-Signature")
	if sig != Sign(testKeyA, "server-1", "GET", path, ts, EmptySHA256) || sig == Sign(testKeyB, "server-1", "GET", path, ts, EmptySHA256) {
		t.Fatal("the signature is not made with this server's key only")
	}
}

func TestRefusedKeyIsAnsweredFromMemoryNeverWith401(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetRefuse(true)
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	expect(t, f.check(s, unknownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	f.clock.Advance(firstRetry)
	s.check(context.Background())
	if f.live(s) {
		t.Fatal("live while the website refuses the key")
	}
	if c := f.counts(s); c.Failures.Refused != 3 || c.FromMemory != 1 || c.Unavailable != 1 {
		t.Fatalf("counts %+v", c)
	}
	f.site.SetRefuse(false)
	f.clock.Advance(2 * firstRetry)
	s.check(context.Background())
	if !f.live(s) {
		t.Fatal("not live once the website accepts the key again")
	}
}

func TestUnitsAndSeasonPassThroughAndAreNeverRemembered(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	for _, ep := range []struct{ path, want string }{
		{"/api/gameserver/units", `{"units":[{"name":"Unit TU","tag":"TU"}]}`},
		{"/api/gameserver/season", `{"season":{"name":"Test season"},"standings":[]}`},
	} {
		expect(t, f.get(s, ep.path+"?secret="+testSecretA), http.StatusOK, ep.want)
	}
	if len(f.mem.answers) != 0 {
		t.Fatalf("a list was remembered: %v", f.mem.answers)
	}

	f.site.SetDown(true)
	expect(t, f.get(s, "/api/gameserver/units?secret="+testSecretA), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if f.live(s) {
		t.Fatal("still live after a failed list")
	}
	f.site.SetDown(false)
	expect(t, f.get(s, "/api/gameserver/season?secret="+testSecretA), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if c := f.counts(s); c.Unavailable != 2 || c.Failures.Connect != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestListThatIsNotJSONIsUnavailable(t *testing.T) {
	f := newFixtureWith(t, func(site http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == verifytest.UnitsPath {
				w.Header().Set("Content-Type", "text/html")
				w.Write([]byte("<html>maintenance</html>"))
				return
			}
			site.ServeHTTP(w, r)
		})
	})
	s := f.servers[0]
	expect(t, f.get(s, "/api/gameserver/units?secret="+testSecretA), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if c := f.counts(s); c.Failures.Invalid != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestSlowAnswerIsUsedThenRememberedPlayersComeFromMemory(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.site.SetDelay(400 * time.Millisecond)
	w := f.check(s, knownID)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"steam_id":"00000000000000000"`) {
		t.Fatalf("slow answer not used: %d %s", w.Code, w.Body.String())
	}
	if f.live(s) {
		t.Fatal("an answer slower than a quarter of the deadline kept the server live")
	}
	if c := f.counts(s); c.Failures.Timeout != 1 || c.FromMemory != 0 {
		t.Fatalf("counts %+v", c)
	}
	if _, ok := f.mem.Get(knownID); !ok {
		t.Fatal("the slow answer was not remembered")
	}
	start := time.Now()
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Fatalf("a remembered player waited %v", took)
	}
	if n := f.playerRequests(); n != 1 {
		t.Fatalf("the website was asked %d times, want only the slow check", n)
	}
	if !strings.Contains(f.logs.String(), `msg="answering from memory" server=server-1 kind=timeout`) {
		t.Fatalf("no switch line: %s", f.logs.String())
	}
}

func TestUnknownPlayerIsCheckedLiveInMemoryMode(t *testing.T) {
	const newcomer = "22222222-2222-4222-8222-222222222222"
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetDown(true)
	f.check(s, knownID)
	f.site.SetDown(false)
	f.site.AddPlayer(newcomer, verifytest.Player{Callsign: "Newcomer"})

	w := f.check(s, newcomer)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"callsign":"Newcomer"`) || !strings.Contains(w.Body.String(), `"steam_id":"00000000000000000"`) {
		t.Fatalf("unknown player not checked live: %d %s", w.Code, w.Body.String())
	}
	if _, ok := f.mem.Get(newcomer); !ok {
		t.Fatal("the live answer was not remembered")
	}
	if f.live(s) {
		t.Fatal("a check for an unknown player returned the server to live")
	}
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)

	f.site.SetDown(true)
	expect(t, f.check(s, unknownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if c := f.counts(s); c.Failures.Connect != 2 || c.Unavailable != 1 || c.FromMemory != 2 {
		t.Fatalf("counts %+v", c)
	}
}

func TestSlowBackgroundCheckKeepsMemoryMode(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.site.SetDown(true)
	f.check(s, knownID)
	f.site.SetDown(false)
	f.site.SetDelay(400 * time.Millisecond)
	start := f.clock.Now()
	s.check(context.Background())
	if f.live(s) {
		t.Fatal("a background check slower than a quarter of the deadline returned the server to live")
	}
	s.mu.Lock()
	next := s.nextCheck.Sub(start)
	s.mu.Unlock()
	if next != 2*firstRetry {
		t.Fatalf("next check after %v, want the doubled delay", next)
	}
	if c := f.counts(s); c.Failures.Timeout != 1 {
		t.Fatalf("counts %+v", c)
	}
	f.site.SetDelay(0)
	s.check(context.Background())
	if !f.live(s) {
		t.Fatal("a quick background check did not return the server to live")
	}
}

func TestSlowListSwitchesToMemory(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	if w := f.check(s, knownID); w.Code != http.StatusOK {
		t.Fatalf("first check %d", w.Code)
	}
	f.site.SetDelay(400 * time.Millisecond)
	expect(t, f.get(s, "/api/gameserver/units?secret="+testSecretA), http.StatusOK, `{"units":[{"name":"Unit TU","tag":"TU"}]}`)
	if f.live(s) {
		t.Fatal("a list slower than a quarter of the deadline kept the server live")
	}
	if c := f.counts(s); c.Failures.Timeout != 1 {
		t.Fatalf("counts %+v", c)
	}
	start := time.Now()
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Fatalf("a remembered player waited %v behind the slow list", took)
	}
}
