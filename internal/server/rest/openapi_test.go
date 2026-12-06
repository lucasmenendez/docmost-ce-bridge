package rest

import (
	"bytes"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestAPIRoutesMatchOpenAPI verifies that every REST route under /bridge/v1 is
// documented and that the document declares no API route the handler lacks.
// /health/* and /mcp are served by internal/server, not rest.Register, so they
// are excluded from both sides.
func TestAPIRoutesMatchOpenAPI(t *testing.T) {
	h := &Handler{}
	served := make(map[string]bool)
	for _, rt := range h.routes() {
		if strings.HasPrefix(rt.pattern, "/bridge/v1") {
			served[rt.method+" "+rt.pattern] = true
		}
	}

	documented := documentedAPIRoutes(t, openAPISpec)

	if !maps.Equal(served, documented) {
		t.Fatalf("REST routes and openapi.yaml differ\nserved:     %v\ndocumented: %v",
			slices.Sorted(maps.Keys(served)), slices.Sorted(maps.Keys(documented)))
	}
}

// documentedAPIRoutes reads only the /bridge/v1 path keys (2-space indent) and
// their HTTP methods (4-space indent) from the embedded document.
func documentedAPIRoutes(t *testing.T, spec []byte) map[string]bool {
	t.Helper()
	routes := make(map[string]bool)
	inPaths := false
	current := ""
	for n, line := range strings.Split(string(spec), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		key := strings.TrimSpace(line)
		if indent == 0 {
			inPaths = key == "paths:"
			current = ""
			continue
		}
		if !inPaths {
			continue
		}
		switch indent {
		case 2:
			if !strings.HasPrefix(key, "/") {
				t.Fatalf("openapi.yaml:%d: unexpected key %q under paths", n+1, key)
			}
			current = strings.TrimSuffix(key, ":")
		case 4:
			method, _, ok := strings.Cut(key, ":")
			if !ok {
				t.Fatalf("openapi.yaml:%d: malformed method key %q", n+1, key)
			}
			if !strings.HasPrefix(current, "/bridge/v1") {
				continue
			}
			switch method {
			case "get", "post", "put", "patch", "delete":
				routes[strings.ToUpper(method)+" "+current] = true
			default:
				t.Fatalf("openapi.yaml:%d: unexpected method %q for %s", n+1, method, current)
			}
		}
	}
	return routes
}

// TestAPIRouteCount guards against registering routes without documentation
// review: update this count together with routes() and openapi.yaml.
func TestAPIRouteCount(t *testing.T) {
	h := &Handler{}
	if got := len(h.routes()); got != 14 {
		t.Fatalf("len(routes()) = %d, want 14", got)
	}
}

// TestDocsOpenAPISynced keeps docs/openapi.yaml identical to the embedded spec.
func TestDocsOpenAPISynced(t *testing.T) {
	docs, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatalf("read docs/openapi.yaml: %v", err)
	}
	if !bytes.Equal(docs, openAPISpec) {
		t.Fatalf("docs/openapi.yaml is out of sync with internal/server/rest/openapi.yaml; run make openapi")
	}
}
