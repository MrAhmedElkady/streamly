package feature

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"streamly/app/facades"
	"streamly/tests"
)

// TestOpenAPICoversEveryRoute fails when a route under /api/v1 is registered
// but missing from docs/api/openapi.yaml, or documented but gone.
// Regenerate with: python3 tools/openapi/generate.py
func TestOpenAPICoversEveryRoute(t *testing.T) {
	_ = tests.TestCase{} // boots the application (routes registered)
	raw, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(raw), "\n") // skip the generated-file comment
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(body), &spec); err != nil {
		t.Fatalf("openapi.yaml is not the generated JSON form: %v", err)
	}
	documented := map[string]bool{}
	for p, ops := range spec.Paths {
		for verb := range ops {
			documented[strings.ToUpper(verb)+" "+p] = true
		}
	}
	registered := map[string]bool{}
	for _, r := range facades.Route().GetRoutes() {
		p := "/" + strings.TrimPrefix(r.Path, "/")
		if !strings.HasPrefix(p, "/api/v1/") {
			continue
		}
		for _, m := range strings.Split(r.Method, "|") {
			if m == "HEAD" || m == "OPTIONS" {
				continue
			}
			registered[m+" "+strings.TrimPrefix(p, "/api/v1")] = true
		}
	}
	for k := range registered {
		if !documented[k] {
			t.Errorf("route not in openapi.yaml: %s", k)
		}
	}
	for k := range documented {
		if !registered[k] {
			t.Errorf("openapi.yaml documents a route that does not exist: %s", k)
		}
	}
}
