package docmost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testCommentPageID   = "22222222-2222-2222-2222-222222222222"
	testCommentSpaceID  = "11111111-1111-1111-1111-111111111111"
	testCommentRootID   = "01a24bfd-23ec-779e-b446-effe52043372"
	testCommentReplyID  = "01a24bfd-23ec-779e-b446-effe52043373"
	testCommentAuthorID = "44444444-4444-4444-4444-444444444444"
)

func TestListPageComments(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"items":[` +
				`{"id":"` + testCommentRootID + `","pageId":"` + testCommentPageID + `","spaceId":"` + testCommentSpaceID + `",` +
				`"parentCommentId":null,"type":"inline","selection":"Authentication",` +
				`"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"root"}]}]},` +
				`"creator":{"id":"` + testCommentAuthorID + `","name":"Reviewer","avatarUrl":null},` +
				`"resolvedBy":{"id":"` + testCommentAuthorID + `","name":"Reviewer","avatarUrl":"/avatar/x.png"},` +
				`"resolvedAt":"2026-12-06T10:00:00Z","createdAt":"2026-12-06T09:00:00Z","editedAt":null},` +
				`{"id":"` + testCommentReplyID + `","pageId":"` + testCommentPageID + `","spaceId":"` + testCommentSpaceID + `",` +
				`"parentCommentId":"` + testCommentRootID + `","type":"page","selection":null,` +
				`"content":{"type":"doc","content":[]},` +
				`"creator":{"id":"` + testCommentAuthorID + `","name":"Reviewer","avatarUrl":null},` +
				`"resolvedBy":null,"resolvedAt":null,"createdAt":"2026-12-06T09:05:00Z","editedAt":null}` +
				`],"meta":{"limit":10,"hasNextPage":true,"hasPrevPage":false,"nextCursor":"next","prevCursor":null}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	list, err := c.ListPageComments(context.Background(), ListPageCommentsParams{
		PageID: testCommentPageID,
		Limit:  10,
		Cursor: "cur",
	})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if payload["pageId"] != testCommentPageID || payload["cursor"] != "cur" || payload["limit"] != float64(10) {
		t.Fatalf("payload = %#v", payload)
	}
	if len(list.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(list.Items))
	}

	root := list.Items[0]
	if root.ID != testCommentRootID || root.PageID != testCommentPageID || root.SpaceID != testCommentSpaceID {
		t.Fatalf("root = %+v", root)
	}
	if root.ParentCommentID != nil {
		t.Fatalf("root parent = %v, want nil", *root.ParentCommentID)
	}
	if root.Type != "inline" || root.Selection != "Authentication" {
		t.Fatalf("root type/selection = %q/%q", root.Type, root.Selection)
	}
	if !json.Valid(root.Content) {
		t.Fatalf("root content is not valid JSON: %s", root.Content)
	}
	var doc struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(root.Content, &doc); err != nil || doc.Type != "doc" {
		t.Fatalf("root content = %s (err %v)", root.Content, err)
	}
	if root.Creator == nil || root.Creator.ID != testCommentAuthorID || root.Creator.Name != "Reviewer" {
		t.Fatalf("root creator = %+v", root.Creator)
	}
	if root.Creator.AvatarURL != "" {
		t.Fatalf("root creator avatar = %q, want empty for null", root.Creator.AvatarURL)
	}
	if root.ResolvedBy == nil || root.ResolvedBy.AvatarURL != "/avatar/x.png" {
		t.Fatalf("root resolved by = %+v", root.ResolvedBy)
	}
	if root.ResolvedAt == nil || root.ResolvedAt.UTC().Format("2006-01-02T15:04:05Z") != "2026-12-06T10:00:00Z" {
		t.Fatalf("root resolved at = %v", root.ResolvedAt)
	}

	reply := list.Items[1]
	if reply.ParentCommentID == nil || *reply.ParentCommentID != testCommentRootID {
		t.Fatalf("reply parent = %v, want %s", reply.ParentCommentID, testCommentRootID)
	}
	if reply.ResolvedBy != nil {
		t.Fatalf("reply resolved by = %+v, want nil", reply.ResolvedBy)
	}
	if reply.Selection != "" {
		t.Fatalf("reply selection = %q, want empty for null", reply.Selection)
	}
	if !list.HasMore || list.NextCursor != "next" {
		t.Fatalf("pagination = %+v", list)
	}
}

func TestListPageCommentsEnveloped(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"status":200,"data":{"items":` +
				`[{"id":"` + testCommentRootID + `","pageId":"` + testCommentPageID + `","parentCommentId":null,` +
				`"content":{"type":"doc"},"creator":null,"resolvedBy":null}],` +
				`"meta":{"limit":1,"hasNextPage":false,"hasPrevPage":false,"nextCursor":null,"prevCursor":null}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	list, err := c.ListPageComments(context.Background(), ListPageCommentsParams{
		PageID: testCommentPageID,
		Limit:  1,
	})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != testCommentRootID {
		t.Fatalf("items = %+v", list.Items)
	}
	if list.Items[0].Creator != nil || list.Items[0].ResolvedBy != nil {
		t.Fatalf("null author fields not preserved: %+v", list.Items[0])
	}
	if list.HasMore || list.NextCursor != "" {
		t.Fatalf("pagination = %+v", list)
	}
}

func TestListPageCommentsOmitsEmptyCursor(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"items":[],"meta":{"hasNextPage":false,"nextCursor":null}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.ListPageComments(context.Background(), ListPageCommentsParams{
		PageID: testCommentPageID,
		Limit:  5,
	}); err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if _, ok := payload["cursor"]; ok {
		t.Fatalf("payload contains cursor: %#v", payload)
	}
	if payload["pageId"] != testCommentPageID || payload["limit"] != float64(5) {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestListPageCommentsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			_, _ = w.Write([]byte(`{"items":[],"meta":{"hasNextPage":false,"nextCursor":null}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	list, err := c.ListPageComments(context.Background(), ListPageCommentsParams{PageID: testCommentPageID})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if list.Items == nil {
		t.Fatal("items = nil, want non-nil empty slice")
	}
	if len(list.Items) != 0 || list.HasMore || list.NextCursor != "" {
		t.Fatalf("list = %+v", list)
	}
}

func TestListPageCommentsErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   error
	}{
		{name: "forbidden", status: http.StatusForbidden, want: ErrForbidden},
		{name: "not found", status: http.StatusNotFound, want: ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case loginPath:
					http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
				case pageCommentsPath:
					w.WriteHeader(tc.status)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			c := newTestClient(t, srv.URL, 0)
			_, err := c.ListPageComments(context.Background(), ListPageCommentsParams{PageID: testCommentPageID})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestListPageCommentsInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			_, _ = w.Write([]byte(`not-json`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	_, err := c.ListPageComments(context.Background(), ListPageCommentsParams{PageID: testCommentPageID})
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("err = %v, want ErrProtocol", err)
	}
}

func TestListPageCommentsTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageCommentsPath:
			_, _ = w.Write(make([]byte, 128))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 64)
	_, err := c.ListPageComments(context.Background(), ListPageCommentsParams{PageID: testCommentPageID})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

const testCommentDoc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Thanks"}]}]}`

func TestGetComment(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case commentInfoPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"status":200,"data":{` +
				`"id":"` + testCommentRootID + `","pageId":"` + testCommentPageID + `",` +
				`"spaceId":"` + testCommentSpaceID + `","parentCommentId":null,"type":"page",` +
				`"content":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"root"}]}]},` +
				`"creator":{"id":"` + testCommentAuthorID + `","name":"Reviewer","avatarUrl":null},` +
				`"resolvedBy":null,"resolvedAt":null,"createdAt":"2026-12-06T09:00:00Z"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	comment, err := c.GetComment(context.Background(), testCommentRootID)
	if err != nil {
		t.Fatalf("GetComment: %v", err)
	}
	if payload["commentId"] != testCommentRootID {
		t.Fatalf("payload = %#v", payload)
	}
	if comment.ID != testCommentRootID || comment.PageID != testCommentPageID || comment.SpaceID != testCommentSpaceID {
		t.Fatalf("comment = %+v", comment)
	}
	if comment.ParentCommentID != nil {
		t.Fatalf("parent = %v, want nil", *comment.ParentCommentID)
	}
	if comment.Type != "page" {
		t.Fatalf("type = %q, want page", comment.Type)
	}
	var doc struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(comment.Content, &doc); err != nil || doc.Type != "doc" {
		t.Fatalf("content = %s (err %v)", comment.Content, err)
	}
	if comment.Creator == nil || comment.Creator.Name != "Reviewer" {
		t.Fatalf("creator = %+v", comment.Creator)
	}
	if comment.ResolvedBy != nil {
		t.Fatalf("resolved by = %+v, want nil", comment.ResolvedBy)
	}
}

func TestGetCommentNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case commentInfoPath:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	_, err := c.GetComment(context.Background(), testCommentRootID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestCreateComment(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case commentCreatePath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"status":200,"data":{` +
				`"id":"` + testCommentReplyID + `","pageId":"` + testCommentPageID + `",` +
				`"spaceId":"` + testCommentSpaceID + `","parentCommentId":"` + testCommentRootID + `",` +
				`"type":"page","content":{"type":"doc","content":[]},` +
				`"creator":{"id":"` + testCommentAuthorID + `","name":"Bridge Verifier","avatarUrl":null},` +
				`"resolvedBy":null,"resolvedAt":null,"createdAt":"2026-12-06T09:05:00Z"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	comment, err := c.CreateComment(context.Background(), CreateCommentParams{
		PageID:          testCommentPageID,
		ParentCommentID: testCommentRootID,
		Content:         testCommentDoc,
		Type:            "page",
	})
	if err != nil {
		t.Fatalf("CreateComment: %v", err)
	}
	if payload["pageId"] != testCommentPageID || payload["parentCommentId"] != testCommentRootID || payload["type"] != "page" {
		t.Fatalf("payload = %#v", payload)
	}
	if _, ok := payload["content"].(string); !ok {
		t.Fatalf("content = %#v, want JSON string", payload["content"])
	}
	if payload["content"] != testCommentDoc {
		t.Fatalf("content = %v, want %s", payload["content"], testCommentDoc)
	}
	if comment.ID != testCommentReplyID || comment.PageID != testCommentPageID {
		t.Fatalf("comment = %+v", comment)
	}
	if comment.ParentCommentID == nil || *comment.ParentCommentID != testCommentRootID {
		t.Fatalf("parent = %v, want %s", comment.ParentCommentID, testCommentRootID)
	}
	if comment.Creator == nil || comment.Creator.Name != "Bridge Verifier" {
		t.Fatalf("creator = %+v", comment.Creator)
	}
	if !json.Valid(comment.Content) {
		t.Fatalf("content = %s, want valid JSON", comment.Content)
	}
}

func TestCreateCommentContentIsString(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case commentCreatePath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":"` + testCommentReplyID + `"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.CreateComment(context.Background(), CreateCommentParams{
		PageID:          testCommentPageID,
		ParentCommentID: testCommentRootID,
		Content:         testCommentDoc,
		Type:            "page",
	}); err != nil {
		t.Fatalf("CreateComment: %v", err)
	}
	if got := reflect.TypeOf(payload["content"]); got != reflect.TypeOf("") {
		t.Fatalf("content type = %v, want %v", got, reflect.TypeOf(""))
	}
}

func TestCreateCommentErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   error
	}{
		{name: "forbidden", status: http.StatusForbidden, want: ErrForbidden},
		{name: "not found", status: http.StatusNotFound, want: ErrNotFound},
		{name: "invalid", status: http.StatusUnprocessableEntity, want: ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case loginPath:
					http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
				case commentCreatePath:
					w.WriteHeader(tc.status)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			c := newTestClient(t, srv.URL, 0)
			_, err := c.CreateComment(context.Background(), CreateCommentParams{
				PageID:          testCommentPageID,
				ParentCommentID: testCommentRootID,
				Content:         testCommentDoc,
				Type:            "page",
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestCreateCommentContextCancellationIsOutcomeUnknown(t *testing.T) {
	release := make(chan struct{})
	var creates atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		if r.URL.Path == commentCreatePath {
			creates.Add(1)
			<-release
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	defer close(release)

	c := newTestClient(t, srv.URL, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := c.CreateComment(ctx, CreateCommentParams{
		PageID:          testCommentPageID,
		ParentCommentID: testCommentRootID,
		Content:         testCommentDoc,
		Type:            "page",
	})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
	if errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ambiguous outcome rather than read timeout", err)
	}
	if got := creates.Load(); got != 1 {
		t.Fatalf("create requests = %d, want 1", got)
	}
}
