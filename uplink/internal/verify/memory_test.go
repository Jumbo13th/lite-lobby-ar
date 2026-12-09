package verify

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Unix(1796774400, 0).UTC()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func remembered(callsign string) Remembered {
	expired := "2001-01-01 00:00:00"
	return Remembered{
		Callsign:   callsign,
		Unit:       &Unit{Name: "Test Unit", Tag: "TU"},
		ActiveBans: []Ban{{Type: "temporary", Reason: "teamkill", ExpiresAt: &expired}},
		Badges:     []string{"veteran"},
	}
}

func loadMemory(t *testing.T, dir string, clock *fakeClock) *Memory {
	t.Helper()
	m, damaged, err := LoadMemory(dir, clock.Now)
	if err != nil || damaged != "" {
		t.Fatalf("load: %v, damaged %q", err, damaged)
	}
	return m
}

func TestMemoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	clock := newFakeClock()
	m := loadMemory(t, dir, clock)
	m.Remember(strings.ToUpper(testIdentity), remembered("Placeholder"))
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	back := loadMemory(t, dir, clock)
	got, ok := back.Get(testIdentity)
	if !ok || got.Callsign != "Placeholder" || *got.ActiveBans[0].ExpiresAt != "2001-01-01 00:00:00" || !got.Received.Equal(clock.Now()) || got.Unit.Tag != "TU" {
		t.Fatalf("after reload: %+v, %v", got, ok)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != memoryName {
		t.Fatalf("folder holds %v, %v", entries, err)
	}
	back.Forget(testIdentity)
	if _, ok := back.Get(testIdentity); ok {
		t.Fatal("forgotten answer still served")
	}
	if err := back.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadMemory(t, dir, clock).Get(testIdentity); ok {
		t.Fatal("forgotten answer came back after a reload")
	}
}

func TestMemoryFileHoldsNoPersonalIdentifiers(t *testing.T) {
	dir := t.TempDir()
	m := loadMemory(t, dir, newFakeClock())
	r, ok := ParsePlayer([]byte(validPlayer), testIdentity)
	if !ok {
		t.Fatal("valid answer refused")
	}
	m.Remember(testIdentity, r)
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, memoryName))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"steam_id", "discord_id", "00000000000000000", "role", "member", "extra"} {
		if strings.Contains(string(data), s) {
			t.Errorf("memory file holds %q: %s", s, data)
		}
	}
	if !strings.HasPrefix(string(data), `{"version":1,"answers":{"`+testIdentity+`":`) {
		t.Errorf("memory file: %s", data)
	}
}

func TestMemoryForgetsAfterThirtyDays(t *testing.T) {
	dir := t.TempDir()
	clock := newFakeClock()
	m := loadMemory(t, dir, clock)
	m.Remember(testIdentity, remembered("old"))
	clock.Advance(maxAge - time.Second)
	m.Remember("00000000-0000-4000-8000-000000000000", remembered("new"))
	if _, ok := m.Get(testIdentity); !ok {
		t.Fatal("answer forgotten before 30 days")
	}
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Second)
	if _, ok := m.Get(testIdentity); ok {
		t.Fatal("answer of 30 days served")
	}
	if n := m.Purge(); n != 1 {
		t.Fatalf("purged %d, want 1", n)
	}
	if _, ok := m.Get("00000000-0000-4000-8000-000000000000"); !ok {
		t.Fatal("the newer answer purged")
	}

	clock.Advance(maxAge)
	back := loadMemory(t, dir, clock)
	if len(back.answers) != 0 {
		t.Fatalf("expired answers kept at start: %v", back.answers)
	}
}

func TestDamagedMemoryIsSetAside(t *testing.T) {
	for name, content := range map[string]string{
		"truncated":     `{"version":1,"answers":{"x":`,
		"other version": `{"version":2,"answers":{}}`,
		"not json":      "garbage",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, memoryName)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			clock := newFakeClock()
			m, damaged, err := LoadMemory(dir, clock.Now)
			if err != nil {
				t.Fatal(err)
			}
			if want := memoryName + ".damaged-" + clock.Now().Format("20060102T150405Z"); damaged != want {
				t.Fatalf("damaged file named %q, want %q", damaged, want)
			}
			kept, err := os.ReadFile(filepath.Join(dir, damaged))
			if err != nil || string(kept) != content {
				t.Fatalf("damaged file holds %q, %v", kept, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("damaged file left in place: %v", err)
			}
			if len(m.answers) != 0 {
				t.Fatal("memory not empty")
			}
		})
	}
}

func TestMemoryWritesAreBatched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, memoryName)
	clock := newFakeClock()
	m := loadMemory(t, dir, clock)
	if err := m.WriteDue(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("written without a change")
	}

	m.Remember(testIdentity, remembered("first"))
	if err := m.WriteDue(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("first change not written: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	m.Remember(testIdentity, remembered("second"))
	clock.Advance(writeEvery - time.Second)
	if err := m.WriteDue(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("written twice within 10 seconds")
	}
	clock.Advance(time.Second)
	if err := m.WriteDue(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "second") {
		t.Fatalf("change not written after 10 seconds: %s, %v", data, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	if err := m.WriteDue(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("written again without a change")
	}

	m.Remember(testIdentity, remembered("third"))
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "third") {
		t.Fatalf("flush did not write: %s, %v", data, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestMemoryFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner-only mode bits")
	}
	dir := t.TempDir()
	m := loadMemory(t, dir, newFakeClock())
	m.Remember(testIdentity, remembered("x"))
	if err := m.Flush(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, memoryName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("memory file mode %04o, want 0600", perm)
	}
}

func TestMemoryReportsRecoveryOnlyAfterAWrite(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "state")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	clock := newFakeClock()
	m := loadMemory(t, dir, clock)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	m.Remember(testIdentity, remembered("first"))

	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx, slog.New(slog.NewTextHandler(logs, nil))); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool { return strings.Contains(logs.String(), "memory not written") })

	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2500 * time.Millisecond)
	if strings.Contains(logs.String(), "memory written again") {
		t.Fatalf("recovery reported while writes were only batched: %s", logs.String())
	}
	clock.Advance(writeEvery)
	waitFor(t, func() bool { return strings.Contains(logs.String(), "memory written again") })
	if _, err := os.Stat(filepath.Join(dir, memoryName)); err != nil {
		t.Fatalf("recovery reported without a file: %v", err)
	}
	if n := strings.Count(logs.String(), "memory not written"); n != 1 {
		t.Fatalf("the failure was logged %d times: %s", n, logs.String())
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("condition not met within 5 s")
}
