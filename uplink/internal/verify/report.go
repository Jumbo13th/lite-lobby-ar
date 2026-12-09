package verify

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const (
	reportEvery = 30 * time.Second
	logEvery    = time.Minute
)

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// Counts are integers only: a report or a log line never carries error text, an address
// or an identity.
type Counts struct {
	FromMemory   int64    `json:"fromMemory"`
	Unavailable  int64    `json:"unavailable"`
	LocalRefused int64    `json:"localRefused"`
	Failures     Failures `json:"failures"`
}

type Failures struct {
	Connect int64 `json:"connect"`
	Timeout int64 `json:"timeout"`
	Status  int64 `json:"status"`
	Invalid int64 `json:"invalid"`
	Refused int64 `json:"refused"`
	Capped  int64 `json:"capped"`
}

func (f *Failures) add(k Kind) {
	switch k {
	case KindConnect:
		f.Connect++
	case KindTimeout:
		f.Timeout++
	case KindStatus:
		f.Status++
	case KindInvalid:
		f.Invalid++
	case KindRefused:
		f.Refused++
	case KindCapped:
		f.Capped++
	}
}

func (c *Counts) fields() []*int64 {
	f := &c.Failures
	return []*int64{&c.FromMemory, &c.Unavailable, &c.LocalRefused, &f.Connect, &f.Timeout, &f.Status, &f.Invalid, &f.Refused, &f.Capped}
}

func (c *Counts) add(o Counts) {
	of := o.fields()
	for i, p := range c.fields() {
		*p += *of[i]
	}
}

func (c *Counts) sub(o Counts) {
	of := o.fields()
	for i, p := range c.fields() {
		*p -= *of[i]
	}
}

func (c *Counts) negative() bool {
	for _, p := range c.fields() {
		if *p < 0 {
			return true
		}
	}
	return false
}

const countsName = "counts.json"

// SaveCounts keeps the counts no report has carried to the website yet, so answers given from
// memory before a restart still reach the website's alerts.
func SaveCounts(dir string, servers []*Server) error {
	pending := map[string]Counts{}
	for _, s := range servers {
		s.mu.Lock()
		if s.reported != (Counts{}) {
			pending[s.cfg.Name] = s.reported
		}
		s.mu.Unlock()
	}
	if len(pending) == 0 {
		return nil
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	return writeAtomic(dir, countsName, data)
}

// RestoreCounts adds saved counts back and removes the file, so each is reported once; a
// damaged file or an unconfigured server's entry is dropped rather than refusing to start.
func RestoreCounts(dir string, servers []*Server) error {
	path := filepath.Join(dir, countsName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved map[string]Counts
	if json.Unmarshal(data, &saved) == nil {
		for _, s := range servers {
			c, ok := saved[s.cfg.Name]
			if !ok || c.negative() {
				continue
			}
			s.mu.Lock()
			s.reported.add(c)
			s.mu.Unlock()
		}
	}
	return os.Remove(path)
}

func reportVersion(version string) string {
	if versionPattern.MatchString(version) {
		return version
	}
	return "v0.0.0"
}

type reportBody struct {
	Version string `json:"version"`
	Counts
}

func (s *Server) report(ctx context.Context) {
	s.mu.Lock()
	sent := s.reported
	ts := max(s.up.Now().Unix(), s.lastTS+1)
	s.mu.Unlock()

	body, _ := json.Marshal(reportBody{Version: s.version, Counts: sent})
	a, kind, slow := s.send(ctx, http.MethodPost, s.ep.ReportEndpoint, "", body, ts, playerLimit)
	if kind != "" || a.Status != http.StatusNoContent {
		return
	}
	s.mu.Lock()
	s.reported.sub(sent)
	s.lastTS = ts
	s.mu.Unlock()
	if !slow {
		s.toLive()
	}
}

func (s *Server) logCounts() {
	s.mu.Lock()
	c := s.logged
	s.logged = Counts{}
	s.mu.Unlock()
	if c == (Counts{}) {
		return
	}
	s.log.Info("counts", "server", s.cfg.Name,
		"fromMemory", c.FromMemory, "unavailable", c.Unavailable, "localRefused", c.LocalRefused,
		"connect", c.Failures.Connect, "timeout", c.Failures.Timeout, "status", c.Failures.Status,
		"invalid", c.Failures.Invalid, "refused", c.Failures.Refused, "capped", c.Failures.Capped)
}
