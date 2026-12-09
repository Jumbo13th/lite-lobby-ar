package verify

import (
	"reflect"
	"strings"
	"testing"
)

const testIdentity = "6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"

const validPlayer = `{"callsign":"Placeholder","steam_id":"00000000000000000","discord_id":"000000000000000000","arma_id":"6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10","badges":["veteran"],"unit":{"name":"Test Unit","tag":"TU","role":"member"},"active_bans":[{"type":"temporary","reason":"teamkill","expires_at":"2026-01-01 00:00:00"},{"type":"permanent","reason":"cheating","expires_at":null}],"extra":{"anything":[1,2]}}`

func TestParsePlayerAcceptsTheContractShape(t *testing.T) {
	r, ok := ParsePlayer([]byte(validPlayer), testIdentity)
	if !ok {
		t.Fatal("valid answer refused")
	}
	expires := "2026-01-01 00:00:00"
	want := Remembered{
		Callsign:   "Placeholder",
		Unit:       &Unit{Name: "Test Unit", Tag: "TU"},
		ActiveBans: []Ban{{Type: "temporary", Reason: "teamkill", ExpiresAt: &expires}, {Type: "permanent", Reason: "cheating"}},
		Badges:     []string{"veteran"},
	}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("parsed %+v, want %+v", r, want)
	}
	if _, ok := ParsePlayer([]byte(validPlayer), strings.ToUpper(testIdentity)); !ok {
		t.Error("an identity in another letter case refused")
	}
	minimal := `{"callsign":"x","arma_id":"6F1C2B7E-4B0A-4F1E-9C3D-2A5B8E7F9A10","unit":null,"active_bans":[],"badges":[]}`
	if r, ok := ParsePlayer([]byte(minimal), testIdentity); !ok || r.Unit != nil || r.ActiveBans == nil || r.Badges == nil {
		t.Errorf("minimal answer: %+v, %v", r, ok)
	}
}

func TestParsePlayerRefusesEveryOtherShape(t *testing.T) {
	replace := func(old, new string) string {
		if !strings.Contains(validPlayer, old) {
			t.Fatalf("%q not in the valid answer", old)
		}
		return strings.Replace(validPlayer, old, new, 1)
	}
	cases := map[string]string{
		"empty":                "",
		"html":                 "<html><body>502 Bad Gateway</body></html>",
		"null":                 "null",
		"array":                "[]",
		"string":               `"ok"`,
		"truncated":            validPlayer[:len(validPlayer)-10],
		"trailing data":        validPlayer + "{}",
		"other identity":       replace(`"arma_id":"6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10"`, `"arma_id":"00000000-0000-4000-8000-000000000000"`),
		"no arma_id":           replace(`"arma_id":"6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10",`, ``),
		"numeric callsign":     replace(`"callsign":"Placeholder"`, `"callsign":7`),
		"null callsign":        replace(`"callsign":"Placeholder"`, `"callsign":null`),
		"no callsign":          replace(`"callsign":"Placeholder",`, ``),
		"no unit":              replace(`"unit":{"name":"Test Unit","tag":"TU","role":"member"},`, ``),
		"unit string":          replace(`"unit":{"name":"Test Unit","tag":"TU","role":"member"}`, `"unit":"TU"`),
		"unit without tag":     replace(`"tag":"TU",`, ``),
		"unit numeric name":    replace(`"name":"Test Unit"`, `"name":1`),
		"bans null":            replace(`"active_bans":[{"type":"temporary","reason":"teamkill","expires_at":"2026-01-01 00:00:00"},{"type":"permanent","reason":"cheating","expires_at":null}]`, `"active_bans":null`),
		"bans object":          replace(`"active_bans":[{"type":"temporary","reason":"teamkill","expires_at":"2026-01-01 00:00:00"},{"type":"permanent","reason":"cheating","expires_at":null}]`, `"active_bans":{}`),
		"ban string":           replace(`{"type":"permanent","reason":"cheating","expires_at":null}`, `"cheating"`),
		"ban without reason":   replace(`"reason":"cheating",`, ``),
		"ban without expiry":   replace(`,"expires_at":null`, ``),
		"ban numeric type":     replace(`"type":"permanent"`, `"type":2`),
		"ban expiry number":    replace(`"2026-01-01 00:00:00"`, `1767225600`),
		"badges missing":       replace(`"badges":["veteran"],`, ``),
		"badges null":          replace(`"badges":["veteran"]`, `"badges":null`),
		"badges with a number": replace(`"badges":["veteran"]`, `"badges":["veteran",1]`),
	}
	for name, body := range cases {
		if _, ok := ParsePlayer([]byte(body), testIdentity); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBanExpiryIsKeptInAnyStringForm(t *testing.T) {
	for _, at := range []string{"2026-01-01T00:00:00Z", "2026-01-01 00:00:00.5", "someday"} {
		body := strings.Replace(validPlayer, `"2026-01-01 00:00:00"`, `"`+at+`"`, 1)
		r, ok := ParsePlayer([]byte(body), testIdentity)
		if !ok || r.ActiveBans[0].ExpiresAt == nil || *r.ActiveBans[0].ExpiresAt != at {
			t.Errorf("%q: accepted=%v, kept=%v", at, ok, r.ActiveBans)
		}
	}
}

func TestServedFormKeepsBansAndEmptiesPersonalFields(t *testing.T) {
	expired := "2001-01-01 00:00:00"
	r := Remembered{
		Callsign:   "A&B <x>",
		Unit:       &Unit{Name: "Test Unit", Tag: "TU"},
		ActiveBans: []Ban{{Type: "temporary", Reason: "teamkill", ExpiresAt: &expired}},
		Badges:     []string{"veteran"},
	}
	want := `{"callsign":"A&B <x>","steam_id":"","discord_id":null,"arma_id":"","badges":["veteran"],"unit":{"name":"Test Unit","tag":"TU","role":""},"active_bans":[{"type":"temporary","reason":"teamkill","expires_at":"2001-01-01 00:00:00"}]}`
	if got := string(r.Served()); got != want {
		t.Fatalf("served\n%s\nwant\n%s", got, want)
	}
	if got := string(Remembered{Callsign: "x"}.Served()); got != `{"callsign":"x","steam_id":"","discord_id":null,"arma_id":"","badges":[],"unit":null,"active_bans":[]}` {
		t.Fatalf("served without unit, bans or badges: %s", got)
	}
}

func TestOwnAnswersAreToldFromForeignOnes(t *testing.T) {
	const js = "application/json"
	cases := []struct {
		name     string
		status   int
		ct, body string
		notFound bool
		refusal  bool
	}{
		{"own 404", 404, js, `{"error":"not_found"}`, true, false},
		{"own 404 with charset and spaces", 404, "application/json; charset=utf-8", " {\"error\" : \"not_found\"}\n", true, false},
		{"html 404", 404, "text/html", `<html>Not Found</html>`, false, false},
		{"404 json other error", 404, js, `{"error":"missing"}`, false, false},
		{"404 json extra field", 404, js, `{"error":"not_found","path":"/x"}`, false, false},
		{"404 right body wrong type", 404, "text/plain", `{"error":"not_found"}`, false, false},
		{"404 no type", 404, "", `{"error":"not_found"}`, false, false},
		{"own 401", 401, js, `{"error":"unauthorized"}`, false, true},
		{"html 401", 401, "text/html", `<html>401</html>`, false, false},
		{"401 other error", 401, js, `{"error":"forbidden"}`, false, false},
		{"403 with refusal body", 403, js, `{"error":"unauthorized"}`, false, false},
		{"200 with not_found body", 200, js, `{"error":"not_found"}`, false, false},
	}
	for _, c := range cases {
		if got := IsOwnNotFound(c.status, c.ct, []byte(c.body)); got != c.notFound {
			t.Errorf("%s: IsOwnNotFound = %v", c.name, got)
		}
		if got := IsOwnRefusal(c.status, c.ct, []byte(c.body)); got != c.refusal {
			t.Errorf("%s: IsOwnRefusal = %v", c.name, got)
		}
	}
	if !IsReachable(400, []byte(`{"error":"arma_id_required"}`)) {
		t.Error("the reachability answer not recognised")
	}
	for _, body := range []string{`{"error":"unauthorized"}`, `<html>400</html>`, ``} {
		if IsReachable(400, []byte(body)) {
			t.Errorf("400 %q taken as reachable", body)
		}
	}
	if IsReachable(200, []byte(`{"error":"arma_id_required"}`)) {
		t.Error("a 200 taken as reachable")
	}
}
