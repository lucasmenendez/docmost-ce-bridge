package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

type docmostComment = docmost.Comment

func docmostPageContent(pageID, spaceID string) docmost.PageContent {
	return docmost.PageContent{Page: docmost.Page{ID: pageID, SpaceID: spaceID}}
}

func docmostCommentList(items []docmostComment) docmost.CommentList {
	return docmost.CommentList{Items: items}
}

func commentByID(t *testing.T, items []Comment, id string) Comment {
	t.Helper()
	for _, c := range items {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("comment %q not found in %d items", id, len(items))
	return Comment{}
}

func TestListPageCommentsChecksRealSpace(t *testing.T) {
	fake := &fakeClient{
		page:     docmostPageContent(pageB, spaceB),
		comments: docmostCommentList([]docmostComment{{ID: "c1", PageID: pageB, SpaceID: spaceB}}),
	}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	_, err := svc.ListPageComments(ctxWith(p), ListPageCommentsInput{PageID: pageB})
	if !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("err = %v, want ErrPageNotFound", err)
	}
	if fake.commentCalls != 0 {
		t.Fatalf("upstream comment calls = %d, want 0", fake.commentCalls)
	}
}

func TestListPageCommentsAuthorization(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	if _, err := svc.ListPageComments(ctxWith(Principal{ID: "writer", Scopes: []Scope{ScopePagesWrite}, AllSpaces: true}), ListPageCommentsInput{PageID: pageA}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("write-only principal err = %v, want ErrForbidden", err)
	}
	if _, err := svc.ListPageComments(context.Background(), ListPageCommentsInput{PageID: pageA}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("no principal err = %v, want ErrUnauthorized", err)
	}
}

func TestListPageCommentsValidatesInput(t *testing.T) {
	cases := []struct {
		name string
		in   ListPageCommentsInput
	}{
		{"invalid uuid", ListPageCommentsInput{PageID: "not-a-uuid"}},
		{"limit too high", ListPageCommentsInput{PageID: pageA, Limit: 101}},
		{"limit negative", ListPageCommentsInput{PageID: pageA, Limit: -1}},
		{"cursor too long", ListPageCommentsInput{PageID: pageA, Cursor: strings.Repeat("a", 2049)}},
		{"cursor control", ListPageCommentsInput{PageID: pageA, Cursor: "abc\x00def"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{page: docmostPageContent(pageA, spaceA)}
			svc := New(fake, Options{}, nil)
			_, err := svc.ListPageComments(ctxWith(readPrincipal()), tc.in)
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("err = %v, want ErrValidation", err)
			}
			if fake.commentCalls != 0 {
				t.Fatalf("upstream comment calls = %d, want 0", fake.commentCalls)
			}
		})
	}
}

func TestListPageCommentsFiltersForeignItems(t *testing.T) {
	fake := &fakeClient{
		page: docmostPageContent(pageA, spaceA),
		comments: docmostCommentList([]docmostComment{
			{ID: "keep-space", PageID: pageA, SpaceID: spaceA},
			{ID: "foreign-page", PageID: pageB, SpaceID: spaceA},
			{ID: "foreign-space", PageID: pageA, SpaceID: spaceB},
			{ID: "keep-empty-space", PageID: pageA},
		}),
	}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	list, err := svc.ListPageComments(ctxWith(p), ListPageCommentsInput{PageID: pageA})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if len(list.Items) != 2 {
		t.Fatalf("items = %d, want 2: %+v", len(list.Items), list.Items)
	}
	if got := list.Items[0].ID; got != "keep-space" {
		t.Fatalf("items[0] = %q, want keep-space", got)
	}
	if got := list.Items[1].ID; got != "keep-empty-space" {
		t.Fatalf("items[1] = %q, want keep-empty-space", got)
	}
}

func TestListPageCommentsPagination(t *testing.T) {
	fake := &fakeClient{
		page: docmostPageContent(pageA, spaceA),
		comments: docmost.CommentList{
			Items:      []docmost.Comment{{ID: "c1", PageID: pageA, SpaceID: spaceA}},
			HasMore:    true,
			NextCursor: "next-page",
		},
	}
	svc := New(fake, Options{}, nil)
	list, err := svc.ListPageComments(ctxWith(readPrincipal()), ListPageCommentsInput{PageID: pageA})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if fake.commentListParams.Limit != 50 {
		t.Fatalf("upstream limit = %d, want 50", fake.commentListParams.Limit)
	}
	if fake.commentListParams.PageID != pageA {
		t.Fatalf("upstream page = %q, want %q", fake.commentListParams.PageID, pageA)
	}
	if fake.commentListParams.Cursor != "" {
		t.Fatalf("upstream cursor = %q, want empty", fake.commentListParams.Cursor)
	}
	if list.HasMore == nil || !*list.HasMore {
		t.Fatalf("has_more = %v, want true", list.HasMore)
	}
	if list.NextCursor != "next-page" {
		t.Fatalf("next_cursor = %q, want next-page", list.NextCursor)
	}
}

func TestListPageCommentsMapping(t *testing.T) {
	created := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	edited := created.Add(time.Hour)
	resolved := created.Add(2 * time.Hour)
	parent := "parent-id"

	fake := &fakeClient{
		page: docmostPageContent(pageA, spaceA),
		comments: docmostCommentList([]docmostComment{
			{
				ID:         "root-resolved",
				PageID:     pageA,
				SpaceID:    spaceA,
				Type:       "inline",
				Selection:  "quote\nwith\ttabs\x00",
				Creator:    &docmost.CommentAuthor{ID: "u1", Name: "Ada"},
				ResolvedBy: &docmost.CommentAuthor{ID: "u2", Name: "Bob"},
				ResolvedAt: &resolved,
				CreatedAt:  &created,
				EditedAt:   &edited,
				Content:    json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}`),
			},
			{
				ID:      "root-open",
				PageID:  pageA,
				SpaceID: spaceA,
				Type:    "",
			},
			{
				ID:              "reply",
				PageID:          pageA,
				SpaceID:         spaceA,
				ParentCommentID: &parent,
				Type:            "page",
				ResolvedAt:      &resolved,
			},
		}),
	}
	svc := New(fake, Options{}, nil)
	list, err := svc.ListPageComments(ctxWith(readPrincipal()), ListPageCommentsInput{PageID: pageA})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}

	resolvedRoot := commentByID(t, list.Items, "root-resolved")
	if resolvedRoot.Type != CommentTypeInline {
		t.Fatalf("type = %q, want inline", resolvedRoot.Type)
	}
	if resolvedRoot.Resolved == nil || !*resolvedRoot.Resolved {
		t.Fatalf("resolved = %v, want true", resolvedRoot.Resolved)
	}
	if resolvedRoot.ResolvedBy == nil || resolvedRoot.ResolvedBy.Name != "Bob" {
		t.Fatalf("resolved_by = %+v, want Bob", resolvedRoot.ResolvedBy)
	}
	if resolvedRoot.Author == nil || resolvedRoot.Author.Name != "Ada" {
		t.Fatalf("author = %+v, want Ada", resolvedRoot.Author)
	}
	if resolvedRoot.Selection != "quote with tabs" {
		t.Fatalf("selection = %q, want %q", resolvedRoot.Selection, "quote with tabs")
	}
	if resolvedRoot.Text != "Hello" {
		t.Fatalf("text = %q, want Hello", resolvedRoot.Text)
	}
	if resolvedRoot.ResolvedAt == nil || !resolvedRoot.ResolvedAt.Equal(resolved) {
		t.Fatalf("resolved_at = %v, want %v", resolvedRoot.ResolvedAt, resolved)
	}
	if resolvedRoot.CreatedAt == nil || !resolvedRoot.CreatedAt.Equal(created) {
		t.Fatalf("created_at = %v, want %v", resolvedRoot.CreatedAt, created)
	}
	if resolvedRoot.EditedAt == nil || !resolvedRoot.EditedAt.Equal(edited) {
		t.Fatalf("edited_at = %v, want %v", resolvedRoot.EditedAt, edited)
	}

	openRoot := commentByID(t, list.Items, "root-open")
	if openRoot.Type != CommentTypePage {
		t.Fatalf("type = %q, want page", openRoot.Type)
	}
	if openRoot.Resolved == nil || *openRoot.Resolved {
		t.Fatalf("resolved = %v, want false", openRoot.Resolved)
	}
	if openRoot.ResolvedBy != nil {
		t.Fatalf("resolved_by = %+v, want nil", openRoot.ResolvedBy)
	}
	if openRoot.Author != nil {
		t.Fatalf("author = %+v, want nil", openRoot.Author)
	}

	reply := commentByID(t, list.Items, "reply")
	if reply.Resolved != nil {
		t.Fatalf("reply resolved = %v, want nil", reply.Resolved)
	}
	if reply.ResolvedBy != nil {
		t.Fatalf("reply resolved_by = %+v, want nil", reply.ResolvedBy)
	}
	if reply.ResolvedAt != nil {
		t.Fatalf("reply resolved_at = %v, want nil", reply.ResolvedAt)
	}
	if reply.ParentCommentID == nil || *reply.ParentCommentID != parent {
		t.Fatalf("parent = %v, want %q", reply.ParentCommentID, parent)
	}
}

func TestListPageCommentsContent(t *testing.T) {
	raw := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Body"}]}]}`)
	fake := &fakeClient{
		page: docmostPageContent(pageA, spaceA),
		comments: docmostCommentList([]docmostComment{
			{ID: "c1", PageID: pageA, SpaceID: spaceA, Content: raw},
		}),
	}
	svc := New(fake, Options{}, nil)

	without, err := svc.ListPageComments(ctxWith(readPrincipal()), ListPageCommentsInput{PageID: pageA})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if len(without.Items) != 1 || len(without.Items[0].Content) != 0 {
		t.Fatalf("content without flag = %q, want empty", without.Items[0].Content)
	}

	with, err := svc.ListPageComments(ctxWith(readPrincipal()), ListPageCommentsInput{PageID: pageA, IncludeContent: true})
	if err != nil {
		t.Fatalf("ListPageComments: %v", err)
	}
	if len(with.Items) != 1 || string(with.Items[0].Content) != string(raw) {
		t.Fatalf("content = %q, want %q", with.Items[0].Content, raw)
	}
}

func TestListPageCommentsUpstreamErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"forbidden", docmost.ErrForbidden, ErrForbidden},
		{"not found", docmost.ErrNotFound, ErrPageNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{
				page:       docmostPageContent(pageA, spaceA),
				commentErr: tc.err,
			}
			svc := New(fake, Options{}, nil)
			_, err := svc.ListPageComments(ctxWith(readPrincipal()), ListPageCommentsInput{PageID: pageA})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
