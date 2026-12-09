package verify

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify/verifytest"
)

func (f *fixture) reportTimestamps() []int64 {
	var ts []int64
	for _, r := range f.site.Requests() {
		if r.Path == verifytest.ReportPath {
			n, _ := strconv.ParseInt(r.Header.Get("X-LL-Timestamp"), 10, 64)
			ts = append(ts, n)
		}
	}
	return ts
}

func TestReportCarriesTheCountsSigned(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetDown(true)
	f.check(s, knownID)
	f.check(s, unknownID)
	f.get(s, "/api/gameserver/units?secret=wrong")
	f.site.SetDown(false)

	s.report(context.Background())
	got := f.site.Reports("server-1")
	want := `{"version":"v1.2.3","fromMemory":1,"unavailable":1,"localRefused":1,"failures":{"connect":2,"timeout":0,"status":0,"invalid":0,"refused":0,"capped":0}}`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("reports %v, want %s", got, want)
	}
	if c := f.counts(s); c != (Counts{}) {
		t.Fatalf("counts after an accepted report: %+v", c)
	}
	if !f.live(s) {
		t.Fatal("an accepted report did not return the server to live")
	}
	reqs := f.site.Requests()
	if last := reqs[len(reqs)-1]; last.Method != http.MethodPost || last.Auth != "ok" || last.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("report request %+v", last)
	}
}

func TestRefusedReportRollsIntoTheNext(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.get(s, "/api/gameserver/units?secret=wrong")
	f.site.SetRefuse(true)
	s.report(context.Background())
	if len(f.site.Reports("server-1")) != 0 {
		t.Fatal("refused report recorded")
	}
	f.get(s, "/api/gameserver/units?secret=wrong")
	f.site.SetRefuse(false)
	f.clock.Advance(reportEvery)
	s.report(context.Background())
	got := f.site.Reports("server-1")
	if len(got) != 1 || !strings.Contains(got[0], `"localRefused":2`) {
		t.Fatalf("reports %v", got)
	}

	f.get(s, "/api/gameserver/units?secret=wrong")
	s.report(context.Background())
	if len(f.site.Reports("server-1")) != 1 {
		t.Fatal("a report within 10 seconds accepted")
	}
	if c := f.counts(s); c.LocalRefused != 1 {
		t.Fatalf("counts after a 429: %+v", c)
	}
}

func TestReportTimestampFollowsTheLastAcceptedOne(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	s.report(context.Background())
	f.clock.Advance(-time.Minute)
	s.report(context.Background())
	ts := f.reportTimestamps()
	if len(ts) != 2 || ts[1] != ts[0]+1 {
		t.Fatalf("timestamps %v: after the clock went back, want one past the accepted report", ts)
	}
}

func TestRefusedReportDoesNotPushTimestampsForward(t *testing.T) {
	var mu sync.Mutex
	edge := false
	var clock *fakeClock
	f := newFixtureWith(t, func(site http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			on := edge
			mu.Unlock()
			if on {
				w.Header().Set("Date", clock.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			site.ServeHTTP(w, r)
		})
	})
	clock = f.clock
	s := f.servers[0]
	mu.Lock()
	edge = true
	mu.Unlock()
	f.check(s, knownID)
	mu.Lock()
	edge = false
	mu.Unlock()

	s.report(context.Background())
	if len(f.site.Reports("server-1")) != 0 {
		t.Fatal("a report an hour ahead was accepted")
	}
	s.report(context.Background())
	ts := f.reportTimestamps()
	if len(ts) != 2 || ts[0] != f.clock.Now().Add(time.Hour).Unix() || ts[1] != f.clock.Now().Unix() {
		t.Fatalf("timestamps %v: the refused one must not hold the next one in the future", ts)
	}
	if len(f.site.Reports("server-1")) != 1 {
		t.Fatal("the report after the edge's Date was corrected was not accepted")
	}
}

func TestReportInMemoryModeReturnsToLive(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.site.SetDown(true)
	f.check(s, knownID)
	f.site.SetDown(false)
	if f.live(s) {
		t.Fatal("live after a failure")
	}
	f.site.SetDelay(400 * time.Millisecond)
	s.report(context.Background())
	if f.live(s) || len(f.site.Reports("server-1")) != 1 {
		t.Fatal("a report accepted after a quarter of the deadline returned the server to live")
	}
	f.site.SetDelay(0)
	f.clock.Advance(reportEvery)
	s.report(context.Background())
	if !f.live(s) {
		t.Fatal("an accepted report did not return the server to live")
	}
}

func TestReportBodyStaysWithinTheLimit(t *testing.T) {
	m := int64(math.MaxInt64)
	body, err := json.Marshal(reportBody{Version: "v999999.999999.999999", Counts: Counts{m, m, m, Failures{m, m, m, m, m, m}}})
	if err != nil || len(body) > 1024 {
		t.Fatalf("largest report is %d bytes, %v", len(body), err)
	}
}

func TestReportVersion(t *testing.T) {
	for in, want := range map[string]string{"v1.2.3": "v1.2.3", "v10.0.12": "v10.0.12", "dev": "v0.0.0", "1.2.3": "v0.0.0", "v1.2": "v0.0.0", "v1.2.3-rc1": "v0.0.0", "": "v0.0.0"} {
		if got := reportVersion(in); got != want {
			t.Errorf("%q reported as %q, want %q", in, got, want)
		}
	}
}

func TestCapsAnswerLocallyWithoutChangingTheMode(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	for range ratePerSecond - 1 {
		if w := f.check(s, unknownID); w.Code != http.StatusNotFound {
			t.Fatalf("check under the rate: %d", w.Code)
		}
	}
	expect(t, f.check(s, knownID), http.StatusOK, servedKnown)
	expect(t, f.check(s, unknownID), http.StatusServiceUnavailable, `{"error":"unavailable"}`)
	if !f.live(s) {
		t.Fatal("the cap changed the mode")
	}
	if c := f.counts(s); c.Failures.Capped != 2 || c.FromMemory != 1 || c.Unavailable != 1 {
		t.Fatalf("counts %+v", c)
	}
	f.clock.Advance(time.Second)
	if w := f.check(s, unknownID); w.Code != http.StatusNotFound {
		t.Fatalf("check after a second: %d", w.Code)
	}
	if n := f.playerRequests(); n != ratePerSecond+1 {
		t.Fatalf("the website got %d checks, want %d", n, ratePerSecond+1)
	}
}

func TestInFlightCap(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.site.SetDelay(150 * time.Millisecond)
	codes := make(chan int, 2*maxInFlight)
	for range 2 * maxInFlight {
		go func() { codes <- f.check(s, knownID).Code }()
	}
	for range 2 * maxInFlight {
		if code := <-codes; code != http.StatusOK {
			t.Fatalf("answer %d", code)
		}
	}
	if c := f.counts(s); c.Failures.Capped != maxInFlight || c.FromMemory != maxInFlight {
		t.Fatalf("counts %+v", c)
	}
	if !f.live(s) {
		t.Fatal("the cap changed the mode")
	}
}

func TestBackgroundChecksAndReportsBypassTheCaps(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	s.mu.Lock()
	s.live, s.inFlight, s.tokens = false, maxInFlight, 0
	s.mu.Unlock()
	s.check(context.Background())
	s.report(context.Background())
	reqs := f.site.Requests()
	if len(reqs) != 2 || reqs[0].Path != verifytest.PlayerPath || reqs[1].Path != verifytest.ReportPath {
		t.Fatalf("the website saw %+v", reqs)
	}
	if c := f.counts(s); c.Failures.Capped != 0 {
		t.Fatalf("counts %+v", c)
	}
}

func TestLogsCarryOnlyNamesKindsAndCounts(t *testing.T) {
	f := newFixture(t)
	s := f.servers[0]
	f.check(s, knownID)
	f.website.CloseClientConnections()
	f.website.Close()
	f.check(s, knownID)
	f.check(s, unknownID)
	f.get(s, "/api/gameserver/player?arma_id="+knownID+"&secret="+testSecretB)
	f.clock.Advance(firstRetry)
	s.check(context.Background())
	s.report(context.Background())
	s.logCounts()
	s.logCounts()

	out := f.logs.String()
	host := strings.TrimPrefix(f.website.URL, "https://")
	u, _ := url.Parse(f.website.URL)
	for _, s := range []string{knownID, unknownID, testSecretA, testSecretB, testKeyA, testKeyB, host, u.Hostname(), "dial", "refused:", "connection", "EOF", "tls", "http"} {
		if strings.Contains(out, s) {
			t.Errorf("logs carry %q:\n%s", s, out)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d log lines, want the switch and one count line:\n%s", len(lines), out)
	}
	if !strings.Contains(lines[0], `msg="answering from memory" server=server-1 kind=connect`) {
		t.Errorf("switch line: %s", lines[0])
	}
	if !strings.Contains(lines[1], "msg=counts server=server-1 fromMemory=1 unavailable=1 localRefused=1 connect=3") {
		t.Errorf("count line: %s", lines[1])
	}
}

func TestUnreportedCountsSurviveARestart(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	f.get(f.servers[0], "/api/gameserver/units?secret=wrong")
	f.get(f.servers[0], "/api/gameserver/units?secret=wrong")
	f.site.SetRefuse(true)
	f.check(f.servers[0], knownID)
	f.site.SetRefuse(false)
	saved := f.counts(f.servers[0])
	if err := SaveCounts(dir, f.servers); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, countsName))
	if err != nil || !strings.HasPrefix(string(data), `{"server-1":{"fromMemory":0,"unavailable":1,"localRefused":2,`) || strings.Contains(string(data), "server-2") {
		t.Fatalf("counts file %s, %v", data, err)
	}

	g := newFixture(t)
	g.get(g.servers[0], "/api/gameserver/units?secret=wrong")
	if err := RestoreCounts(dir, g.servers); err != nil {
		t.Fatal(err)
	}
	want := saved
	want.LocalRefused++
	if c := g.counts(g.servers[0]); c != want {
		t.Fatalf("counts after a restart %+v, want %+v", c, want)
	}
	if c := g.counts(g.servers[1]); c != (Counts{}) {
		t.Fatalf("server-2 counts %+v", c)
	}
	if _, err := os.Stat(filepath.Join(dir, countsName)); !os.IsNotExist(err) {
		t.Fatalf("counts file kept after start: %v", err)
	}
	g.servers[0].report(context.Background())
	if got := g.site.Reports("server-1"); len(got) != 1 || !strings.Contains(got[0], `"localRefused":3`) || !strings.Contains(got[0], `"refused":1`) {
		t.Fatalf("reports %v", got)
	}
	if err := SaveCounts(dir, g.servers); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, countsName)); !os.IsNotExist(err) {
		t.Fatalf("a counts file written with nothing to report: %v", err)
	}
}

func TestDamagedCountsFileIsDropped(t *testing.T) {
	for name, content := range map[string]string{
		"not json":       "{not json",
		"wrong shape":    `["server-1"]`,
		"negative count": `{"server-1":{"localRefused":-5}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, countsName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := RestoreCounts(dir, f.servers); err != nil {
				t.Fatal(err)
			}
			if c := f.counts(f.servers[0]); c != (Counts{}) {
				t.Fatalf("counts %+v", c)
			}
			if _, err := os.Stat(filepath.Join(dir, countsName)); !os.IsNotExist(err) {
				t.Fatalf("damaged counts file kept: %v", err)
			}
		})
	}
}

func TestCountsOfUnconfiguredServersAreDropped(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	content := `{"server-9":{"localRefused":4},"server-2":{"fromMemory":3,"failures":{"connect":1}}}`
	if err := os.WriteFile(filepath.Join(dir, countsName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreCounts(dir, f.servers); err != nil {
		t.Fatal(err)
	}
	if c := f.counts(f.servers[1]); c.FromMemory != 3 || c.Failures.Connect != 1 || c.LocalRefused != 0 {
		t.Fatalf("server-2 counts %+v", c)
	}
	if c := f.counts(f.servers[0]); c != (Counts{}) {
		t.Fatalf("server-1 counts %+v", c)
	}
	if err := SaveCounts(dir, f.servers); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, countsName))
	if err != nil || strings.Contains(string(data), "server-9") || !strings.Contains(string(data), `"server-2"`) {
		t.Fatalf("counts file %s, %v", data, err)
	}
}

func TestCountsFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner-only mode bits")
	}
	f := newFixture(t)
	dir := t.TempDir()
	f.get(f.servers[0], "/api/gameserver/units?secret=wrong")
	if err := SaveCounts(dir, f.servers); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, countsName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("counts file mode %04o, want 0600", perm)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}
