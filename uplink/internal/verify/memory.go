package verify

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	memoryName    = "memory.json"
	memoryVersion = 1
	maxAge        = 30 * 24 * time.Hour
	writeEvery    = 10 * time.Second
	purgeEvery    = time.Hour
)

// Memory is shared by every game server on the host, because a player's answer does not
// depend on which server asked.
type Memory struct {
	dir string
	now func() time.Time

	mu      sync.Mutex
	answers map[string]Remembered
	dirty   bool

	writeMu   sync.Mutex
	lastWrite time.Time
}

type memoryFile struct {
	Version int                   `json:"version"`
	Answers map[string]Remembered `json:"answers"`
}

// LoadMemory sets an unreadable file aside, returning its new name, and starts empty: lost
// memory costs answers only during an outage, while refusing to start would cost every check.
func LoadMemory(dir string, now func() time.Time) (*Memory, string, error) {
	m := &Memory{dir: dir, now: now, answers: map[string]Remembered{}}
	path := filepath.Join(dir, memoryName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	var f memoryFile
	if json.Unmarshal(data, &f) != nil || f.Version != memoryVersion {
		damaged := path + ".damaged-" + now().UTC().Format("20060102T150405Z")
		if err := os.Rename(path, damaged); err != nil {
			return nil, "", err
		}
		return m, filepath.Base(damaged), nil
	}
	for id, r := range f.Answers {
		m.answers[strings.ToLower(id)] = r
	}
	m.Purge()
	return m, "", nil
}

func (m *Memory) Remember(identity string, r Remembered) {
	r.Received = m.now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.answers[strings.ToLower(identity)] = r
	m.dirty = true
}

func (m *Memory) Forget(identity string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := strings.ToLower(identity)
	if _, ok := m.answers[id]; ok {
		delete(m.answers, id)
		m.dirty = true
	}
}

// Get never returns an answer older than 30 days, even before the hourly purge removes it.
func (m *Memory) Get(identity string) (Remembered, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.answers[strings.ToLower(identity)]
	if !ok || m.now().Sub(r.Received) >= maxAge {
		return Remembered{}, false
	}
	return r, true
}

func (m *Memory) Purge() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, r := range m.answers {
		if m.now().Sub(r.Received) >= maxAge {
			delete(m.answers, id)
			n++
		}
	}
	if n > 0 {
		m.dirty = true
	}
	return n
}

// WriteDue batches changes into at most one write every 10 seconds.
func (m *Memory) WriteDue() error {
	_, err := m.writeDue()
	return err
}

func (m *Memory) writeDue() (bool, error) {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	if !m.lastWrite.IsZero() && m.now().Sub(m.lastWrite) < writeEvery {
		return false, nil
	}
	return m.writeLocked()
}

// Flush ignores the batching, so nothing remembered is lost at shutdown.
func (m *Memory) Flush() error {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	_, err := m.writeLocked()
	return err
}

// Run writes due changes and purges hourly until ctx ends; a write failure is logged once
// until a write succeeds again.
func (m *Memory) Run(ctx context.Context, log *slog.Logger) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	lastPurge := m.now()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if m.now().Sub(lastPurge) >= purgeEvery {
			m.Purge()
			lastPurge = m.now()
		}
		// A failed write starts the batching interval too, so the ticks right after it skip
		// writing; only a write that happened ends the failure.
		wrote, err := m.writeDue()
		switch {
		case err != nil && !failing:
			log.Warn("memory not written", "error", err)
			failing = true
		case wrote && failing:
			log.Info("memory written again")
			failing = false
		}
	}
}

func (m *Memory) writeLocked() (bool, error) {
	m.mu.Lock()
	if !m.dirty {
		m.mu.Unlock()
		return false, nil
	}
	data, err := json.Marshal(memoryFile{Version: memoryVersion, Answers: m.answers})
	m.dirty = false
	m.mu.Unlock()
	if err == nil {
		m.lastWrite = m.now()
		err = writeAtomic(m.dir, memoryName, data)
	}
	if err != nil {
		m.mu.Lock()
		m.dirty = true
		m.mu.Unlock()
		return false, err
	}
	return true, nil
}

func writeAtomic(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, name+".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
