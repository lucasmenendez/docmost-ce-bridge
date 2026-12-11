package rest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

const (
	uploadPageID       = "33333333-3333-3333-3333-333333333333"
	uploadSpaceID      = "11111111-1111-1111-1111-111111111111"
	uploadOtherSpaceID = "22222222-2222-2222-2222-222222222222"
	uploadAttachmentID = "01a24bfd-23ec-779e-b446-effe52043372"
)

type uploadFakeClient struct {
	bridge.DocmostClient
	page         docmost.PageContent
	pageErr      error
	uploaded     docmost.Attachment
	uploadErr    error
	getPageCalls int
	uploadCalls  int
	uploadParams docmost.UploadAttachmentParams
}

func (f *uploadFakeClient) GetPage(context.Context, docmost.GetPageParams) (docmost.PageContent, error) {
	f.getPageCalls++
	if f.pageErr != nil {
		return docmost.PageContent{}, f.pageErr
	}
	return f.page, nil
}

func (f *uploadFakeClient) UploadAttachment(_ context.Context, p docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	f.uploadCalls++
	f.uploadParams = p
	if f.uploadErr != nil {
		return docmost.Attachment{}, f.uploadErr
	}
	return f.uploaded, nil
}

func strPtr(value string) *string { return &value }

func uploadPageFixture() docmost.PageContent {
	canEdit := true
	return docmost.PageContent{Page: docmost.Page{
		ID:      uploadPageID,
		SpaceID: uploadSpaceID,
		Title:   "Doc",
		CanEdit: &canEdit,
	}}
}

func uploadedFixture(fileName string, data []byte, mimeType string) docmost.Attachment {
	size := docmost.FileSize(len(data))
	return docmost.Attachment{
		ID:       uploadAttachmentID,
		FileName: fileName,
		PageID:   strPtr(uploadPageID),
		SpaceID:  strPtr(uploadSpaceID),
		MIMEType: &mimeType,
		FileSize: &size,
	}
}

func writerPrincipal() bridge.Principal {
	return bridge.Principal{
		ID:        "writer",
		Scopes:    []bridge.Scope{bridge.ScopeRead, bridge.ScopePagesWrite},
		AllSpaces: true,
	}
}

func newUploadHandler(t *testing.T, maxUpload int64, fake *uploadFakeClient) *Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := bridge.New(fake, bridge.Options{MaxUploadBytes: maxUpload}, logger)
	return NewHandler(svc, Options{MaxUploadBytes: maxUpload})
}

type formField struct {
	name     string
	filename string
	value    string
	file     bool
}

func buildMultipart(t *testing.T, fields ...formField) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, field := range fields {
		if field.file {
			part, err := mw.CreateFormFile(field.name, field.filename)
			if err != nil {
				t.Fatalf("create file part: %v", err)
			}
			if _, err := io.WriteString(part, field.value); err != nil {
				t.Fatalf("write file part: %v", err)
			}
			continue
		}
		if err := mw.WriteField(field.name, field.value); err != nil {
			t.Fatalf("write field %q: %v", field.name, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return mw.FormDataContentType(), buf.Bytes()
}

func newUploadRequest(t *testing.T, principal *bridge.Principal, contentType string, body io.Reader) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/bridge/v1/pages/"+uploadPageID+"/attachments", body)
	req.Header.Set("Content-Type", contentType)
	req.SetPathValue("page_id", uploadPageID)
	if principal != nil {
		req = req.WithContext(bridge.WithPrincipal(req.Context(), *principal))
	}
	return req
}

func multipartUploadRequest(t *testing.T, principal *bridge.Principal, fields ...formField) *http.Request {
	t.Helper()
	contentType, body := buildMultipart(t, fields...)
	return newUploadRequest(t, principal, contentType, bytes.NewReader(body))
}

func decodeUploadResponse(t *testing.T, rec *httptest.ResponseRecorder) struct {
	OK    bool                    `json:"ok"`
	Data  bridge.AttachmentUpload `json:"data"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
} {
	t.Helper()
	var got struct {
		OK    bool                    `json:"ok"`
		Data  bridge.AttachmentUpload `json:"data"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response %s: %v", rec.Body.String(), err)
	}
	return got
}

func TestNewHandlerFallsBackToServiceUploadLimit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := bridge.New(&uploadFakeClient{page: uploadPageFixture()}, bridge.Options{MaxUploadBytes: 5 << 20}, logger)
	h := NewHandler(svc, Options{})
	if h.maxUpload != 5<<20 {
		t.Fatalf("max upload = %d, want %d", h.maxUpload, int64(5<<20))
	}

	// A nil service keeps the last-resort default instead of panicking.
	if got := NewHandler(nil, Options{}).maxUpload; got != defaultMaxUploadBytes {
		t.Fatalf("nil service max upload = %d, want %d", got, defaultMaxUploadBytes)
	}
}

func TestUploadAttachmentREST(t *testing.T) {
	fake := &uploadFakeClient{page: uploadPageFixture()}
	data := []byte("hello")
	fake.uploaded = uploadedFixture("notes.txt", data, "text/plain")
	h := newUploadHandler(t, 1<<20, fake)
	principal := writerPrincipal()

	req := multipartUploadRequest(t, &principal,
		formField{name: "file", filename: "part.txt", value: string(data), file: true},
		formField{name: "file_name", value: "notes.txt"},
		formField{name: "mime_type", value: "text/plain"},
	)
	rec := httptest.NewRecorder()
	h.UploadAttachment(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	if fake.uploadCalls != 1 {
		t.Fatalf("upload calls = %d, want 1", fake.uploadCalls)
	}
	if got, want := fake.uploadParams.FileName, "notes.txt"; got != want {
		t.Fatalf("upstream file name = %q, want %q", got, want)
	}
	if got, want := string(fake.uploadParams.Data), "hello"; got != want {
		t.Fatalf("upstream data = %q, want %q", got, want)
	}

	got := decodeUploadResponse(t, rec)
	if !got.OK {
		t.Fatalf("ok = false; body = %s", rec.Body.String())
	}
	wantPath := "/api/files/" + uploadAttachmentID + "/notes.txt"
	sum := sha256.Sum256(data)
	wantSHA := hex.EncodeToString(sum[:])
	if got.Data.Attachment.ID != uploadAttachmentID {
		t.Fatalf("attachment id = %q", got.Data.Attachment.ID)
	}
	if got.Data.Attachment.FileName != "notes.txt" {
		t.Fatalf("attachment file name = %q", got.Data.Attachment.FileName)
	}
	if got.Data.URL != wantPath || got.Data.Path != wantPath {
		t.Fatalf("url/path = %q/%q, want %q", got.Data.URL, got.Data.Path, wantPath)
	}
	if got.Data.Markdown != "[notes.txt]("+wantPath+")" {
		t.Fatalf("markdown = %q", got.Data.Markdown)
	}
	if got.Data.Bytes != int64(len(data)) {
		t.Fatalf("bytes = %d, want %d", got.Data.Bytes, len(data))
	}
	if got.Data.SHA256 != wantSHA {
		t.Fatalf("sha256 = %q, want %q", got.Data.SHA256, wantSHA)
	}
}

func TestUploadAttachmentFileNameFallback(t *testing.T) {
	fake := &uploadFakeClient{page: uploadPageFixture()}
	data := []byte("fallback")
	fake.uploaded = uploadedFixture("fallback.txt", data, "text/plain")
	h := newUploadHandler(t, 1<<20, fake)
	principal := writerPrincipal()

	req := multipartUploadRequest(t, &principal,
		formField{name: "file", filename: "fallback.txt", value: string(data), file: true},
	)
	rec := httptest.NewRecorder()
	h.UploadAttachment(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	if got, want := fake.uploadParams.FileName, "fallback.txt"; got != want {
		t.Fatalf("upstream file name = %q, want %q", got, want)
	}
}

func TestUploadAttachmentImageMarkdown(t *testing.T) {
	fake := &uploadFakeClient{page: uploadPageFixture()}
	data := []byte("\x89PNG\r\n\x1a\n")
	fake.uploaded = uploadedFixture("shot.png", data, "image/png")
	h := newUploadHandler(t, 1<<20, fake)
	principal := writerPrincipal()

	req := multipartUploadRequest(t, &principal,
		formField{name: "file", filename: "shot.png", value: string(data), file: true},
		formField{name: "as", value: "image"},
	)
	rec := httptest.NewRecorder()
	h.UploadAttachment(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	got := decodeUploadResponse(t, rec)
	if !strings.HasPrefix(got.Data.Markdown, "![shot.png](") {
		t.Fatalf("markdown = %q, want an image embed", got.Data.Markdown)
	}
}

func TestUploadAttachmentRejectsBadRequests(t *testing.T) {
	principal := writerPrincipal()
	validFile := formField{name: "file", filename: "notes.txt", value: "hello", file: true}

	cases := []struct {
		name      string
		request   func(t *testing.T, fake *uploadFakeClient) *http.Request
		want      int
		zeroCalls bool
	}{
		{
			name: "json content type",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return newUploadRequest(t, &principal, "application/json", strings.NewReader(`{"file":"x"}`))
			},
			want: http.StatusBadRequest,
		},
		{
			name: "multipart without boundary",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return newUploadRequest(t, &principal, "multipart/form-data", strings.NewReader("--x--"))
			},
			want: http.StatusBadRequest,
		},
		{
			name: "malformed multipart",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return newUploadRequest(t, &principal, "multipart/form-data; boundary=x", strings.NewReader("--x\r\nnot a MIME header\r\n\r\n"))
			},
			want: http.StatusBadRequest,
		},
		{
			name: "missing file",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, formField{name: "file_name", value: "notes.txt"})
			},
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "duplicate file",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, validFile, validFile)
			},
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "empty file",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, formField{name: "file", filename: "notes.txt", value: "", file: true})
			},
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "missing names",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, formField{name: "file", filename: "", value: "hello", file: true})
			},
			want: http.StatusUnprocessableEntity,
		},
		{
			name: "unknown field",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, validFile, formField{name: "unexpected", value: "x"})
			},
			want:      http.StatusUnprocessableEntity,
			zeroCalls: true,
		},
		{
			name: "invalid as",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, validFile, formField{name: "as", value: "video"})
			},
			want:      http.StatusUnprocessableEntity,
			zeroCalls: true,
		},
		{
			name: "path traversal",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, validFile, formField{name: "file_name", value: "../notes.txt"})
			},
			want:      http.StatusUnprocessableEntity,
			zeroCalls: true,
		},
		{
			name: "denied extension",
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				return multipartUploadRequest(t, &principal, formField{name: "file", filename: "run.js", value: "alert(1)", file: true})
			},
			want:      http.StatusUnsupportedMediaType,
			zeroCalls: true,
		},
	}

	for _, name := range []string{
		"attachmentId", "attachment_id", "previousAttachmentId", "templateId",
		"type", "draftId", "publishId", "baseAttachmentId", "expectedCheckpointId",
	} {
		prohibited := name
		cases = append(cases, struct {
			name      string
			request   func(t *testing.T, fake *uploadFakeClient) *http.Request
			want      int
			zeroCalls bool
		}{
			name: "prohibited " + prohibited,
			request: func(t *testing.T, _ *uploadFakeClient) *http.Request {
				// The prohibited field trails a valid file part, so the whole
				// body must be consumed before any upstream call.
				return multipartUploadRequest(t, &principal, validFile, formField{name: prohibited, value: "x"})
			},
			want:      http.StatusUnprocessableEntity,
			zeroCalls: true,
		})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &uploadFakeClient{page: uploadPageFixture()}
			h := newUploadHandler(t, 1<<20, fake)
			rec := httptest.NewRecorder()
			h.UploadAttachment(rec, tc.request(t, fake))

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
			}
			if tc.zeroCalls {
				if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
					t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
				}
			}
		})
	}
}

func TestUploadAttachmentTooLarge(t *testing.T) {
	principal := writerPrincipal()

	t.Run("declared content length", func(t *testing.T) {
		fake := &uploadFakeClient{page: uploadPageFixture()}
		h := newUploadHandler(t, 16, fake)
		req := multipartUploadRequest(t, &principal, formField{name: "file", filename: "a.txt", value: "hello", file: true})
		req.ContentLength = 16 + uploadRequestBodySlack + 1

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413; body = %s", rec.Code, rec.Body.String())
		}
		if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
			t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
		}
	})

	t.Run("file exceeds limit", func(t *testing.T) {
		fake := &uploadFakeClient{page: uploadPageFixture()}
		h := newUploadHandler(t, 16, fake)
		req := multipartUploadRequest(t, &principal, formField{
			name: "file", filename: "a.txt", value: strings.Repeat("a", 17), file: true,
		})

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413; body = %s", rec.Code, rec.Body.String())
		}
		if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
			t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
		}
	})

	t.Run("max bytes reader", func(t *testing.T) {
		fake := &uploadFakeClient{page: uploadPageFixture()}
		h := newUploadHandler(t, 16, fake)

		// A long part header makes the reader consume the raw body header
		// lines until MaxBytesReader rejects the request. The body stays a
		// single valid part so the limit, not the fields, is what fails.
		var buf bytes.Buffer
		buf.WriteString("--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n")
		padding := "X-Pad: " + strings.Repeat("a", 900) + "\r\n"
		for range 1300 {
			buf.WriteString(padding)
		}
		buf.WriteString("\r\nhello\r\n--x--\r\n")

		req := newUploadRequest(t, &principal, "multipart/form-data; boundary=x", bytes.NewReader(buf.Bytes()))
		// Hide the size so the early Content-Length check cannot short-circuit
		// and the MaxBytesReader is what rejects the read.
		req.ContentLength = -1

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413; body = %s", rec.Code, rec.Body.String())
		}
		if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
			t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
		}
	})
}

func TestUploadAttachmentAuth(t *testing.T) {
	validFields := []formField{{name: "file", filename: "notes.txt", value: "hello", file: true}}

	t.Run("missing token", func(t *testing.T) {
		fake := &uploadFakeClient{page: uploadPageFixture()}
		h := newUploadHandler(t, 1<<20, fake)

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, multipartUploadRequest(t, nil, validFields...))

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("read-only token", func(t *testing.T) {
		fake := &uploadFakeClient{page: uploadPageFixture()}
		h := newUploadHandler(t, 1<<20, fake)
		principal := bridge.Principal{ID: "reader", Scopes: []bridge.Scope{bridge.ScopeRead}, AllSpaces: true}

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, multipartUploadRequest(t, &principal, validFields...))

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("page outside allowlist", func(t *testing.T) {
		page := uploadPageFixture()
		page.SpaceID = uploadOtherSpaceID
		fake := &uploadFakeClient{page: page}
		h := newUploadHandler(t, 1<<20, fake)
		principal := bridge.Principal{
			ID:            "writer",
			Scopes:        []bridge.Scope{bridge.ScopeRead, bridge.ScopePagesWrite},
			AllowedSpaces: []string{uploadSpaceID},
		}

		rec := httptest.NewRecorder()
		h.UploadAttachment(rec, multipartUploadRequest(t, &principal, validFields...))

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body = %s", rec.Code, rec.Body.String())
		}
		if fake.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want none", fake.uploadCalls)
		}
	})
}

func TestUploadAttachmentBusy(t *testing.T) {
	fake := &uploadFakeClient{page: uploadPageFixture()}
	h := newUploadHandler(t, 1<<20, fake)
	principal := writerPrincipal()

	for range uploadBodyConcurrency {
		h.uploadBodySem <- struct{}{}
	}
	t.Cleanup(func() {
		for range uploadBodyConcurrency {
			<-h.uploadBodySem
		}
	})

	rec := httptest.NewRecorder()
	h.UploadAttachment(rec, multipartUploadRequest(t, &principal,
		formField{name: "file", filename: "notes.txt", value: "hello", file: true},
	))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body = %s", rec.Code, rec.Body.String())
	}
	got := decodeUploadResponse(t, rec)
	if got.Error.Code != "server_busy" {
		t.Fatalf("error code = %q, want server_busy", got.Error.Code)
	}
	if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
		t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
	}
}

type countingReader struct {
	r     io.Reader
	reads atomic.Int32
}

func (c *countingReader) Read(p []byte) (int, error) {
	c.reads.Add(1)
	return c.r.Read(p)
}

func TestUploadAttachmentBodyLimitDoesNotRead(t *testing.T) {
	fake := &uploadFakeClient{page: uploadPageFixture()}
	h := newUploadHandler(t, 1<<20, fake)
	principal := writerPrincipal()

	contentType, body := buildMultipart(t, formField{name: "file", filename: "notes.txt", value: "hello", file: true})
	cr := &countingReader{r: bytes.NewReader(body)}
	req := newUploadRequest(t, &principal, contentType, cr)
	req.ContentLength = int64(len(body))

	for range uploadBodyConcurrency {
		h.uploadBodySem <- struct{}{}
	}
	t.Cleanup(func() {
		for range uploadBodyConcurrency {
			<-h.uploadBodySem
		}
	})

	rec := httptest.NewRecorder()
	h.UploadAttachment(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body = %s", rec.Code, rec.Body.String())
	}
	got := decodeUploadResponse(t, rec)
	if got.Error.Code != "server_busy" {
		t.Fatalf("error code = %q, want server_busy", got.Error.Code)
	}
	if n := cr.reads.Load(); n != 0 {
		t.Fatalf("body reads = %d, want 0", n)
	}
	if fake.getPageCalls != 0 || fake.uploadCalls != 0 {
		t.Fatalf("upstream calls = get %d upload %d, want none", fake.getPageCalls, fake.uploadCalls)
	}
}
