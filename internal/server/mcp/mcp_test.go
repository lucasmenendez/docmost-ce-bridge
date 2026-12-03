package mcpserver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/middleware"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/version"
)

const (
	testSpace = "11111111-1111-1111-1111-111111111111"
	testPage  = "33333333-3333-3333-3333-333333333333"
	testToken = "mcp-token"
)

type fakeClient struct{}

func (fakeClient) Health(context.Context) error { return nil }
func (fakeClient) ListSpaces(context.Context, docmost.ListSpacesParams) (docmost.SpaceList, error) {
	return docmost.SpaceList{Items: []docmost.Space{{ID: testSpace, Name: "Engineering"}}}, nil
}
func (fakeClient) GetSpace(context.Context, string) (docmost.Space, error) {
	return docmost.Space{ID: testSpace, Name: "Engineering"}, nil
}
func (fakeClient) ListPages(context.Context, docmost.ListPagesParams) (docmost.PageList, error) {
	return docmost.PageList{}, nil
}
func (fakeClient) GetPage(context.Context, docmost.GetPageParams) (docmost.PageContent, error) {
	return docmost.PageContent{
		Page:    docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Doc"},
		Content: []byte(`"# Doc"`),
	}, nil
}
func (fakeClient) SearchPages(context.Context, docmost.SearchParams) (docmost.SearchResults, error) {
	return docmost.SearchResults{}, nil
}
func (fakeClient) CreatePage(context.Context, docmost.CreatePageParams) (docmost.Page, error) {
	return docmost.Page{ID: testPage, SpaceID: testSpace, Title: "New"}, nil
}
func (fakeClient) UpdatePage(context.Context, docmost.UpdatePageParams) (docmost.Page, error) {
	return docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Updated"}, nil
}

type headerTransport struct {
	base  http.RoundTripper
	token string
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(clone)
}

func TestMCPTools(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := bridge.New(fakeClient{}, bridge.Options{}, logger)
	handler := NewHTTPHandler(svc, version.Get(), Options{MaxBodySize: 1 << 20})

	sum := bridge.HashToken(testToken)
	auth := middleware.NewAuthenticator([]bridge.Credential{{
		ID:          "mcp",
		TokenSHA256: sum,
		Scopes:      []bridge.Scope{bridge.ScopeRead, bridge.ScopePagesWrite},
		AllSpaces:   true,
	}})
	httpServer := httptest.NewServer(auth.Middleware(handler))
	defer httpServer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             httpServer.URL,
		HTTPClient:           &http.Client{Transport: headerTransport{base: http.DefaultTransport, token: testToken}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := make(map[string]bool, len(tools.Tools))
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{"docmost_health", "list_spaces", "get_page", "search_pages", "create_page", "update_page"} {
		if !names[want] {
			t.Fatalf("missing tool %q", want)
		}
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_page",
		Arguments: map[string]any{"page_id": testPage},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if result.IsError {
		t.Fatalf("tool error: %+v", result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatal("structured content is nil")
	}

	bad, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_page",
		Arguments: map[string]any{"page_id": "not-a-uuid"},
	})
	if err != nil {
		t.Fatalf("CallTool invalid: %v", err)
	}
	if !bad.IsError {
		t.Fatal("expected tool error for invalid UUID")
	}
}
