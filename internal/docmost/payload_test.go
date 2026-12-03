package docmost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type payloadRecorder struct {
	mu       sync.Mutex
	payloads map[string]map[string]any
}

func newPayloadServer(t *testing.T) (*payloadRecorder, *Client) {
	t.Helper()
	rec := &payloadRecorder{payloads: make(map[string]map[string]any)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			_, _ = w.Write([]byte(`{}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec.mu.Lock()
		rec.payloads[r.URL.Path] = body
		rec.mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	c := newTestClient(t, srv.URL, 0)
	return rec, c
}

func (r *payloadRecorder) get(t *testing.T, path string) map[string]any {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.payloads[path]
	if !ok {
		t.Fatalf("no payload recorded for %s", path)
	}
	return p
}

func TestListPagesPayload(t *testing.T) {
	rec, c := newPayloadServer(t)

	if _, err := c.ListPages(context.Background(), ListPagesParams{SpaceID: "space-1", Limit: 10}); err != nil {
		t.Fatal(err)
	}
	roots := rec.get(t, sidebarPagesPath)
	if roots["spaceId"] != "space-1" {
		t.Fatalf("root payload = %v", roots)
	}
	if _, ok := roots["pageId"]; ok {
		t.Fatalf("root payload must not include pageId: %v", roots)
	}

	if _, err := c.ListPages(context.Background(), ListPagesParams{SpaceID: "space-1", ParentPageID: "page-1"}); err != nil {
		t.Fatal(err)
	}
	children := rec.get(t, sidebarPagesPath)
	if children["pageId"] != "page-1" {
		t.Fatalf("children payload = %v", children)
	}
	if _, ok := children["spaceId"]; ok {
		t.Fatalf("children payload must not include spaceId: %v", children)
	}
}

func TestCreatePagePayload(t *testing.T) {
	rec, c := newPayloadServer(t)
	if _, err := c.CreatePage(context.Background(), CreatePageParams{
		SpaceID: "space-1",
		Title:   "Title",
		Content: "Body",
	}); err != nil {
		t.Fatal(err)
	}
	payload := rec.get(t, pageCreatePath)
	if payload["format"] != "markdown" {
		t.Fatalf("format = %v", payload["format"])
	}
	if _, ok := payload["parentPageId"]; ok {
		t.Fatalf("parentPageId should be omitted: %v", payload)
	}
}

func TestUpdatePagePayloadOmitsAbsentFields(t *testing.T) {
	rec, c := newPayloadServer(t)
	title := "New"
	if _, err := c.UpdatePage(context.Background(), UpdatePageParams{PageID: "page-1", Title: &title}); err != nil {
		t.Fatal(err)
	}
	payload := rec.get(t, pageUpdatePath)
	if payload["title"] != "New" {
		t.Fatalf("title = %v", payload["title"])
	}
	if _, ok := payload["content"]; ok {
		t.Fatalf("content should be omitted: %v", payload)
	}
}

func TestSearchPayloadIncludesSpace(t *testing.T) {
	rec, c := newPayloadServer(t)
	if _, err := c.SearchPages(context.Background(), SearchParams{Query: "q", SpaceID: "space-1"}); err != nil {
		t.Fatal(err)
	}
	payload := rec.get(t, searchPath)
	if payload["spaceId"] != "space-1" {
		t.Fatalf("payload = %v", payload)
	}
}
