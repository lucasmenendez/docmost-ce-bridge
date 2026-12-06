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

const (
	commentA = "55555555-5555-5555-5555-555555555555"
	commentB = "66666666-6666-6666-6666-666666666666"
)

func rootComment(pageID, spaceID string) docmost.Comment {
	return docmost.Comment{
		ID:      commentA,
		PageID:  pageID,
		SpaceID: spaceID,
		Creator: &docmost.CommentAuthor{ID: "u1", Name: "Ada"},
		Content: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Parent"}]}]}`),
	}
}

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

func TestReplyToCommentRequiresWrite(t *testing.T) {
	fake := &fakeClient{comment: rootComment(pageA, spaceA), page: docmostPageContent(pageA, spaceA)}
	in := ReplyToCommentInput{CommentID: commentA, Text: "Thanks"}

	if _, err := New(fake, Options{}, nil).ReplyToComment(ctxWith(readPrincipal()), in); !errors.Is(err, ErrForbidden) {
		t.Fatalf("read token err = %v, want ErrForbidden", err)
	}
	if _, err := New(fake, Options{}, nil).ReplyToComment(context.Background(), in); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("no principal err = %v, want ErrUnauthorized", err)
	}
	if _, err := New(fake, Options{ReadOnly: true}, nil).ReplyToComment(ctxWith(writePrincipal()), in); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only err = %v, want ErrReadOnly", err)
	}
	if fake.createCommentCalls != 0 {
		t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
	}
}

func TestReplyToCommentValidatesText(t *testing.T) {
	blocks := make([]string, 501)
	for i := range blocks {
		blocks[i] = "paragraph"
	}
	cases := []struct {
		name string
		in   ReplyToCommentInput
	}{
		{"invalid comment id", ReplyToCommentInput{CommentID: "not-a-uuid", Text: "Thanks"}},
		{"empty text", ReplyToCommentInput{CommentID: commentA}},
		{"blank text", ReplyToCommentInput{CommentID: commentA, Text: " \n\t\n "}},
		{"too long", ReplyToCommentInput{CommentID: commentA, Text: strings.Repeat("a", 10001)}},
		{"control character", ReplyToCommentInput{CommentID: commentA, Text: "hello\x00world"}},
		{"too many blocks", ReplyToCommentInput{CommentID: commentA, Text: strings.Join(blocks, "\n\n")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{comment: rootComment(pageA, spaceA), page: docmostPageContent(pageA, spaceA)}
			svc := New(fake, Options{}, nil)
			_, err := svc.ReplyToComment(ctxWith(writePrincipal()), tc.in)
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("err = %v, want ErrValidation", err)
			}
			if fake.getCommentID != "" {
				t.Fatalf("GetComment called with %q, want no upstream call", fake.getCommentID)
			}
			if fake.createCommentCalls != 0 {
				t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
			}
		})
	}
}

func TestReplyToCommentRejectsReplyParent(t *testing.T) {
	parent := rootComment(pageA, spaceA)
	parent.ParentCommentID = stringPtr(commentB)
	fake := &fakeClient{comment: parent, page: docmostPageContent(pageA, spaceA)}
	svc := New(fake, Options{}, nil)
	_, err := svc.ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
	if fake.createCommentCalls != 0 {
		t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
	}
}

func TestReplyToCommentChecksRealSpace(t *testing.T) {
	limited := Principal{ID: "limited", Scopes: []Scope{ScopeRead, ScopePagesWrite}, AllowedSpaces: []string{spaceA}}

	t.Run("page in another space", func(t *testing.T) {
		fake := &fakeClient{comment: rootComment(pageB, spaceB), page: docmostPageContent(pageB, spaceB)}
		_, err := New(fake, Options{}, nil).ReplyToComment(ctxWith(limited), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
		if !errors.Is(err, ErrCommentNotFound) {
			t.Fatalf("err = %v, want ErrCommentNotFound", err)
		}
		if fake.createCommentCalls != 0 {
			t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
		}
	})

	t.Run("parent space differs from page", func(t *testing.T) {
		fake := &fakeClient{comment: rootComment(pageA, spaceB), page: docmostPageContent(pageA, spaceA)}
		_, err := New(fake, Options{}, nil).ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
		if !errors.Is(err, ErrCommentNotFound) {
			t.Fatalf("err = %v, want ErrCommentNotFound", err)
		}
		if fake.createCommentCalls != 0 {
			t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
		}
	})
}

func TestReplyToCommentParentNotFound(t *testing.T) {
	fake := &fakeClient{page: docmostPageContent(pageA, spaceA), getCommentErr: docmost.ErrNotFound}
	svc := New(fake, Options{}, nil)
	_, err := svc.ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
	if !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("err = %v, want ErrCommentNotFound", err)
	}
	if fake.createCommentCalls != 0 {
		t.Fatalf("create calls = %d, want 0", fake.createCommentCalls)
	}
}

func TestReplyToCommentSuccess(t *testing.T) {
	parentID := commentA
	fake := &fakeClient{
		comment: rootComment(pageA, spaceA),
		page:    docmostPageContent(pageA, spaceA),
		createdComment: docmost.Comment{
			ID:              commentB,
			PageID:          pageA,
			SpaceID:         spaceA,
			ParentCommentID: &parentID,
			Type:            "page",
			Creator:         &docmost.CommentAuthor{ID: "u2", Name: "Bridge"},
			Content:         json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Thanks"},{"type":"hardBreak"},{"type":"text","text":"for the update"}]}]}`),
		},
	}
	svc := New(fake, Options{}, nil)
	got, err := svc.ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks\nfor the update"})
	if err != nil {
		t.Fatalf("ReplyToComment: %v", err)
	}
	if fake.getCommentID != commentA {
		t.Fatalf("GetComment id = %q, want %q", fake.getCommentID, commentA)
	}
	if fake.createCommentCalls != 1 {
		t.Fatalf("create calls = %d, want 1", fake.createCommentCalls)
	}
	params := fake.createCommentParams
	if params.PageID != pageA {
		t.Fatalf("create page_id = %q, want %q", params.PageID, pageA)
	}
	if params.ParentCommentID != commentA {
		t.Fatalf("create parent_comment_id = %q, want %q", params.ParentCommentID, commentA)
	}
	if params.Type != "page" {
		t.Fatalf("create type = %q, want page", params.Type)
	}
	var doc pmWriteNode
	if err := json.Unmarshal([]byte(params.Content), &doc); err != nil {
		t.Fatalf("content is not a JSON object string: %v", err)
	}
	if doc.Type != "doc" || len(doc.Content) != 1 || doc.Content[0].Type != "paragraph" {
		t.Fatalf("content doc = %+v, want one paragraph", doc)
	}
	inline := doc.Content[0].Content
	if len(inline) != 3 || inline[1].Type != "hardBreak" || inline[0].Text != "Thanks" || inline[2].Text != "for the update" {
		t.Fatalf("inline content = %+v, want text, hardBreak, text", inline)
	}

	if got.ID != commentB {
		t.Fatalf("id = %q, want %q", got.ID, commentB)
	}
	if got.ParentCommentID == nil || *got.ParentCommentID != commentA {
		t.Fatalf("parent_comment_id = %v, want %q", got.ParentCommentID, commentA)
	}
	if got.Resolved != nil {
		t.Fatalf("resolved = %v, want nil", got.Resolved)
	}
	if got.Author == nil || got.Author.Name != "Bridge" {
		t.Fatalf("author = %+v, want Bridge", got.Author)
	}
	if got.Text != "Thanks\nfor the update" {
		t.Fatalf("text = %q, want projected created content", got.Text)
	}
}

func TestReplyToCommentRejectsMismatchedCreate(t *testing.T) {
	parentID := commentA
	cases := []struct {
		name    string
		created docmost.Comment
	}{
		{"wrong page", docmost.Comment{ID: commentB, PageID: pageB, ParentCommentID: &parentID}},
		{"missing parent", docmost.Comment{ID: commentB, PageID: pageA}},
		{"wrong parent", docmost.Comment{ID: commentB, PageID: pageA, ParentCommentID: stringPtr(commentB)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{
				comment:        rootComment(pageA, spaceA),
				page:           docmostPageContent(pageA, spaceA),
				createdComment: tc.created,
			}
			_, err := New(fake, Options{}, nil).ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
			if !errors.Is(err, ErrUpstream) {
				t.Fatalf("err = %v, want ErrUpstream", err)
			}
		})
	}
}

func TestReplyToCommentUpstreamErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"forbidden", docmost.ErrForbidden, ErrForbidden},
		{"not found", docmost.ErrNotFound, ErrCommentNotFound},
		{"invalid", docmost.ErrInvalid, ErrValidation},
		{"conflict", docmost.ErrConflict, ErrConflict},
		{"outcome unknown", docmost.ErrOutcomeUnknown, ErrOutcomeUnknown},
		{"timeout", docmost.ErrTimeout, ErrTimeout},
		{"upstream", docmost.ErrUpstream, ErrUpstream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{
				comment:          rootComment(pageA, spaceA),
				page:             docmostPageContent(pageA, spaceA),
				createCommentErr: tc.err,
			}
			_, err := New(fake, Options{}, nil).ReplyToComment(ctxWith(writePrincipal()), ReplyToCommentInput{CommentID: commentA, Text: "Thanks"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}
