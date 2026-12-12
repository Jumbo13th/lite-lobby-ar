package verify

import (
	"context"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testServerA = ServerConfig{Name: "server-1", Port: 18101, LocalSecret: testSecretA, Key: testKeyA, DeadlineSeconds: 2}

func rootsOf(srv *httptest.Server) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return pool
}

func newTestUpstream(t *testing.T, h http.Handler, clock *fakeClock) (*Upstream, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return NewUpstream(srv.URL, newTransport(rootsOf(srv)), clock.Now), srv
}

func get(u *Upstream, deadline time.Duration, endpoint, query string, limit int64) (Answer, Kind) {
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	return u.do(u.newRequest(ctx, testServerA, http.MethodGet, endpoint, query, nil, u.Now().Unix()), limit)
}

type seen struct {
	method, uri string
	header      http.Header
}

func recordInto(got chan<- seen, status int, date string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- seen{r.Method, r.URL.RequestURI(), r.Header.Clone()}
		if date != "" {
			w.Header().Set("Date", date)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(`{"ok":true}`))
	})
}

func TestRequestIsSignedWithTheServersKey(t *testing.T) {
	clock := newFakeClock()
	got := make(chan seen, 1)
	u, _ := newTestUpstream(t, recordInto(got, http.StatusOK, ""), clock)
	a, kind := get(u, 2*time.Second, "api/gameserver/player", "arma_id="+testIdentity, playerLimit)
	if kind != "" || a.Status != http.StatusOK || string(a.Body) != `{"ok":true}` || a.ContentType != "application/json" {
		t.Fatalf("answer %+v, kind %q", a, kind)
	}
	r := <-got
	path := "/api/gameserver/player?arma_id=" + testIdentity
	if r.method != http.MethodGet || r.uri != path {
		t.Fatalf("request %s %s", r.method, r.uri)
	}
	ts := r.header.Get("X-LL-Timestamp")
	want := map[string]string{
		"X-LL-Server":         "server-1",
		"X-LL-Content-SHA256": EmptySHA256,
		"X-LL-Signature":      Sign(testKeyA, "server-1", http.MethodGet, path, clock.Now().Unix(), EmptySHA256),
	}
	for k, v := range want {
		if r.header.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, r.header.Get(k), v)
		}
	}
	if ts != strconv.FormatInt(clock.Now().Unix(), 10) {
		t.Errorf("timestamp %s, want %d", ts, clock.Now().Unix())
	}
	if r.header.Get("Content-Type") != "" {
		t.Errorf("a GET carries Content-Type %q", r.header.Get("Content-Type"))
	}
}

func TestPostIsSignedWithItsBody(t *testing.T) {
	clock := newFakeClock()
	got := make(chan seen, 1)
	u, srv := newTestUpstream(t, recordInto(got, http.StatusNoContent, ""), clock)
	u.base = srv.URL + "/base"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if a, kind := u.do(u.newRequest(ctx, testServerA, http.MethodPost, "api/gameserver/report", "", []byte(vectorBody), 1796774430), playerLimit); kind != "" || a.Status != http.StatusNoContent {
		t.Fatalf("answer %+v, kind %q", a, kind)
	}
	r := <-got
	if r.uri != "/base/api/gameserver/report" || r.header.Get("Content-Type") != "application/json" {
		t.Fatalf("request %s, type %q", r.uri, r.header.Get("Content-Type"))
	}
	if r.header.Get("X-LL-Content-SHA256") != contentSHA([]byte(vectorBody)) || r.header.Get("X-LL-Timestamp") != "1796774430" {
		t.Fatalf("headers %v", r.header)
	}
	if want := Sign(testKeyA, "server-1", http.MethodPost, "/base/api/gameserver/report", 1796774430, contentSHA([]byte(vectorBody))); r.header.Get("X-LL-Signature") != want {
		t.Fatalf("signature %s, want %s", r.header.Get("X-LL-Signature"), want)
	}
}

func TestClockOffsetComesFromDate(t *testing.T) {
	clock := newFakeClock()
	for _, shift := range []time.Duration{time.Hour, -90 * time.Second} {
		got := make(chan seen, 2)
		date := clock.Now().Add(shift).Format(http.TimeFormat)
		u, _ := newTestUpstream(t, recordInto(got, http.StatusOK, date), clock)
		if _, kind := get(u, 2*time.Second, "api/gameserver/units", "", listLimit); kind != "" {
			t.Fatal(kind)
		}
		if first := (<-got).header.Get("X-LL-Timestamp"); first != strconv.FormatInt(clock.Now().Unix(), 10) {
			t.Fatalf("first timestamp %s before any Date was seen", first)
		}
		if _, kind := get(u, 2*time.Second, "api/gameserver/units", "", listLimit); kind != "" {
			t.Fatal(kind)
		}
		if second, want := (<-got).header.Get("X-LL-Timestamp"), strconv.FormatInt(clock.Now().Add(shift).Unix(), 10); second != want {
			t.Fatalf("shift %v: timestamp %s, want %s", shift, second, want)
		}
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
	}))
	defer other.Close()
	u, _ := newTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
	}), newFakeClock())
	a, kind := get(u, 2*time.Second, "api/gameserver/player", "arma_id="+testIdentity, playerLimit)
	if kind != "" || a.Status != http.StatusFound {
		t.Fatalf("answer %+v, kind %q", a, kind)
	}
	if elsewhere.Load() != 0 {
		t.Fatal("the redirect was followed")
	}
}

func TestProxySettingsAreIgnored(t *testing.T) {
	if Transport().Proxy != nil {
		t.Fatal("the transport reads proxy settings")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("NO_PROXY", "")
	got := make(chan seen, 1)
	srv := httptest.NewTLSServer(recordInto(got, http.StatusOK, ""))
	defer srv.Close()
	tr := newTransport(rootsOf(srv))
	var mu sync.Mutex
	var dialed []string
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dialed = append(dialed, addr)
		mu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	u := NewUpstream("https://example.com", tr, newFakeClock().Now)
	if a, kind := get(u, 2*time.Second, "api/gameserver/units", "", listLimit); kind != "" || a.Status != http.StatusOK {
		t.Fatalf("answer %+v, kind %q", a, kind)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dialed) != 1 || dialed[0] != "example.com:443" {
		t.Fatalf("dialed %v, want only the website", dialed)
	}
}

func TestAnswerSizeLimit(t *testing.T) {
	const limit = 100
	for _, c := range []struct {
		status, size int
		kind         Kind
	}{
		{http.StatusOK, limit, ""},
		{http.StatusOK, limit + 1, KindInvalid},
		{http.StatusNotFound, limit + 1, KindStatus},
		{http.StatusOK, 10 * limit, KindInvalid},
	} {
		u, _ := newTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			w.Write([]byte(strings.Repeat("x", c.size)))
		}), newFakeClock())
		a, kind := get(u, 2*time.Second, "api/gameserver/units", "", limit)
		if kind != c.kind || (kind == "" && len(a.Body) != c.size) {
			t.Errorf("%d bytes with %d: kind %q, %d bytes", c.size, c.status, kind, len(a.Body))
		}
	}
}

func TestDeadlineIsMetWhenTheWebsiteNeverAnswers(t *testing.T) {
	release := make(chan struct{})
	u, _ := newTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}), newFakeClock())
	defer close(release)
	start := time.Now()
	if _, kind := get(u, 300*time.Millisecond, "api/gameserver/player", "arma_id="+testIdentity, playerLimit); kind != KindTimeout {
		t.Fatalf("kind %q, want timeout", kind)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v past a 300 ms deadline", took)
	}
}

func TestDeadlineIsMetOnAConnectionThatStalls(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var held []net.Conn
	var mu sync.Mutex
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
	u := NewUpstream("https://"+ln.Addr().String(), Transport(), newFakeClock().Now)
	start := time.Now()
	if _, kind := get(u, 300*time.Millisecond, "api/gameserver/player", "arma_id="+testIdentity, playerLimit); kind != KindTimeout {
		t.Fatalf("kind %q, want timeout", kind)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("took %v past a 300 ms deadline", took)
	}
}

func TestTimeoutDropsIdleConnections(t *testing.T) {
	var mu sync.Mutex
	closed := 0
	slow := make(chan struct{})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-slow:
			case <-r.Context().Done():
			}
		}
	}))
	srv.Config.ConnState = func(c net.Conn, s http.ConnState) {
		if s == http.StateClosed {
			mu.Lock()
			closed++
			mu.Unlock()
		}
	}
	srv.StartTLS()
	defer srv.Close()
	defer close(slow)
	u := NewUpstream(srv.URL, newTransport(rootsOf(srv)), newFakeClock().Now)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { get(u, 2*time.Second, "fast", "", listLimit) })
	}
	wg.Wait()
	if _, kind := get(u, 300*time.Millisecond, "slow", "", listLimit); kind != KindTimeout {
		t.Fatalf("kind %q, want timeout", kind)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := closed
		mu.Unlock()
		if n >= 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d connections closed after a timeout, want the idle one and the stalled one", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFailureKinds(t *testing.T) {
	closedSrv := httptest.NewTLSServer(http.NotFoundHandler())
	closedURL, closedRoots := closedSrv.URL, rootsOf(closedSrv)
	closedSrv.Close()
	u := NewUpstream(closedURL, newTransport(closedRoots), newFakeClock().Now)
	if _, kind := get(u, 2*time.Second, "x", "", listLimit); kind != KindConnect {
		t.Errorf("refused connection: kind %q", kind)
	}

	untrusted := httptest.NewUnstartedServer(http.NotFoundHandler())
	untrusted.Config.ErrorLog = log.New(io.Discard, "", 0)
	untrusted.StartTLS()
	defer untrusted.Close()
	u = NewUpstream(untrusted.URL, Transport(), newFakeClock().Now)
	if _, kind := get(u, 2*time.Second, "x", "", listLimit); kind != KindConnect {
		t.Errorf("untrusted certificate: kind %q", kind)
	}

	u, _ = newTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}), newFakeClock())
	if _, kind := get(u, 2*time.Second, "x", "", listLimit); kind != KindConnect {
		t.Errorf("dropped connection: kind %q", kind)
	}
}
