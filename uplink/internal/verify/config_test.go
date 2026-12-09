package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	testSecretA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testSecretB = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	testKeyA    = "test-key-0123456789abcdef0123456789ab"
	testKeyB    = "test-key-other-server-0123456789abcdef"
)

func validConfig(t *testing.T) map[string]any {
	t.Helper()
	return map[string]any{
		"Website":  "https://example.org",
		"StateDir": t.TempDir(),
		"Servers": []any{
			map[string]any{"Name": "server-1", "Port": 18101, "LocalSecret": testSecretA, "Key": testKeyA},
			map[string]any{"Name": "server-2", "Port": 18102, "LocalSecret": testSecretB, "Key": testKeyB, "DeadlineSeconds": 5},
		},
	}
}

func writeConfig(t *testing.T, fields map[string]any) string {
	t.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return writeConfigRaw(t, data)
}

func writeConfigRaw(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func server(fields map[string]any, i int) map[string]any {
	return fields["Servers"].([]any)[i].(map[string]any)
}

func loadServerWith(t *testing.T, key string, value any) error {
	t.Helper()
	fields := validConfig(t)
	if value == nil {
		delete(server(fields, 0), key)
	} else {
		server(fields, 0)[key] = value
	}
	_, err := Load(writeConfig(t, fields))
	return err
}

func loadWith(t *testing.T, key string, value any) error {
	t.Helper()
	fields := validConfig(t)
	if value == nil {
		delete(fields, key)
	} else {
		fields[key] = value
	}
	_, err := Load(writeConfig(t, fields))
	return err
}

func TestLoadAppliesDefaults(t *testing.T) {
	fields := validConfig(t)
	c, err := Load(writeConfig(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	if c.PlayerEndpoint != "api/gameserver/player" || c.UnitsEndpoint != "api/gameserver/units" || c.SeasonEndpoint != "api/gameserver/season" || c.ReportEndpoint != "api/gameserver/report" {
		t.Errorf("endpoint defaults not applied: %+v", c)
	}
	if c.Servers[0].DeadlineSeconds != 2 || c.Servers[1].DeadlineSeconds != 5 {
		t.Errorf("deadlines = %d, %d, want 2 and 5", c.Servers[0].DeadlineSeconds, c.Servers[1].DeadlineSeconds)
	}
	want := ServerConfig{Name: "server-1", Port: 18101, LocalSecret: testSecretA, Key: testKeyA, DeadlineSeconds: 2}
	if c.Servers[0] != want || c.StateDir != fields["StateDir"] || c.Website != "https://example.org" {
		t.Errorf("fields not loaded: %+v", c)
	}
}

func TestLoadKeepsGivenEndpoints(t *testing.T) {
	fields := validConfig(t)
	fields["Website"] = "https://example.org/base/"
	fields["PlayerEndpoint"] = "v2/player"
	fields["UnitsEndpoint"] = "v2/units"
	fields["SeasonEndpoint"] = "v2/season"
	fields["ReportEndpoint"] = "v2/report"
	c, err := Load(writeConfig(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	if c.Website != "https://example.org/base" {
		t.Errorf("Website = %q, want the trailing slash trimmed", c.Website)
	}
	if c.PlayerEndpoint != "v2/player" || c.UnitsEndpoint != "v2/units" || c.SeasonEndpoint != "v2/season" || c.ReportEndpoint != "v2/report" {
		t.Errorf("endpoints not loaded: %+v", c)
	}
}

func TestLoadRefusesUnknownFieldAndTrailingContent(t *testing.T) {
	if err := loadWith(t, "Webiste", "https://example.org"); err == nil {
		t.Error("unknown field accepted")
	}
	if err := loadServerWith(t, "Secret", testSecretA); err == nil {
		t.Error("unknown server field accepted")
	}
	data, err := json.Marshal(validConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(writeConfigRaw(t, append(data, []byte(" {}")...))); err == nil {
		t.Error("content after the object accepted")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Error("a missing file accepted")
	}
}

func TestWebsiteMustBeHTTPS(t *testing.T) {
	for _, website := range []any{"https://example.org", "https://example.org:8443/base", "https://127.0.0.1:8443"} {
		if err := loadWith(t, "Website", website); err != nil {
			t.Errorf("Website %v refused: %v", website, err)
		}
	}
	for _, website := range []any{nil, "", "http://example.org", "ftp://example.org", "https://", "https://:443", "example.org", "HTTPS://example.org", "https://user:pass@example.org", "https://user@example.org", "https://example.org/?a=1", "https://example.org/#top"} {
		if err := loadWith(t, "Website", website); err == nil {
			t.Errorf("Website %v accepted", website)
		}
	}
}

func TestStateDirMustExistAndBeWritable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []any{nil, "", filepath.Join(t.TempDir(), "absent"), file} {
		if err := loadWith(t, "StateDir", dir); err == nil {
			t.Errorf("StateDir %v accepted", dir)
		}
	}
}

func TestServersCount(t *testing.T) {
	if err := loadWith(t, "Servers", []any{}); err == nil {
		t.Error("no servers accepted")
	}
	if err := loadWith(t, "Servers", nil); err == nil {
		t.Error("missing Servers accepted")
	}
	var many []any
	for i := range 17 {
		many = append(many, map[string]any{
			"Name":        fmt.Sprintf("server-%d", i),
			"Port":        20000 + i,
			"LocalSecret": fmt.Sprintf("%064x", i+1),
			"Key":         fmt.Sprintf("key-%032d", i),
		})
	}
	if err := loadWith(t, "Servers", many[:16]); err != nil {
		t.Errorf("16 servers refused: %v", err)
	}
	if err := loadWith(t, "Servers", many); err == nil {
		t.Error("17 servers accepted")
	}
}

func TestServerNamePattern(t *testing.T) {
	for _, name := range []string{"a", "server-1", "0-9", strings.Repeat("a", 64)} {
		if err := loadServerWith(t, "Name", name); err != nil {
			t.Errorf("Name %q refused: %v", name, err)
		}
	}
	for _, name := range []any{nil, "", "Server-1", "server_1", "server 1", "сервер", strings.Repeat("a", 65), "server-2"} {
		if err := loadServerWith(t, "Name", name); err == nil {
			t.Errorf("Name %v accepted", name)
		}
	}
}

func TestServerPort(t *testing.T) {
	for _, port := range []int{1024, 65535} {
		if err := loadServerWith(t, "Port", port); err != nil {
			t.Errorf("Port %d refused: %v", port, err)
		}
	}
	for _, port := range []any{nil, 0, 80, 1023, 65536, 18102} {
		if err := loadServerWith(t, "Port", port); err == nil {
			t.Errorf("Port %v accepted", port)
		}
	}
}

func TestLocalSecretRules(t *testing.T) {
	for _, s := range []string{strings.Repeat("a", 32), strings.Repeat("F", 128)} {
		if err := loadServerWith(t, "LocalSecret", s); err != nil {
			t.Errorf("LocalSecret of %d characters refused: %v", len(s), err)
		}
	}
	for _, s := range []any{nil, "", strings.Repeat("a", 31), strings.Repeat("a", 129), strings.Repeat("g", 32), strings.Repeat("a", 31) + "&", testSecretB, strings.ToUpper(testSecretB)} {
		if err := loadServerWith(t, "LocalSecret", s); err == nil {
			t.Errorf("LocalSecret %v accepted", s)
		}
	}
}

func TestKeyRules(t *testing.T) {
	if err := loadServerWith(t, "Key", strings.Repeat("ж", 32)); err != nil {
		t.Errorf("32-character key refused: %v", err)
	}
	for _, k := range []any{nil, "", strings.Repeat("k", 31), testKeyB, testSecretA, testSecretB, strings.ToUpper(testSecretB)} {
		if err := loadServerWith(t, "Key", k); err == nil {
			t.Errorf("Key %v accepted", k)
		}
	}
}

func TestDeadlineSeconds(t *testing.T) {
	for _, d := range []int{1, 10} {
		if err := loadServerWith(t, "DeadlineSeconds", d); err != nil {
			t.Errorf("DeadlineSeconds %d refused: %v", d, err)
		}
	}
	for _, d := range []any{0, -1, 11, "2"} {
		if err := loadServerWith(t, "DeadlineSeconds", d); err == nil {
			t.Errorf("DeadlineSeconds %v accepted", d)
		}
	}
}

func TestEndpointRules(t *testing.T) {
	for _, field := range []string{"PlayerEndpoint", "UnitsEndpoint", "SeasonEndpoint", "ReportEndpoint"} {
		for _, v := range []string{"/api/x", "api/x/", "api//x", "api/x?a=1", "api/x#a", "api/../x", "./x", "api x"} {
			if err := loadWith(t, field, v); err == nil {
				t.Errorf("%s %q accepted", field, v)
			}
		}
	}
	if err := loadWith(t, "UnitsEndpoint", "api/gameserver/player"); err == nil {
		t.Error("two endpoints on one path accepted")
	}
}

func TestErrorsNeverQuoteASecretOrKey(t *testing.T) {
	shortSecret := strings.Repeat("c", 31)
	shortKey := "short-key-value"
	cases := []struct{ key, value string }{
		{"LocalSecret", shortSecret},
		{"LocalSecret", shortSecret + "zz"},
		{"LocalSecret", testSecretB},
		{"Key", shortKey},
		{"Key", testKeyB},
		{"Key", testSecretA},
	}
	for _, c := range cases {
		err := loadServerWith(t, c.key, c.value)
		if err == nil {
			t.Errorf("%s %q accepted", c.key, c.value)
			continue
		}
		msg := err.Error()
		for _, secret := range []string{c.value, testSecretA, testSecretB, testKeyA, testKeyB} {
			if strings.Contains(msg, secret) {
				t.Errorf("error %q quotes a secret", msg)
			}
		}
		if !strings.Contains(msg, "]."+c.key+" ") {
			t.Errorf("error %q does not name the field", msg)
		}
	}
}

func TestPermissionCheck(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the permission check is skipped on Windows")
	}
	path := writeConfig(t, validConfig(t))
	for _, mode := range []os.FileMode{0o640, 0o604, 0o644, 0o660, 0o666} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("mode %04o accepted", mode)
		}
	}
	for _, mode := range []os.FileMode{0o600, 0o400} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err != nil {
			t.Errorf("mode %04o refused: %v", mode, err)
		}
	}
}
