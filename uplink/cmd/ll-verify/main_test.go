package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify"
	"github.com/Jumbo13th/lite-lobby-ar/uplink/internal/verify/verifytest"
)

const (
	testSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testKey    = "test-key-0123456789abcdef0123456789ab"
	testID     = "6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"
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

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func writeConfig(t *testing.T, website, stateDir string, port int, mode os.FileMode) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"Website":  website,
		"StateDir": stateDir,
		"Servers": []any{map[string]any{
			"Name": "server-1", "Port": port, "LocalSecret": testSecret, "Key": testKey,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func check(port int, query string, wait time.Duration) (int, string, error) {
	c := &http.Client{Timeout: wait}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/gameserver/player?%s", port, query))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

func TestRefusesAConfigurationReadableByOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the permission check is skipped on Windows")
	}
	port := freePort(t)
	path := writeConfig(t, "https://example.org", t.TempDir(), port, 0o644)
	err := run(context.Background(), path, verify.Transport(), slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("got %v", err)
	}
	if _, _, err := check(port, "", 200*time.Millisecond); err == nil {
		t.Fatal("listening after a refused configuration")
	}
}

func TestRefusesAPlainWebsite(t *testing.T) {
	path := writeConfig(t, "http://example.org", t.TempDir(), freePort(t), 0o600)
	if err := run(context.Background(), path, verify.Transport(), slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("got %v", err)
	}
}

func TestAnswersEndToEndOnLoopbackOnly(t *testing.T) {
	site := verifytest.NewSite(map[string]string{"server-1": testKey}, nil)
	site.AddPlayer(testID, verifytest.Player{Callsign: "Placeholder", Tag: "TU"})
	website := httptest.NewTLSServer(site)
	defer website.Close()
	transport := website.Client().Transport.(*http.Transport).Clone()

	port := freePort(t)
	stateDir := t.TempDir()
	path := writeConfig(t, website.URL, stateDir, port, 0o600)
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, path, transport, slog.New(slog.NewTextHandler(logs, nil))) }()

	var status int
	var body string
	var err error
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		if status, body, err = check(port, "arma_id="+testID+"&secret="+testSecret, 5*time.Second); err == nil {
			break
		}
	}
	if err != nil || status != http.StatusOK || !strings.Contains(body, `"callsign":"Placeholder"`) {
		t.Fatalf("check: %d %s, %v", status, body, err)
	}
	if status, _, err := check(port, "arma_id="+testID+"&secret=wrong", 5*time.Second); err != nil || status != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d, %v", status, err)
	}
	for _, r := range site.Requests() {
		if r.Auth != "ok" || strings.Contains(r.Query, "secret") || strings.Contains(r.Query, testSecret) {
			t.Errorf("the website saw %+v", r)
		}
	}
	if len(site.Requests()) != 1 {
		t.Errorf("the website saw %d requests, want 1", len(site.Requests()))
	}

	d := net.Dialer{Timeout: time.Second}
	if c, err := d.Dial("tcp4", fmt.Sprintf("127.0.0.2:%d", port)); err == nil {
		c.Close()
		t.Error("the port answers on 127.0.0.2")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	memory, err := os.ReadFile(filepath.Join(stateDir, "memory.json"))
	if err != nil || !strings.Contains(string(memory), testID) {
		t.Fatalf("memory not flushed at shutdown: %s, %v", memory, err)
	}
	countsFile := filepath.Join(stateDir, "counts.json")
	counts, err := os.ReadFile(countsFile)
	if err != nil || !strings.Contains(string(counts), `{"server-1":{"fromMemory":0,"unavailable":0,"localRefused":1,`) {
		t.Fatalf("unreported counts not kept at shutdown: %s, %v", counts, err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	go func() { done <- run(ctx, path, transport, slog.New(slog.DiscardHandler)) }()
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/not-a-check", port))
		if err == nil {
			resp.Body.Close()
			break
		}
	}
	if _, err := os.Stat(countsFile); !os.IsNotExist(err) {
		t.Fatalf("counts file kept after the restart took them back: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("second run: %v", err)
	}
	if again, err := os.ReadFile(countsFile); err != nil || string(again) != string(counts) {
		t.Fatalf("counts after a second restart %s, want them unchanged %s, %v", again, counts, err)
	}
	out := logs.String()
	if !strings.Contains(out, "msg=started") || !strings.Contains(out, "ports="+strconv.Itoa(port)) || !strings.Contains(out, "servers=1") {
		t.Errorf("start line missing: %s", out)
	}
	for _, s := range []string{testSecret, testKey, testID, website.URL, "127.0.0.1:"} {
		if strings.Contains(out, s) {
			t.Errorf("logs carry %q: %s", s, out)
		}
	}
}

// TestInheritedSocketHelper is the child of the inherited-socket tests: it runs the program
// with the listener the parent passed as descriptor 3, until SIGTERM as under systemd.
func TestInheritedSocketHelper(t *testing.T) {
	path := os.Getenv("LL_VERIFY_TEST_CONFIG")
	if path == "" {
		t.Skip("run by the inherited-socket tests")
	}
	os.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid()))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	err := run(ctx, path, verify.Transport(), slog.New(slog.DiscardHandler))
	fmt.Printf("run returned: %v\n", err)
	os.Exit(0)
}

func startWithInherited(t *testing.T, ln net.Listener, configPort int) (*exec.Cmd, *syncBuffer) {
	t.Helper()
	return startChild(t, ln, writeConfig(t, "https://example.org", t.TempDir(), configPort, 0o600))
}

func startChild(t *testing.T, ln net.Listener, configPath string, env ...string) (*exec.Cmd, *syncBuffer) {
	t.Helper()
	f, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := &syncBuffer{}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInheritedSocketHelper$")
	cmd.Env = append(append(os.Environ(), "LL_VERIFY_TEST_CONFIG="+configPath, "LISTEN_FDS=1"), env...)
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, out
}

func TestRestartsOnAHeldSocketAnswerEveryCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("socket activation exists only on Unix")
	}
	site := verifytest.NewSite(map[string]string{"server-1": testKey}, nil)
	site.AddPlayer(testID, verifytest.Player{Callsign: "Placeholder", Tag: "TU"})
	website := httptest.NewUnstartedServer(site)
	website.Config.ErrorLog = stdlog.New(io.Discard, "", 0)
	website.StartTLS()
	defer website.Close()
	certFile := filepath.Join(t.TempDir(), "website.crt")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: website.Certificate().Raw}), 0o644); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	path := writeConfig(t, website.URL, t.TempDir(), port, 0o600)

	var stop atomic.Bool
	var answered, failed atomic.Int64
	var mu sync.Mutex
	var failures []string
	var client sync.WaitGroup
	client.Go(func() {
		for !stop.Load() {
			status, _, err := check(port, "arma_id="+testID+"&secret="+testSecret, 10*time.Second)
			if err == nil && status == http.StatusOK {
				answered.Add(1)
				continue
			}
			failed.Add(1)
			mu.Lock()
			failures = append(failures, fmt.Sprintf("status %d, %v", status, err))
			mu.Unlock()
		}
	})

	child, out := startChild(t, ln, path, "SSL_CERT_FILE="+certFile)
	for range 10 {
		time.Sleep(200 * time.Millisecond)
		child.Process.Signal(syscall.SIGTERM)
		if err := child.Wait(); err != nil {
			t.Fatalf("child: %v: %s", err, out)
		}
		child, out = startChild(t, ln, path, "SSL_CERT_FILE="+certFile)
	}
	time.Sleep(200 * time.Millisecond)
	stop.Store(true)
	client.Wait()
	child.Process.Signal(syscall.SIGTERM)
	child.Wait()

	mu.Lock()
	defer mu.Unlock()
	if failed.Load() != 0 || answered.Load() < 20 {
		t.Fatalf("%d checks answered, %d failed across ten restarts: %v", answered.Load(), failed.Load(), failures)
	}
}

func TestInheritedSockets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("socket activation exists only on Unix")
	}
	t.Run("bound to 0.0.0.0 is refused", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		cmd, out := startWithInherited(t, ln, ln.Addr().(*net.TCPAddr).Port)
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child: %v: %s", err, out)
		}
		if !strings.Contains(out.String(), "not bound to 127.0.0.1") {
			t.Fatalf("child output: %s", out)
		}
	})
	t.Run("on another port is refused", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		cmd, out := startWithInherited(t, ln, freePort(t))
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child: %v: %s", err, out)
		}
		if !strings.Contains(out.String(), "matches no configured server") {
			t.Fatalf("child output: %s", out)
		}
	})
	t.Run("on 127.0.0.1 is served", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		port := ln.Addr().(*net.TCPAddr).Port
		cmd, out := startWithInherited(t, ln, port)
		defer func() {
			cmd.Process.Kill()
			cmd.Wait()
		}()
		status, _, err := check(port, "arma_id="+testID+"&secret=wrong", 10*time.Second)
		if err != nil || status != http.StatusUnauthorized {
			t.Fatalf("check through the inherited socket: %d, %v; child: %s", status, err, out)
		}
	})
}

func TestUnsentBodyDoesNotHoldAConnection(t *testing.T) {
	website := httptest.NewTLSServer(verifytest.NewSite(map[string]string{"server-1": testKey}, nil))
	defer website.Close()
	transport := website.Client().Transport.(*http.Transport).Clone()
	port := freePort(t)
	path := writeConfig(t, website.URL, t.TempDir(), port, 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, path, transport, slog.New(slog.DiscardHandler)) }()
	defer func() {
		cancel()
		<-done
	}()

	var c net.Conn
	var err error
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		if c, err = net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	fmt.Fprintf(c, "GET /api/gameserver/player HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 1\r\n\r\n")
	limit := 2*time.Second + writeSlack
	c.SetReadDeadline(start.Add(limit + 3*time.Second))
	answer, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("connection still open after %v: %v", time.Since(start), err)
	}
	if !strings.HasPrefix(string(answer), "HTTP/1.1 400 ") {
		t.Fatalf("answer %q", answer)
	}
	if took := time.Since(start); took > limit+time.Second {
		t.Fatalf("connection held %v", took)
	}
}
