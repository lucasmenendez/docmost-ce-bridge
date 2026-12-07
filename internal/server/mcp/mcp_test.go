package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

type fakeClient struct {
	attachments    docmost.AttachmentList
	attachment     docmost.Attachment
	attachmentFile docmost.AttachmentFile
	comments       docmost.CommentList
	comment        docmost.Comment
	createdComment docmost.Comment
	uploaded       docmost.Attachment
	uploadErr      error
}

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
func (f fakeClient) ListPageAttachments(context.Context, docmost.ListPageAttachmentsParams) (docmost.AttachmentList, error) {
	return f.attachments, nil
}
func (f fakeClient) GetAttachmentInfo(context.Context, string) (docmost.Attachment, error) {
	return f.attachment, nil
}
func (f fakeClient) DownloadAttachment(context.Context, docmost.DownloadAttachmentParams) (docmost.AttachmentFile, error) {
	return f.attachmentFile, nil
}
func (f fakeClient) ListPageComments(context.Context, docmost.ListPageCommentsParams) (docmost.CommentList, error) {
	return f.comments, nil
}
func (f fakeClient) GetComment(context.Context, string) (docmost.Comment, error) {
	return f.comment, nil
}
func (f fakeClient) CreateComment(context.Context, docmost.CreateCommentParams) (docmost.Comment, error) {
	return f.createdComment, nil
}
func (f fakeClient) UploadAttachment(context.Context, docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	return f.uploaded, f.uploadErr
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

const testAttachmentID = "01a24bfd-23ec-779e-b446-effe52043372"

func TestMCPAttachmentKinds(t *testing.T) {
	cases := []struct {
		name     string
		mimeType string
		data     []byte
		wantText string
		wantBlob bool
	}{
		{name: "text", mimeType: "text/plain", data: []byte("hello"), wantText: "hello"},
		{name: "binary", mimeType: "application/pdf", data: []byte("%PDF"), wantBlob: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			fake := fakeClient{
				attachment: docmost.Attachment{
					ID:       testAttachmentID,
					FileName: "file.bin",
					PageID:   testStringPtr(testPage),
					SpaceID:  testStringPtr(testSpace),
					MIMEType: testStringPtr(tc.mimeType),
				},
				attachmentFile: docmost.AttachmentFile{Data: tc.data},
			}
			handler := NewHTTPHandler(bridge.New(fake, bridge.Options{}, logger), version.Get(), Options{MaxBodySize: 1 << 20})
			sum := bridge.HashToken(testToken)
			auth := middleware.NewAuthenticator([]bridge.Credential{{
				ID:          "mcp",
				TokenSHA256: sum,
				Scopes:      []bridge.Scope{bridge.ScopeRead},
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

			result, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "get_attachment",
				Arguments: map[string]any{"attachment_id": testAttachmentID},
			})
			if err != nil {
				t.Fatalf("CallTool: %v", err)
			}
			if result.IsError {
				t.Fatalf("tool error: %+v", result.Content)
			}
			var foundText bool
			var foundBlob bool
			for _, content := range result.Content {
				switch value := content.(type) {
				case *mcp.TextContent:
					if value.Text == tc.wantText {
						foundText = true
					}
				case *mcp.EmbeddedResource:
					foundBlob = value.Resource != nil && string(value.Resource.Blob) == string(tc.data)
				}
			}
			if tc.wantText != "" && !foundText {
				t.Fatalf("text content %q not found in %+v", tc.wantText, result.Content)
			}
			if tc.wantBlob && !foundBlob {
				t.Fatalf("embedded resource not found in %+v", result.Content)
			}
		})
	}
}

func testStringPtr(value string) *string { return &value }

func TestMCPTools(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := fakeClient{
		attachments: docmost.AttachmentList{Items: []docmost.Attachment{{
			ID:       testAttachmentID,
			FileName: "shot.png",
			PageID:   testStringPtr(testPage),
			SpaceID:  testStringPtr(testSpace),
			MIMEType: testStringPtr("image/png"),
		}}},
		attachment: docmost.Attachment{
			ID:       testAttachmentID,
			FileName: "shot.png",
			PageID:   testStringPtr(testPage),
			SpaceID:  testStringPtr(testSpace),
			MIMEType: testStringPtr("image/png"),
		},
		attachmentFile: docmost.AttachmentFile{Data: []byte("png")},
	}
	svc := bridge.New(fake, bridge.Options{}, logger)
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
	for _, want := range []string{"docmost_health", "list_spaces", "get_page", "list_attachments", "get_attachment", "list_page_comments", "search_pages", "create_page", "update_page"} {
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

	attachments, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "list_attachments",
		Arguments: map[string]any{"page_id": testPage},
	})
	if err != nil {
		t.Fatalf("CallTool list_attachments: %v", err)
	}
	if attachments.IsError {
		t.Fatalf("tool error: %+v", attachments.Content)
	}

	attachment, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_attachment",
		Arguments: map[string]any{"attachment_id": testAttachmentID},
	})
	if err != nil {
		t.Fatalf("CallTool get_attachment: %v", err)
	}
	if attachment.IsError {
		t.Fatalf("tool error: %+v", attachment.Content)
	}
	var image *mcp.ImageContent
	for _, content := range attachment.Content {
		if value, ok := content.(*mcp.ImageContent); ok {
			image = value
		}
	}
	if image == nil || image.MIMEType != "image/png" || string(image.Data) != "png" {
		t.Fatalf("image content = %+v", image)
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

func TestMCPComments(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	parent := "02222222-2222-2222-2222-222222222222"
	rootContent := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Root comment"}]}]}`)
	replyContent := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Reply text"}]}]}`)
	fake := fakeClient{
		comments: docmost.CommentList{Items: []docmost.Comment{
			{
				ID:        "c-root",
				PageID:    testPage,
				SpaceID:   testSpace,
				Type:      "inline",
				Selection: "Auth section",
				Creator:   &docmost.CommentAuthor{ID: "u1", Name: "Ada"},
				Content:   rootContent,
			},
			{
				ID:              "c-reply",
				PageID:          testPage,
				SpaceID:         testSpace,
				Type:            "inline",
				ParentCommentID: &parent,
				Content:         replyContent,
			},
		}},
	}
	svc := bridge.New(fake, bridge.Options{}, logger)
	handler := NewHTTPHandler(svc, version.Get(), Options{MaxBodySize: 1 << 20})

	sum := bridge.HashToken(testToken)
	auth := middleware.NewAuthenticator([]bridge.Credential{{
		ID:          "mcp",
		TokenSHA256: sum,
		Scopes:      []bridge.Scope{bridge.ScopeRead},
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
	var commentsTool *mcp.Tool
	for _, tool := range tools.Tools {
		if tool.Name == "list_page_comments" {
			commentsTool = tool
		}
	}
	if commentsTool == nil {
		t.Fatal("missing tool list_page_comments")
	}
	if commentsTool.Annotations == nil || !commentsTool.Annotations.ReadOnlyHint {
		t.Fatalf("annotations = %+v, want readOnlyHint true", commentsTool.Annotations)
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "list_page_comments",
		Arguments: map[string]any{
			"page_id":         testPage,
			"include_content": true,
		},
	})
	if err != nil {
		t.Fatalf("CallTool list_page_comments: %v", err)
	}
	if result.IsError {
		t.Fatalf("tool error: %+v", result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatal("structured content is nil")
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out struct {
		Items []struct {
			ID              string          `json:"id"`
			ParentCommentID *string         `json:"parent_comment_id"`
			Text            string          `json:"text"`
			Selection       string          `json:"selection"`
			Resolved        json.RawMessage `json:"resolved"`
			Content         json.RawMessage `json:"content"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v (raw %s)", err, raw)
	}
	if len(out.Items) != 2 {
		t.Fatalf("items = %d, want 2: %s", len(out.Items), raw)
	}
	root := out.Items[0]
	if root.Text != "Root comment" {
		t.Fatalf("root text = %q, want %q", root.Text, "Root comment")
	}
	if root.Selection != "Auth section" {
		t.Fatalf("root selection = %q, want %q", root.Selection, "Auth section")
	}
	if string(root.Resolved) != "false" {
		t.Fatalf("root resolved = %s, want false", root.Resolved)
	}
	if len(root.Content) == 0 || root.Content[0] != '{' {
		t.Fatalf("root content = %s, want a JSON object", root.Content)
	}
	var content struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(root.Content, &content); err != nil || content.Type != "doc" {
		t.Fatalf("root content = %s, want ProseMirror doc", root.Content)
	}
	reply := out.Items[1]
	if reply.ParentCommentID == nil || *reply.ParentCommentID != parent {
		t.Fatalf("reply parent = %v, want %q", reply.ParentCommentID, parent)
	}
	if string(reply.Resolved) != "null" {
		t.Fatalf("reply resolved = %s, want null", reply.Resolved)
	}

	bad, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "list_page_comments",
		Arguments: map[string]any{"page_id": "not-a-uuid"},
	})
	if err != nil {
		t.Fatalf("CallTool invalid: %v", err)
	}
	if !bad.IsError {
		t.Fatal("expected tool error for invalid UUID")
	}
}

func TestMCPReplyToComment(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rootID := "44444444-4444-4444-4444-444444444444"
	replyID := "55555555-5555-5555-5555-555555555555"
	rootContent := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Please review"}]}]}`)
	replyContent := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Thanks, will do."}]}]}`)
	fake := fakeClient{
		comment: docmost.Comment{
			ID:      rootID,
			PageID:  testPage,
			SpaceID: testSpace,
			Type:    "page",
			Content: rootContent,
		},
		createdComment: docmost.Comment{
			ID:              replyID,
			PageID:          testPage,
			SpaceID:         testSpace,
			Type:            "page",
			ParentCommentID: &rootID,
			Creator:         &docmost.CommentAuthor{ID: "bridge", Name: "Docmost Bridge"},
			Content:         replyContent,
		},
	}
	svc := bridge.New(fake, bridge.Options{}, logger)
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
	var replyTool *mcp.Tool
	for _, candidate := range tools.Tools {
		if candidate.Name == "reply_to_comment" {
			replyTool = candidate
		}
	}
	if replyTool == nil {
		t.Fatal("missing tool reply_to_comment")
	}
	ann := replyTool.Annotations
	if ann == nil {
		t.Fatal("annotations are nil")
	}
	if ann.ReadOnlyHint {
		t.Fatal("readOnlyHint = true, want false")
	}
	if ann.DestructiveHint == nil || *ann.DestructiveHint {
		t.Fatalf("destructiveHint = %v, want false", ann.DestructiveHint)
	}
	if ann.IdempotentHint {
		t.Fatal("idempotentHint = true, want false")
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "reply_to_comment",
		Arguments: map[string]any{"comment_id": rootID, "text": "Thanks, will do."},
	})
	if err != nil {
		t.Fatalf("CallTool reply_to_comment: %v", err)
	}
	if result.IsError {
		t.Fatalf("tool error: %+v", result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatal("structured content is nil")
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out struct {
		ID              string          `json:"id"`
		ParentCommentID *string         `json:"parent_comment_id"`
		Text            string          `json:"text"`
		Resolved        json.RawMessage `json:"resolved"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v (raw %s)", err, raw)
	}
	if out.ID != replyID {
		t.Fatalf("id = %q, want %q", out.ID, replyID)
	}
	if out.ParentCommentID == nil || *out.ParentCommentID != rootID {
		t.Fatalf("parent_comment_id = %v, want %q", out.ParentCommentID, rootID)
	}
	if string(out.Resolved) != "null" {
		t.Fatalf("resolved = %s, want null", out.Resolved)
	}
	if out.Text != "Thanks, will do." {
		t.Fatalf("text = %q, want %q", out.Text, "Thanks, will do.")
	}

	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{name: "invalid uuid", args: map[string]any{"comment_id": "not-a-uuid", "text": "hi"}},
		{name: "empty text", args: map[string]any{"comment_id": rootID, "text": "   "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "reply_to_comment", Arguments: tc.args})
			if err != nil {
				t.Fatalf("CallTool: %v", err)
			}
			if !res.IsError {
				t.Fatalf("expected tool error, got %+v", res.StructuredContent)
			}
		})
	}
}

const attachTestAttachmentID = "66666666-6666-6666-6666-666666666666"

type attachStructured struct {
	Attachment bridge.Attachment `json:"attachment"`
	URL        string            `json:"url"`
	Path       string            `json:"path"`
	Markdown   string            `json:"markdown"`
	Bytes      int64             `json:"bytes"`
	SHA256     string            `json:"sha256"`
}

func attachUploadFixture(fileName, mimeType string, data []byte) docmost.Attachment {
	size := docmost.FileSize(len(data))
	return docmost.Attachment{
		ID:       attachTestAttachmentID,
		FileName: fileName,
		PageID:   testStringPtr(testPage),
		SpaceID:  testStringPtr(testSpace),
		MIMEType: testStringPtr(mimeType),
		FileSize: &size,
	}
}

// connectAttachSession starts a real Streamable HTTP session backed by the
// official SDK client, with a token that can write pages.
func connectAttachSession(t *testing.T, svc *bridge.Service, opts Options) *mcp.ClientSession {
	t.Helper()
	handler := NewHTTPHandler(svc, version.Get(), opts)
	auth := middleware.NewAuthenticator([]bridge.Credential{{
		ID:          "mcp",
		TokenSHA256: bridge.HashToken(testToken),
		Scopes:      []bridge.Scope{bridge.ScopeRead, bridge.ScopePagesWrite},
		AllSpaces:   true,
	}})
	httpServer := httptest.NewServer(auth.Middleware(handler))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             httpServer.URL,
		HTTPClient:           &http.Client{Transport: headerTransport{base: http.DefaultTransport, token: testToken}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callAttach(t *testing.T, session *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "attach_file", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool attach_file: %v", err)
	}
	return result
}

func decodeAttachResult(t *testing.T, result *mcp.CallToolResult) attachStructured {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool error: %+v", result.Content)
	}
	if result.StructuredContent == nil {
		t.Fatal("structured content is nil")
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out attachStructured
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v (raw %s)", err, raw)
	}
	return out
}

func TestMCPAttachFile(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	data := []byte("\x89PNG\r\n\x1a\nsmall png")
	fileName := "shot.png"
	fake := fakeClient{uploaded: attachUploadFixture(fileName, "image/png", data)}
	svc := bridge.New(fake, bridge.Options{}, logger)
	session := connectAttachSession(t, svc, Options{MaxBodySize: 1 << 20})

	t.Run("happy path", func(t *testing.T) {
		result := callAttach(t, session, map[string]any{
			"page_id":        testPage,
			"file_name":      fileName,
			"content_base64": base64.StdEncoding.EncodeToString(data),
		})
		out := decodeAttachResult(t, result)
		wantPath := "/api/files/" + attachTestAttachmentID + "/" + fileName
		sum := sha256.Sum256(data)
		switch {
		case out.Attachment.ID != attachTestAttachmentID:
			t.Fatalf("attachment id = %q", out.Attachment.ID)
		case out.Attachment.PageID != testPage:
			t.Fatalf("attachment page_id = %q", out.Attachment.PageID)
		case out.Attachment.SpaceID != testSpace:
			t.Fatalf("attachment space_id = %q", out.Attachment.SpaceID)
		case out.Attachment.FileName != fileName:
			t.Fatalf("attachment file_name = %q", out.Attachment.FileName)
		}
		if out.Attachment.MIMEType != "image/png" {
			t.Fatalf("attachment mime_type = %q, want extension-derived image/png", out.Attachment.MIMEType)
		}
		if out.Attachment.Size == nil || *out.Attachment.Size != int64(len(data)) {
			t.Fatalf("attachment size = %v, want %d", out.Attachment.Size, len(data))
		}
		if out.Attachment.Kind != bridge.AttachmentKindImage {
			t.Fatalf("attachment kind = %q, want image", out.Attachment.Kind)
		}
		if out.URL != wantPath || out.Path != wantPath {
			t.Fatalf("url/path = %q/%q, want %q", out.URL, out.Path, wantPath)
		}
		if want := "[" + fileName + "](" + wantPath + ")"; out.Markdown != want {
			t.Fatalf("markdown = %q, want %q", out.Markdown, want)
		}
		if out.Bytes != int64(len(data)) {
			t.Fatalf("bytes = %d, want %d", out.Bytes, len(data))
		}
		if want := hex.EncodeToString(sum[:]); out.SHA256 != want {
			t.Fatalf("sha256 = %q, want %q", out.SHA256, want)
		}
	})

	t.Run("image embed", func(t *testing.T) {
		result := callAttach(t, session, map[string]any{
			"page_id":        testPage,
			"file_name":      fileName,
			"content_base64": base64.StdEncoding.EncodeToString(data),
			"as":             "image",
		})
		out := decodeAttachResult(t, result)
		if !strings.HasPrefix(out.Markdown, "![shot.png](") {
			t.Fatalf("markdown = %q, want an image embed", out.Markdown)
		}
	})

	t.Run("raw url base64", func(t *testing.T) {
		payload := []byte("hello? >")
		result := callAttach(t, session, map[string]any{
			"page_id":        testPage,
			"file_name":      "notes.txt",
			"content_base64": base64.RawURLEncoding.EncodeToString(payload),
		})
		if result.IsError {
			t.Fatalf("tool error: %+v", result.Content)
		}
	})

	t.Run("parity with the service", func(t *testing.T) {
		args := map[string]any{
			"page_id":        testPage,
			"file_name":      fileName,
			"content_base64": base64.StdEncoding.EncodeToString(data),
		}
		out := decodeAttachResult(t, callAttach(t, session, args))

		principal := bridge.Principal{
			ID:        "mcp",
			Scopes:    []bridge.Scope{bridge.ScopeRead, bridge.ScopePagesWrite},
			AllSpaces: true,
		}
		direct, err := svc.AttachFile(bridge.WithPrincipal(context.Background(), principal), bridge.AttachFileInput{
			PageID:   testPage,
			FileName: fileName,
			Data:     data,
			As:       bridge.EmbedLink,
		})
		if err != nil {
			t.Fatalf("service AttachFile: %v", err)
		}
		gotJSON, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal MCP output: %v", err)
		}
		wantJSON, err := json.Marshal(direct)
		if err != nil {
			t.Fatalf("marshal service output: %v", err)
		}
		if string(gotJSON) != string(wantJSON) {
			t.Fatalf("MCP output %s does not match service output %s", gotJSON, wantJSON)
		}
	})
}

func TestMCPAttachFileRejectsBadRequests(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	data := []byte("hello")
	fake := fakeClient{uploaded: attachUploadFixture("notes.txt", "text/plain", data)}
	svc := bridge.New(fake, bridge.Options{}, logger)
	session := connectAttachSession(t, svc, Options{MaxBodySize: 1 << 20})

	valid := map[string]any{
		"page_id":        testPage,
		"file_name":      "notes.txt",
		"content_base64": base64.StdEncoding.EncodeToString(data),
	}
	cases := []struct {
		name     string
		args     map[string]any
		wantCode string
	}{
		{name: "invalid base64", args: map[string]any{"page_id": testPage, "file_name": "notes.txt", "content_base64": "not base64!"}, wantCode: "validation_failed"},
		{name: "empty base64", args: map[string]any{"page_id": testPage, "file_name": "notes.txt", "content_base64": ""}, wantCode: "validation_failed"},
		{name: "max_bytes below file", args: withArg(valid, "max_bytes", 1), wantCode: "payload_too_large"},
		{name: "max_bytes above effective", args: withArg(valid, "max_bytes", 2<<20), wantCode: "validation_failed"},
		{name: "negative max_bytes", args: withArg(valid, "max_bytes", -1), wantCode: "validation_failed"},
		{name: "image embed of text", args: withArg(valid, "as", "image"), wantCode: "validation_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "attach_file", Arguments: tc.args})
			if err != nil {
				t.Fatalf("CallTool: %v", err)
			}
			if !res.IsError {
				t.Fatalf("expected tool error for %s, got %+v", tc.name, res.StructuredContent)
			}
			if !toolResultHasText(res, tc.wantCode) {
				t.Fatalf("error text %+v does not mention %q", res.Content, tc.wantCode)
			}
		})
	}
}

func TestMCPAttachFileOversizedBody(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := fakeClient{uploaded: attachUploadFixture("notes.txt", "text/plain", []byte("hello"))}
	svc := bridge.New(fake, bridge.Options{}, logger)
	// Default MCP body limit is 2 MiB; the JSON envelope plus this base64 value
	// exceeds it. The SDK client reports the rejected body as a transport error,
	// so accept either a transport error or a tool error, but never a panic.
	session := connectAttachSession(t, svc, Options{})

	oversized := strings.Repeat("A", 3<<20)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "attach_file",
		Arguments: map[string]any{
			"page_id":        testPage,
			"file_name":      "large.bin",
			"content_base64": oversized,
		},
	})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatal("expected the oversized MCP body to be rejected")
	}
}

func TestMCPAttachFileClampsUploadLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := fakeClient{uploaded: attachUploadFixture("notes.txt", "text/plain", []byte("hello world"))}
	svc := bridge.New(fake, bridge.Options{}, logger)
	session := connectAttachSession(t, svc, Options{MaxBodySize: 4096})

	t.Run("non-empty file", func(t *testing.T) {
		result := callAttach(t, session, map[string]any{
			"page_id":        testPage,
			"file_name":      "notes.txt",
			"content_base64": base64.StdEncoding.EncodeToString([]byte("hello world")),
		})
		if !result.IsError {
			t.Fatalf("expected a tool error, got %+v", result.StructuredContent)
		}
		if !toolResultHasText(result, "file exceeds max_bytes") {
			t.Fatalf("error text %+v does not mention the size cap", result.Content)
		}
		if text := toolResultText(result); hasNegativeNumber(text) {
			t.Fatalf("error text reports a negative limit: %s", text)
		}
	})

	t.Run("max_bytes above the clamped limit", func(t *testing.T) {
		result := callAttach(t, session, map[string]any{
			"page_id":        testPage,
			"file_name":      "notes.txt",
			"content_base64": base64.StdEncoding.EncodeToString([]byte("hello world")),
			"max_bytes":      5,
		})
		if !result.IsError {
			t.Fatalf("expected a tool error, got %+v", result.StructuredContent)
		}
		if !toolResultHasText(result, "0 bytes") {
			t.Fatalf("error text %+v does not mention 0 bytes", result.Content)
		}
		if text := toolResultText(result); hasNegativeNumber(text) {
			t.Fatalf("error text reports a negative limit: %s", text)
		}
	})
}

func TestMCPAttachFileAnnotationsAndDescription(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := bridge.New(fakeClient{}, bridge.Options{}, logger)
	session := connectAttachSession(t, svc, Options{MaxBodySize: 1 << 20})

	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var tool *mcp.Tool
	for _, candidate := range tools.Tools {
		if candidate.Name == "attach_file" {
			tool = candidate
		}
	}
	if tool == nil {
		t.Fatal("missing tool attach_file")
	}
	ann := tool.Annotations
	if ann == nil {
		t.Fatal("annotations are nil")
	}
	if ann.ReadOnlyHint {
		t.Fatal("readOnlyHint = true, want false")
	}
	if ann.DestructiveHint == nil || *ann.DestructiveHint {
		t.Fatalf("destructiveHint = %v, want false", ann.DestructiveHint)
	}
	if ann.IdempotentHint {
		t.Fatal("idempotentHint = true, want false")
	}
	description := strings.ToLower(tool.Description)
	for _, want := range []string{"create-only", "never overwrites", "not idempotent", "sha-256", "rest multipart", "about 1.5 mib"} {
		if !strings.Contains(description, want) {
			t.Fatalf("description does not mention %q: %s", want, tool.Description)
		}
	}
}

// blockingMCPUploadClient holds UploadAttachment calls open until release is
// closed, so concurrent attach_file calls can be observed.
type blockingMCPUploadClient struct {
	bridge.DocmostClient
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	uploads int
}

func (f *blockingMCPUploadClient) GetPage(context.Context, docmost.GetPageParams) (docmost.PageContent, error) {
	canEdit := true
	return docmost.PageContent{
		Page:    docmost.Page{ID: testPage, SpaceID: testSpace, Title: "Doc", CanEdit: &canEdit},
		Content: []byte(`"# Doc"`),
	}, nil
}

func (f *blockingMCPUploadClient) UploadAttachment(ctx context.Context, p docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	f.mu.Lock()
	f.uploads++
	f.mu.Unlock()

	f.started <- struct{}{}
	select {
	case <-f.release:
	case <-ctx.Done():
		return docmost.Attachment{}, ctx.Err()
	}

	size := docmost.FileSize(len(p.Data))
	return docmost.Attachment{
		ID:       attachTestAttachmentID,
		FileName: p.FileName,
		PageID:   testStringPtr(testPage),
		SpaceID:  testStringPtr(testSpace),
		MIMEType: testStringPtr("image/png"),
		FileSize: &size,
	}, nil
}

func (f *blockingMCPUploadClient) uploadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads
}

func TestMCPAttachFileSharedUploadLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := &blockingMCPUploadClient{
		started: make(chan struct{}, 5),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(fake.release) }) }
	defer release()

	svc := bridge.New(fake, bridge.Options{}, logger)
	session := connectAttachSession(t, svc, Options{MaxBodySize: 1 << 20})

	data := []byte("\x89PNG\r\n\x1a\nsmall png")
	args := map[string]any{
		"page_id":        testPage,
		"file_name":      "shot.png",
		"content_base64": base64.StdEncoding.EncodeToString(data),
	}

	type outcome struct {
		result *mcp.CallToolResult
		err    error
	}
	results := make(chan outcome, 5)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	for range 5 {
		go func() {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "attach_file", Arguments: args})
			results <- outcome{result: result, err: err}
		}()
	}

	for i := range 4 {
		select {
		case <-fake.started:
		case <-time.After(10 * time.Second):
			t.Fatalf("upload %d did not start", i)
		}
	}
	if got := fake.uploadCount(); got != 4 {
		t.Fatalf("uploads in flight = %d, want 4", got)
	}

	// The fifth call returns server_busy while the other four are blocked.
	var busy outcome
	select {
	case busy = <-results:
	case <-time.After(10 * time.Second):
		t.Fatal("no call returned while four uploads were blocked")
	}
	if busy.err != nil {
		t.Fatalf("busy call transport error: %v", busy.err)
	}
	if busy.result == nil || !busy.result.IsError {
		t.Fatalf("expected a tool error, got %+v", busy.result)
	}
	if !toolResultHasText(busy.result, "server_busy") {
		t.Fatalf("error text %+v does not mention server_busy", busy.result.Content)
	}
	if got := fake.uploadCount(); got != 4 {
		t.Fatalf("uploads after busy = %d, want 4", got)
	}

	release()
	successes := 0
	for range 4 {
		select {
		case out := <-results:
			if out.err != nil {
				t.Fatalf("upload transport error: %v", out.err)
			}
			if out.result.IsError {
				t.Fatalf("unexpected tool error: %+v", out.result.Content)
			}
			successes++
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d uploads finished after release", successes)
		}
	}
	if successes != 4 {
		t.Fatalf("successes = %d, want 4", successes)
	}
	if got := fake.uploadCount(); got != 4 {
		t.Fatalf("total uploads = %d, want 4", got)
	}
}

func TestToolErrorMapsServerBusy(t *testing.T) {
	err := toolError(bridge.ErrServerBusy)
	if err == nil || !strings.Contains(err.Error(), "server_busy") {
		t.Fatalf("toolError(ErrServerBusy) = %v, want a server_busy error", err)
	}
}

func withArg(args map[string]any, key string, value any) map[string]any {
	out := make(map[string]any, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
	out[key] = value
	return out
}

func toolResultHasText(result *mcp.CallToolResult, want string) bool {
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && strings.Contains(text.Text, want) {
			return true
		}
	}
	return false
}

func toolResultText(result *mcp.CallToolResult) string {
	var b strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String()
}

func hasNegativeNumber(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '-' && s[i+1] >= '0' && s[i+1] <= '9' {
			return true
		}
	}
	return false
}
