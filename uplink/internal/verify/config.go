package verify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Config serves every game server on one host; the rules are in the configuration contract.
type Config struct {
	Website        string
	StateDir       string
	PlayerEndpoint string
	UnitsEndpoint  string
	SeasonEndpoint string
	ReportEndpoint string
	Servers        []ServerConfig
}

type ServerConfig struct {
	Name            string
	Port            int
	LocalSecret     string
	Key             string
	DeadlineSeconds int
}

const maxServers = 16

var (
	namePattern     = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	hexPattern      = regexp.MustCompile(`^[0-9a-fA-F]{32,128}$`)
	endpointPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)
)

type fileConfig struct {
	Website        string
	StateDir       string
	PlayerEndpoint string
	UnitsEndpoint  string
	SeasonEndpoint string
	ReportEndpoint string
	Servers        []fileServer
}

type fileServer struct {
	Name            string
	Port            int
	LocalSecret     string
	Key             string
	DeadlineSeconds *int
}

// Load skips the permission check on Windows, whose ACLs have no group and other bits.
// Its errors name the field and never quote a secret or a key.
func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer f.Close()

	if runtime.GOOS != "windows" {
		info, err := f.Stat()
		if err != nil {
			return Config{}, err
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			return Config{}, fmt.Errorf("%s: mode %04o allows group or other access; allow the owner only (chmod 600)", path, perm)
		}
	}

	var fc fileConfig
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fc); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Config{}, fmt.Errorf("%s: content after the JSON object", path)
	}
	c, err := fc.validate()
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (fc fileConfig) validate() (Config, error) {
	if err := checkWebsite(fc.Website); err != nil {
		return Config{}, err
	}
	if err := checkStateDir(fc.StateDir); err != nil {
		return Config{}, err
	}
	c := Config{
		Website:        strings.TrimRight(fc.Website, "/"),
		StateDir:       fc.StateDir,
		PlayerEndpoint: orDefault(fc.PlayerEndpoint, "api/gameserver/player"),
		UnitsEndpoint:  orDefault(fc.UnitsEndpoint, "api/gameserver/units"),
		SeasonEndpoint: orDefault(fc.SeasonEndpoint, "api/gameserver/season"),
		ReportEndpoint: orDefault(fc.ReportEndpoint, "api/gameserver/report"),
	}
	seen := map[string]string{}
	for _, ep := range []struct{ field, value string }{
		{"PlayerEndpoint", c.PlayerEndpoint},
		{"UnitsEndpoint", c.UnitsEndpoint},
		{"SeasonEndpoint", c.SeasonEndpoint},
		{"ReportEndpoint", c.ReportEndpoint},
	} {
		if !endpointPattern.MatchString(ep.value) || dotSegment(ep.value) {
			return Config{}, fmt.Errorf("%s must be a path such as api/gameserver/player, without a leading /, a query or . segments", ep.field)
		}
		if other, ok := seen[ep.value]; ok {
			return Config{}, fmt.Errorf("%s repeats %s", ep.field, other)
		}
		seen[ep.value] = ep.field
	}

	if len(fc.Servers) < 1 || len(fc.Servers) > maxServers {
		return Config{}, fmt.Errorf("Servers must hold 1 to %d entries, not %d", maxServers, len(fc.Servers))
	}
	allSecrets := map[string]bool{}
	for _, s := range fc.Servers {
		allSecrets[strings.ToLower(s.LocalSecret)] = true
	}
	names, ports, secrets, keys := map[string]bool{}, map[int]bool{}, map[string]bool{}, map[string]bool{}
	for i, s := range fc.Servers {
		field := fmt.Sprintf("Servers[%d]", i)
		if !namePattern.MatchString(s.Name) {
			return Config{}, fmt.Errorf("%s.Name must be 1 to 64 characters of a-z, 0-9 and -", field)
		}
		if names[s.Name] {
			return Config{}, fmt.Errorf("%s.Name repeats another server's name", field)
		}
		names[s.Name] = true
		if s.Port < 1024 || s.Port > 65535 {
			return Config{}, fmt.Errorf("%s.Port must be 1024 to 65535, not %d", field, s.Port)
		}
		if ports[s.Port] {
			return Config{}, fmt.Errorf("%s.Port repeats another server's port", field)
		}
		ports[s.Port] = true
		if !hexPattern.MatchString(s.LocalSecret) {
			return Config{}, fmt.Errorf("%s.LocalSecret must be 32 to 128 hexadecimal characters", field)
		}
		if secrets[strings.ToLower(s.LocalSecret)] {
			return Config{}, fmt.Errorf("%s.LocalSecret repeats another server's local secret", field)
		}
		secrets[strings.ToLower(s.LocalSecret)] = true
		if utf8.RuneCountInString(s.Key) < 32 {
			return Config{}, fmt.Errorf("%s.Key must be at least 32 characters", field)
		}
		if keys[s.Key] {
			return Config{}, fmt.Errorf("%s.Key repeats another server's key", field)
		}
		keys[s.Key] = true
		if allSecrets[strings.ToLower(s.Key)] {
			return Config{}, fmt.Errorf("%s.Key must differ from every LocalSecret", field)
		}
		deadline := 2
		if s.DeadlineSeconds != nil {
			deadline = *s.DeadlineSeconds
		}
		if deadline < 1 || deadline > 10 {
			return Config{}, fmt.Errorf("%s.DeadlineSeconds must be 1 to 10, not %d", field, deadline)
		}
		c.Servers = append(c.Servers, ServerConfig{
			Name:            s.Name,
			Port:            s.Port,
			LocalSecret:     s.LocalSecret,
			Key:             s.Key,
			DeadlineSeconds: deadline,
		})
	}
	return c, nil
}

func checkWebsite(s string) error {
	u, err := url.Parse(s)
	if !strings.HasPrefix(s, "https://") || err != nil || u.Hostname() == "" {
		return errors.New("Website must be an https:// address with a host name")
	}
	if u.User != nil || strings.ContainsAny(s, "?#") {
		return errors.New("Website must not carry user information, a query or a fragment")
	}
	return nil
}

func checkStateDir(dir string) error {
	if dir == "" {
		return errors.New("StateDir is required")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return errors.New("StateDir must be an existing folder")
	}
	f, err := os.CreateTemp(dir, ".write-check-*")
	if err != nil {
		return errors.New("StateDir is not writable")
	}
	f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return fmt.Errorf("StateDir: %w", err)
	}
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func dotSegment(path string) bool {
	for seg := range strings.SplitSeq(path, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}
