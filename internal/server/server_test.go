package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/middleware"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/server/rest"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/version"
)

const (
	testSpace = "11111111-1111-1111-1111-111111111111"
	testPage  = "33333333-3333-3333-3333-333333333333"
	testToken = "test-token"
)

type fakeClient struct {
	spaces         docmost.SpaceList
	page           docmost.PageContent
	attachments    docmost.AttachmentList
	attachment     docmost.Attachment
	attachmentFile docmost.AttachmentFile
	comments       docmost.CommentList
	comment        docmost.Comment
	createdComment docmost.Comment
	uploaded       docmost.Attachment
	uploadErr      error
	err            error
}

func (f *fakeClient) Health(context.Context) error { return f.err }
func (f *fakeClient) ListSpaces(context.Context, docmost.ListSpacesParams) (docmost.SpaceList, error) {
	return f.spaces, f.err
}
func (f *fakeClient) GetSpace(context.Context, string) (docmost.Space, error) {
	return docmost.Space{ID: testSpace, Name: "Engineering"}, f.err
}
func (f *fakeClient) ListPages(context.Context, docmost.ListPagesParams) (docmost.PageList, error) {
	return docmost.PageList{}, f.err
}
func (f *fakeClient) GetPage(context.Context, docmost.GetPageParams) (docmost.PageContent, error) {
	return f.page, f.err
}
func (f *fakeClient) SearchPages(context.Context, docmost.SearchParams) (docmost.SearchResults, error) {
	return docmost.SearchResults{}, f.err
}
func (f *fakeClient) CreatePage(context.Context, docmost.CreatePageParams) (docmost.Page, error) {
	return docmost.Page{ID: testPage, SpaceID: testSpace, Title: "New"}, f.err
}
func (f *fakeClient) UpdatePage(context.Context, docmost.UpdatePageParams) (docmost.Page, error) {
	return docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Updated"}, f.err
}
func (f *fakeClient) ListPageAttachments(context.Context, docmost.ListPageAttachmentsParams) (docmost.AttachmentList, error) {
	return f.attachments, f.err
}
func (f *fakeClient) GetAttachmentInfo(context.Context, string) (docmost.Attachment, error) {
	return f.attachment, f.err
}
func (f *fakeClient) DownloadAttachment(context.Context, docmost.DownloadAttachmentParams) (docmost.AttachmentFile, error) {
	return f.attachmentFile, f.err
}
func (f *fakeClient) ListPageComments(context.Context, docmost.ListPageCommentsParams) (docmost.CommentList, error) {
	return f.comments, f.err
}
func (f *fakeClient) GetComment(context.Context, string) (docmost.Comment, error) {
	return f.comment, f.err
}
func (f *fakeClient) CreateComment(context.Context, docmost.CreateCommentParams) (docmost.Comment, error) {
	return f.createdComment, f.err
}
func (f *fakeClient) UploadAttachment(context.Context, docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	return f.uploaded, f.uploadErr
}

func newTestServer(t *testing.T) (*httptest.Server, *fakeClient) {
	t.Helper()
	return newTestServerWithFake(t, &fakeClient{
		spaces: docmost.SpaceList{Items: []docmost.Space{{ID: testSpace, Name: "Engineering"}}},
		page: docmost.PageContent{
			Page:    docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Doc"},
			Content: []byte(`"# Doc"`),
		},
	}, bridge.ScopeRead, bridge.ScopePagesWrite)
}

// newTestServerWithScopes builds a server whose only credential carries scopes.
func newTestServerWithScopes(t *testing.T, scopes ...bridge.Scope) *httptest.Server {
	t.Helper()
	fake := &fakeClient{
		spaces: docmost.SpaceList{Items: []docmost.Space{{ID: testSpace, Name: "Engineering"}}},
		page: docmost.PageContent{
			Page:    docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Doc"},
			Content: []byte(`"# Doc"`),
		},
	}
	ts, _ := newTestServerWithFake(t, fake, scopes...)
	return ts
}

func newTestServerWithFake(t *testing.T, fake *fakeClient, scopes ...bridge.Scope) (*httptest.Server, *fakeClient) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := bridge.New(fake, bridge.Options{}, logger)
	restHandler := rest.NewHandler(svc, rest.Options{
		MaxBodySize: 1 << 20,
		Version:     version.Get(),
		Features:    rest.Features{REST: true},
	})
	sum := bridge.HashToken(testToken)
	auth := middleware.NewAuthenticator([]bridge.Credential{{
		ID:          "test",
		TokenSHA256: sum,
		Scopes:      scopes,
		AllSpaces:   true,
	}})
	srv := New(Options{
		AllowedHosts:  []string{"127.0.0.1"},
		RateLimit:     120,
		RateBurst:     20,
		MaxConcurrent: 4,
		EnableREST:    true,
		Auth:          auth.Middleware,
		ReadyCheck:    fake.Health,
	}, logger, restHandler, nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, fake
}

func request(t *testing.T, ts *httptest.Server, method, path, body string, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestHealthLiveIsPublic(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/health/live", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestReadyUsesUpstreamCheck(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/health/ready", "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestAPIRequiresToken(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/spaces", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestListSpaces(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/spaces", "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), testSpace) {
		t.Fatalf("body = %s", body)
	}
}

func TestHostIsValidated(t *testing.T) {
	ts, _ := newTestServer(t)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/bridge/v1/spaces", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}

func TestUnknownJSONFieldRejected(t *testing.T) {
	ts, _ := newTestServer(t)
	body := `{"space_id":"` + testSpace + `","title":"T","unexpected":true}`
	resp := request(t, ts, http.MethodPost, "/bridge/v1/pages", body, testToken)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestInvalidUUIDRejected(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/not-a-uuid", "", testToken)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestCreatePage(t *testing.T) {
	ts, _ := newTestServer(t)
	body := `{"space_id":"` + testSpace + `","title":"New","content":"# New"}`
	resp := request(t, ts, http.MethodPost, "/bridge/v1/pages", body, testToken)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
}

func TestOpenAPIServed(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/openapi.yaml", "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "yaml") {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestUnknownEndpointIsJSON(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/nope", "", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
}

const testAttachment = "01a24bfd-23ec-779e-b446-effe52043372"

func ptr(value string) *string { return &value }

func TestListAttachments(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.attachments = docmost.AttachmentList{
		Items: []docmost.Attachment{{
			ID:       testAttachment,
			FileName: "shot.png",
			PageID:   ptr(testPage),
			SpaceID:  ptr(testSpace),
			MIMEType: ptr("image/png"),
		}},
		NextCursor: "next",
	}
	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"/attachments", "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "shot.png") || !strings.Contains(string(body), `"next_cursor":"next"`) {
		t.Fatalf("body = %s", body)
	}
}

func TestGetAttachment(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.attachment = docmost.Attachment{
		ID:       testAttachment,
		FileName: "shot.png",
		PageID:   ptr(testPage),
		SpaceID:  ptr(testSpace),
		MIMEType: ptr("image/png"),
	}
	fake.attachmentFile = docmost.AttachmentFile{Data: []byte("png")}
	resp := request(t, ts, http.MethodGet, "/bridge/v1/attachments/"+testAttachment, "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "image/png" {
		t.Fatalf("content-type = %q", got)
	}
	if got := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "inline") {
		t.Fatalf("content-disposition = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("nosniff = %q", got)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "png" {
		t.Fatalf("body = %q", body)
	}
}

func TestGetAttachmentUnsupportedMIME(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.attachment = docmost.Attachment{
		ID:       testAttachment,
		FileName: "run.js",
		PageID:   ptr(testPage),
		SpaceID:  ptr(testSpace),
		MIMEType: ptr("application/javascript"),
	}
	resp := request(t, ts, http.MethodGet, "/bridge/v1/attachments/"+testAttachment, "", testToken)
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "unsupported_media_type") {
		t.Fatalf("body = %s", body)
	}
}

func TestGetAttachmentInvalidUUID(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/attachments/not-a-uuid", "", testToken)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

func TestGetAttachmentTooLarge(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.err = docmost.ErrTooLarge
	resp := request(t, ts, http.MethodGet, "/bridge/v1/attachments/"+testAttachment, "", testToken)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
}

func TestGetPageIncludeAttachments(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.attachments = docmost.AttachmentList{Items: []docmost.Attachment{{
		ID:       testAttachment,
		FileName: "shot.png",
		PageID:   ptr(testPage),
		SpaceID:  ptr(testSpace),
		MIMEType: ptr("image/png"),
	}}}
	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"?include_attachments=true", "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `"attachments"`) || !strings.Contains(string(body), "shot.png") {
		t.Fatalf("body = %s", body)
	}
}

func TestInvalidIncludeAttachments(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"?include_attachments=maybe", "", testToken)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

const (
	testComment      = "0192f0c4-0000-7000-8000-000000000001"
	testCommentReply = "0192f0c5-0000-7000-8000-000000000002"
	testCommentUser  = "0192f0a1-0000-7000-8000-000000000003"
)

func commentFixture() docmost.CommentList {
	return docmost.CommentList{
		Items: []docmost.Comment{
			{
				ID:        testComment,
				PageID:    testPage,
				Type:      "inline",
				Content:   json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Should this mention SSO?"}]}]}`),
				Selection: "Authentication",
				Creator:   &docmost.CommentAuthor{ID: testCommentUser, Name: "Ada Lovelace"},
			},
			{
				ID:              testCommentReply,
				PageID:          testPage,
				ParentCommentID: ptr(testComment),
				Type:            "inline",
				Content:         json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Yes, and link the setup guide."}]}]}`),
				Creator:         &docmost.CommentAuthor{ID: testCommentUser, Name: "Grace Hopper"},
			},
		},
		HasMore:    true,
		NextCursor: "next",
	}
}

func TestListComments(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.comments = commentFixture()

	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"/comments", "", testToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)

	var got struct {
		OK   bool `json:"ok"`
		Data struct {
			Items []struct {
				ID              string  `json:"id"`
				ParentCommentID *string `json:"parent_comment_id"`
				Text            string  `json:"text"`
				Selection       string  `json:"selection"`
				Resolved        *bool   `json:"resolved"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
			HasMore    *bool  `json:"has_more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if !got.OK || len(got.Data.Items) != 2 {
		t.Fatalf("body = %s", body)
	}
	root := got.Data.Items[0]
	if root.Text != "Should this mention SSO?" || root.Selection != "Authentication" {
		t.Fatalf("root = %+v", root)
	}
	if root.Resolved == nil || *root.Resolved {
		t.Fatalf("root resolved = %v, want false", root.Resolved)
	}
	reply := got.Data.Items[1]
	if reply.ParentCommentID == nil || *reply.ParentCommentID != testComment {
		t.Fatalf("reply parent_comment_id = %v, want %s", reply.ParentCommentID, testComment)
	}
	if reply.Resolved != nil {
		t.Fatalf("reply resolved = %v, want null", *reply.Resolved)
	}
	if got.Data.NextCursor != "next" || got.Data.HasMore == nil || !*got.Data.HasMore {
		t.Fatalf("pagination = %q %v", got.Data.NextCursor, got.Data.HasMore)
	}
	if !strings.Contains(string(body), `"resolved":null`) {
		t.Fatalf("body lacks null resolved reply: %s", body)
	}
}

func TestListCommentsIncludeContent(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.comments = commentFixture()
	base := "/bridge/v1/pages/" + testPage + "/comments"

	without := request(t, ts, http.MethodGet, base, "", testToken)
	if without.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", without.StatusCode)
	}
	body, _ := io.ReadAll(without.Body)
	if strings.Contains(string(body), `"content"`) {
		t.Fatalf("content present without include_content: %s", body)
	}

	with := request(t, ts, http.MethodGet, base+"?include_content=true", "", testToken)
	if with.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", with.StatusCode)
	}
	body, _ = io.ReadAll(with.Body)
	if !strings.Contains(string(body), `"content"`) {
		t.Fatalf("content missing with include_content: %s", body)
	}
}

func TestListCommentsNotFound(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.err = docmost.ErrNotFound

	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"/comments", "", testToken)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "page_not_found") {
		t.Fatalf("body = %s", body)
	}
}

func TestListCommentsInvalidParams(t *testing.T) {
	for _, query := range []string{"limit=abc", "limit=101", "include_content=maybe"} {
		t.Run(query, func(t *testing.T) {
			ts, _ := newTestServer(t)
			resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/"+testPage+"/comments?"+query, "", testToken)
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestListCommentsInvalidUUID(t *testing.T) {
	ts, _ := newTestServer(t)
	resp := request(t, ts, http.MethodGet, "/bridge/v1/pages/not-a-uuid/comments", "", testToken)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

const replyPath = "/bridge/v1/comments/" + testComment + "/replies"

func rootCommentFixture() docmost.Comment {
	return docmost.Comment{
		ID:      testComment,
		PageID:  testPage,
		SpaceID: testSpace,
		Type:    "page",
		Content: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Is SSO supported?"}]}]}`),
	}
}

func createdReplyFixture() docmost.Comment {
	return docmost.Comment{
		ID:              testCommentReply,
		PageID:          testPage,
		SpaceID:         testSpace,
		ParentCommentID: ptr(testComment),
		Type:            "page",
		Content:         json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Thanks"}]}]}`),
	}
}

func TestReplyToComment(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.comment = rootCommentFixture()
	fake.createdComment = createdReplyFixture()

	resp := request(t, ts, http.MethodPost, replyPath, `{"text":"Thanks"}`, testToken)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)

	var got struct {
		OK   bool `json:"ok"`
		Data struct {
			ID              string  `json:"id"`
			ParentCommentID *string `json:"parent_comment_id"`
			Text            string  `json:"text"`
			Resolved        *bool   `json:"resolved"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if !got.OK {
		t.Fatalf("ok = false, body = %s", body)
	}
	if got.Data.ParentCommentID == nil || *got.Data.ParentCommentID != testComment {
		t.Fatalf("parent_comment_id = %v, want %s", got.Data.ParentCommentID, testComment)
	}
	if got.Data.Resolved != nil {
		t.Fatalf("resolved = %v, want null", *got.Data.Resolved)
	}
	if got.Data.Text != "Thanks" {
		t.Fatalf("text = %q, want Thanks", got.Data.Text)
	}
}

func TestReplyToCommentRequiresToken(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.comment = rootCommentFixture()
	fake.createdComment = createdReplyFixture()

	resp := request(t, ts, http.MethodPost, replyPath, `{"text":"Thanks"}`, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestReplyToCommentReadOnlyTokenForbidden(t *testing.T) {
	ts := newTestServerWithScopes(t, bridge.ScopeRead)

	resp := request(t, ts, http.MethodPost, replyPath, `{"text":"Thanks"}`, testToken)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "forbidden") {
		t.Fatalf("body = %s", body)
	}
}

func TestReplyToCommentNotFound(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.err = docmost.ErrNotFound

	resp := request(t, ts, http.MethodPost, replyPath, `{"text":"Thanks"}`, testToken)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "comment_not_found") {
		t.Fatalf("body = %s", body)
	}
}

func TestReplyToCommentInvalidBody(t *testing.T) {
	cases := map[string]struct {
		path string
		body string
	}{
		"empty text":    {replyPath, `{"text":""}`},
		"invalid uuid":  {"/bridge/v1/comments/not-a-uuid/replies", `{"text":"Thanks"}`},
		"unknown field": {replyPath, `{"text":"Thanks","unexpected":true}`},
		"invalid json":  {replyPath, `{"text":`},
		"missing text":  {replyPath, `{}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts, fake := newTestServer(t)
			fake.comment = rootCommentFixture()
			fake.createdComment = createdReplyFixture()

			resp := request(t, ts, http.MethodPost, tc.path, tc.body, testToken)
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestReplyToCommentWrongContentType(t *testing.T) {
	ts, fake := newTestServer(t)
	fake.comment = rootCommentFixture()
	fake.createdComment = createdReplyFixture()

	req, err := http.NewRequest(http.MethodPost, ts.URL+replyPath, strings.NewReader(`{"text":"Thanks"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "invalid_request") {
		t.Fatalf("body = %s", body)
	}
}
