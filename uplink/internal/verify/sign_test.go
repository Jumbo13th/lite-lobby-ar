package verify

import "testing"

const vectorBody = `{"version":"v1.2.3","fromMemory":2,"unavailable":1,"localRefused":0,"failures":{"connect":0,"timeout":1,"status":0,"invalid":0,"refused":0,"capped":0}}`

func TestContractVectors(t *testing.T) {
	if contentSHA(nil) != EmptySHA256 {
		t.Fatal("the empty-body hash differs from the contract")
	}
	if len(vectorBody) != 151 {
		t.Fatalf("the V2 body is %d bytes, want 151", len(vectorBody))
	}
	if got := contentSHA([]byte(vectorBody)); got != "ed5a6cd237f0e3edd3f2c8fbf96204ad56d3b20ec70002bb841305d8f7c1a31b" {
		t.Fatalf("V2 content hash = %s", got)
	}
	const key = "test-key-0123456789abcdef0123456789ab"
	cases := []struct {
		name, method, path string
		ts                 int64
		hash, want         string
	}{
		{"V1", "GET", "/api/gameserver/player?arma_id=6f1c2b7e-4b0a-4f1e-9c3d-2a5b8e7f9a10", 1796774400, EmptySHA256, "04a5e784828be05e0f38bbd6af748f08a3dbeb71d6566f75a049fe63263838d9"},
		{"V2", "POST", "/api/gameserver/report", 1796774430, "ed5a6cd237f0e3edd3f2c8fbf96204ad56d3b20ec70002bb841305d8f7c1a31b", "cf5f31997829968da9ea291c8bab54e81675977bf3e303f7bda9f567e8c13045"},
		{"V3", "GET", "/api/gameserver/player", 1796774460, EmptySHA256, "bc4194a75f4aba6855afc897975d03c788e5e4823c3926b8748721c039f7c4e6"},
	}
	for _, c := range cases {
		if got := Sign(key, "server-1", c.method, c.path, c.ts, c.hash); got != c.want {
			t.Errorf("%s: signature %s, want %s", c.name, got, c.want)
		}
	}
}

func TestCanonicalStringHasNoFinalLineFeed(t *testing.T) {
	want := "ll-verify/1\nserver-1\nGET\n/api/gameserver/player\n1796774460\n" + EmptySHA256
	if got := canonical("server-1", "GET", "/api/gameserver/player", 1796774460, EmptySHA256); got != want {
		t.Fatalf("canonical string %q, want %q", got, want)
	}
}
