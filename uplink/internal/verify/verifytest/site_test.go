package verifytest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify"
)

const (
	vectorKey   = "test-key-0123456789abcdef0123456789ab"
	emptySHA    = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	v2Body      = `{"version":"v1.2.3","fromMemory":2,"unavailable":1,"localRefused":0,"failures":{"connect":0,"timeout":1,"status":0,"invalid":0,"refused":0,"capped":0}}`
	v2SHA       = "ed5a6cd237f0e3edd3f2c8fbf96204ad56d3b20ec70002bb841305d8f7c1a31b"
	v1Signature = "04a5e784828be05e0f38bbd6af748f08a3dbeb71d6566f75a049fe63263838d9"
	v2Signature = "cf5f31997829968da9ea291c8bab54e81675977bf3e303f7bda9f567e8c13045"
	v3Signature = "bc4194a75f4aba6855afc897975d03c788e5e4823c3926b8748721c039f7c4e6"
	v1Path      = "/api/gameserver/player?arma_id=6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(unix int64) {
	c.mu.Lock()
	c.t = time.Unix(unix, 0)
	c.mu.Unlock()
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func signed(method, target, server string, ts int64, hash, sig string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, "https://example.org"+target, body)
	r.RequestURI = target
	r.Header.Set("X-LL-Server", server)
	r.Header.Set("X-LL-Timestamp", strconv.FormatInt(ts, 10))
	r.Header.Set("X-LL-Content-SHA256", hash)
	r.Header.Set("X-LL-Signature", sig)
	return r
}

func serve(s *Site, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestSiteAcceptsTheContractVectors(t *testing.T) {
	c := &clock{}
	s := NewSite(map[string]string{"server-1": vectorKey}, c.now)

	c.set(1796774400)
	w := serve(s, signed("GET", v1Path, "server-1", 1796774400, emptySHA, v1Signature, nil))
	if w.Code != http.StatusNotFound || w.Body.String() != `{"error":"not_found"}` {
		t.Fatalf("V1: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Date") == "" {
		t.Fatalf("V1 headers: %v", w.Header())
	}
	s.AddPlayer("6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10", Player{Callsign: "Placeholder", Tag: "TU"})
	if w := serve(s, signed("GET", v1Path, "server-1", 1796774400, emptySHA, v1Signature, nil)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"arma_id":"6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"`) {
		t.Fatalf("V1 registered: %d %s", w.Code, w.Body.String())
	}

	c.set(1796774430)
	if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", 1796774430, v2SHA, v2Signature, strings.NewReader(v2Body))); w.Code != http.StatusNoContent {
		t.Fatalf("V2: %d %s", w.Code, w.Body.String())
	}
	if got := s.Reports("server-1"); len(got) != 1 || got[0] != v2Body {
		t.Fatalf("reports %v", got)
	}
	if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", 1796774430, v2SHA, v2Signature, strings.NewReader(v2Body))); w.Code != http.StatusConflict {
		t.Fatalf("V2 again: %d, want 409", w.Code)
	}

	c.set(1796774460)
	if w := serve(s, signed("GET", "/api/gameserver/player", "server-1", 1796774460, emptySHA, v3Signature, nil)); w.Code != http.StatusBadRequest || w.Body.String() != `{"error":"arma_id_required"}` {
		t.Fatalf("V3: %d %s", w.Code, w.Body.String())
	}
}

func TestSiteChecksInTheContractsOrder(t *testing.T) {
	c := &clock{}
	c.set(1796774430)
	s := NewSite(map[string]string{"server-1": vectorKey, "server-2": "another-key-0123456789abcdef0123456789"}, c.now)
	big := strings.Repeat("x", 5000)
	cases := []struct {
		name   string
		server string
		ts     int64
		sig    string
		length int64
		want   int
		auth   string
	}{
		{"unknown name with a long body", "server-9", 1796774430, v2Signature, 5000, 401, "unknown server"},
		{"wrong signature with a long body", "server-1", 1796774430, strings.Repeat("0", 64), 5000, 401, "signature"},
		{"other server's name", "server-2", 1796774430, v2Signature, 151, 401, "signature"},
		{"stale with a long body", "server-1", 1796774430 - 301, v2Signature, 5000, 401, "timestamp outside the window"},
		{"malformed signature", "server-1", 1796774430, "XYZ", 151, 401, "malformed headers"},
		{"signed, long body", "server-1", 1796774430, v2Signature, 5000, 413, "length"},
		{"signed, no length", "server-1", 1796774430, v2Signature, -1, 413, "length"},
	}
	for _, tc := range cases {
		body := &countingReader{r: strings.NewReader(big)}
		r := signed("POST", "/api/gameserver/report", tc.server, tc.ts, v2SHA, tc.sig, body)
		r.ContentLength = tc.length
		w := serve(s, r)
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, w.Code, tc.want)
		}
		if tc.want == 401 && w.Body.String() != `{"error":"unauthorized"}` {
			t.Errorf("%s: body %s", tc.name, w.Body.String())
		}
		if body.n != 0 {
			t.Errorf("%s: read %d body bytes before refusing", tc.name, body.n)
		}
		reqs := s.Requests()
		if got := reqs[len(reqs)-1].Auth; got != tc.auth {
			t.Errorf("%s: judged %q, want %q", tc.name, got, tc.auth)
		}
	}
	if w := serve(s, httptest.NewRequest("GET", "https://example.org"+v1Path+"&secret=x", nil)); w.Code != 401 {
		t.Errorf("a request without signature headers: %d", w.Code)
	}
}

func TestSiteRefusesABodyThatDoesNotMatchItsHash(t *testing.T) {
	c := &clock{}
	c.set(1796774430)
	s := NewSite(map[string]string{"server-1": vectorKey}, c.now)
	other := strings.Replace(v2Body, `"fromMemory":2`, `"fromMemory":3`, 1)
	if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", 1796774430, v2SHA, v2Signature, bytes.NewReader([]byte(other)))); w.Code != http.StatusBadRequest {
		t.Fatalf("%d, want 400", w.Code)
	}
	if len(s.Reports("server-1")) != 0 {
		t.Fatal("a report with another body was accepted")
	}
}

func TestSiteSpacesReports(t *testing.T) {
	c := &clock{}
	c.set(1796774430)
	s := NewSite(map[string]string{"server-1": vectorKey}, c.now)
	if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", 1796774430, v2SHA, v2Signature, strings.NewReader(v2Body))); w.Code != http.StatusNoContent {
		t.Fatalf("first report: %d", w.Code)
	}
	for _, step := range []struct {
		at   int64
		want int
	}{{1796774435, http.StatusTooManyRequests}, {1796774440, http.StatusNoContent}} {
		c.set(step.at)
		sig := verify.Sign(vectorKey, "server-1", "POST", "/api/gameserver/report", step.at, v2SHA)
		if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", step.at, v2SHA, sig, strings.NewReader(v2Body))); w.Code != step.want {
			t.Fatalf("report at +%d s: %d, want %d", step.at-1796774430, w.Code, step.want)
		}
	}
	if got := s.Reports("server-1"); len(got) != 2 {
		t.Fatalf("%d reports accepted, want 2", len(got))
	}
	bad := strings.Replace(v2Body, `"capped":0`, `"capped":-1`, 1)
	c.set(1796774460)
	sig := verify.Sign(vectorKey, "server-1", "POST", "/api/gameserver/report", 1796774460, sha(bad))
	if w := serve(s, signed("POST", "/api/gameserver/report", "server-1", 1796774460, sha(bad), sig, strings.NewReader(bad))); w.Code != http.StatusBadRequest {
		t.Fatalf("a negative count: %d, want 400", w.Code)
	}
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
