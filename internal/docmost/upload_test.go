package docmost

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

const (
	testUploadPageID = "44444444-4444-4444-4444-444444444444"
	testUploadName   = "note.txt"
	testUploadData   = "hello docmost\n"
)

func uploadResponse(pageID string) string {
	return `{"id":"` + testAttachmentID + `","fileName":"` + testUploadName +
		`","fileExt":"txt","fileSize":14,"mimeType":"text/plain","pageId":"` + pageID +
		`","spaceId":"` + testAttachmentSP + `","type":"attachment",` +
		`"createdAt":"2026-12-06T20:00:00.000Z","url":"https://docs.example.com/api/files/` +
		testAttachmentID + `/` + testUploadName + `"}`
}

func writeLogin(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
	_, _ = w.Write([]byte(`{"success":true}`))
}

func TestUploadAttachment(t *testing.T) {
	var (
		method, path, contentType, accept string
		contentLength                     int64
		body                              []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			writeLogin(w)
		case fileUploadPath:
			method = r.Method
			path = r.URL.Path
			contentType = r.Header.Get("Content-Type")
			accept = r.Header.Get("Accept")
			contentLength = r.ContentLength
			body, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(uploadResponse(testUploadPageID)))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	att, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
		PageID:   testUploadPageID,
		FileName: testUploadName,
		Data:     []byte(testUploadData),
	})
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}

	if method != http.MethodPost {
		t.Fatalf("method = %q, want POST", method)
	}
	if path != fileUploadPath {
		t.Fatalf("path = %q, want %q", path, fileUploadPath)
	}
	if accept != "application/json" {
		t.Fatalf("Accept = %q, want application/json", accept)
	}
	if contentLength != int64(len(body)) || contentLength == 0 {
		t.Fatalf("Content-Length = %d, body = %d bytes", contentLength, len(body))
	}

	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("Content-Type %q: %v", contentType, err)
	}
	if mediaType != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("Content-Type = %q, want multipart/form-data with boundary", contentType)
	}

	pageIdx := bytes.Index(body, []byte(`name="pageId"`))
	fileIdx := bytes.Index(body, []byte(`filename="`+testUploadName+`"`))
	if pageIdx < 0 || fileIdx < 0 {
		t.Fatalf("body missing pageId or file part: %q", body)
	}
	if pageIdx > fileIdx {
		t.Fatalf("pageId at %d after file at %d, want pageId first", pageIdx, fileIdx)
	}

	for _, field := range []string{
		"attachmentId", "templateId", "type", "draftId", "publishId",
		"baseAttachmentId", "previousAttachmentId", "expectedCheckpointId",
	} {
		if bytes.Contains(body, []byte(`name="`+field+`"`)) {
			t.Fatalf("body must not contain the %q field: %q", field, body)
		}
	}

	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var parts []string
	var gotPageID, gotFile string
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read multipart: %v", err)
		}
		parts = append(parts, part.FormName())
		switch part.FormName() {
		case "pageId":
			value, _ := io.ReadAll(part)
			gotPageID = string(value)
		case "file":
			if part.FileName() != testUploadName {
				t.Fatalf("file name = %q, want %q", part.FileName(), testUploadName)
			}
			value, _ := io.ReadAll(part)
			gotFile = string(value)
		}
	}
	if len(parts) != 2 || parts[0] != "pageId" || parts[1] != "file" {
		t.Fatalf("multipart parts = %v, want [pageId file]", parts)
	}
	if gotPageID != testUploadPageID {
		t.Fatalf("pageId = %q, want %q", gotPageID, testUploadPageID)
	}
	if gotFile != testUploadData {
		t.Fatalf("file = %q, want %q", gotFile, testUploadData)
	}

	if att.ID != testAttachmentID || att.FileName != testUploadName {
		t.Fatalf("attachment = %+v", att)
	}
	if att.FileSize == nil || int64(*att.FileSize) != 14 {
		t.Fatalf("fileSize = %v, want 14", att.FileSize)
	}
	if att.MIMEType == nil || *att.MIMEType != "text/plain" {
		t.Fatalf("mimeType = %v, want text/plain", att.MIMEType)
	}
	if att.PageID == nil || *att.PageID != testUploadPageID {
		t.Fatalf("pageId = %v, want %q", att.PageID, testUploadPageID)
	}
	if att.SpaceID == nil || *att.SpaceID != testAttachmentSP {
		t.Fatalf("spaceId = %v, want %q", att.SpaceID, testAttachmentSP)
	}
	if att.CreatedAt == nil {
		t.Fatal("createdAt = nil, want a timestamp")
	}
	if att.URL == "" {
		t.Fatal("url = empty, want the absolute attachment URL")
	}
}

func TestUploadAttachmentEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			writeLogin(w)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"status":200,"data":` + uploadResponse(testUploadPageID) + `}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	att, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
		PageID:   testUploadPageID,
		FileName: testUploadName,
		Data:     []byte(testUploadData),
	})
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	if att.ID != testAttachmentID || att.URL == "" {
		t.Fatalf("attachment = %+v", att)
	}
}

func TestUploadAttachmentRenewsSessionOnce(t *testing.T) {
	var uploads, logins atomic.Int32
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			logins.Add(1)
			writeLogin(w)
		case fileUploadPath:
			body, _ := io.ReadAll(r.Body)
			bodies = append(bodies, body)
			if uploads.Add(1) == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(uploadResponse(testUploadPageID)))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
		PageID:   testUploadPageID,
		FileName: testUploadName,
		Data:     []byte(testUploadData),
	}); err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}

	if got := uploads.Load(); got != 2 {
		t.Fatalf("uploads = %d, want 2", got)
	}
	if got := logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2", got)
	}
	if len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatalf("replayed body differs from the first attempt")
	}
	if !bytes.Contains(bodies[1], []byte(testUploadData)) {
		t.Fatal("replayed body is missing the file bytes")
	}
}

func TestUploadAttachmentNetworkErrorIsOutcomeUnknown(t *testing.T) {
	var uploads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			writeLogin(w)
			return
		}
		uploads.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	_, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
		PageID:   testUploadPageID,
		FileName: testUploadName,
		Data:     []byte(testUploadData),
	})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
	if got := uploads.Load(); got != 1 {
		t.Fatalf("uploads = %d, want 1 (never retried)", got)
	}
}

func TestUploadAttachmentErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   error
	}{
		{name: "forbidden", status: http.StatusForbidden, want: ErrForbidden},
		{name: "not found", status: http.StatusNotFound, want: ErrNotFound},
		{name: "too large", status: http.StatusRequestEntityTooLarge, want: ErrTooLarge},
		{name: "rate limited", status: http.StatusTooManyRequests, want: ErrRateLimited},
		{name: "server error", status: http.StatusInternalServerError, want: ErrUpstream},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == loginPath {
					writeLogin(w)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"nope"}`))
			}))
			defer srv.Close()

			c := newTestClient(t, srv.URL, 0)
			_, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
				PageID:   testUploadPageID,
				FileName: testUploadName,
				Data:     []byte(testUploadData),
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("status %d: err = %v, want %v", tc.status, err, tc.want)
			}
			if errors.Is(err, ErrOutcomeUnknown) {
				t.Fatalf("status %d: err = %v, want a definitive status error", tc.status, err)
			}
		})
	}
}

func TestUploadAttachmentRejectsMissingIdentity(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "missing id", body: `{"fileName":"` + testUploadName + `","pageId":"` + testUploadPageID + `"}`},
		{name: "missing file name", body: `{"id":"` + testAttachmentID + `","pageId":"` + testUploadPageID + `"}`},
		{name: "missing page id", body: `{"id":"` + testAttachmentID + `","fileName":"` + testUploadName + `"}`},
		{name: "wrong page id", body: `{"id":"` + testAttachmentID + `","fileName":"` + testUploadName + `","pageId":"55555555-5555-5555-5555-555555555555"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == loginPath {
					writeLogin(w)
					return
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := newTestClient(t, srv.URL, 0)
			_, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
				PageID:   testUploadPageID,
				FileName: testUploadName,
				Data:     []byte(testUploadData),
			})
			if !errors.Is(err, ErrProtocol) {
				t.Fatalf("err = %v, want ErrProtocol", err)
			}
		})
	}
}

func TestUploadAttachmentDoesNotFollowRedirects(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer target.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			writeLogin(w)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	_, err := c.UploadAttachment(context.Background(), UploadAttachmentParams{
		PageID:   testUploadPageID,
		FileName: testUploadName,
		Data:     []byte(testUploadData),
	})
	if err == nil {
		t.Fatal("expected an error for redirect")
	}
	if followed.Load() {
		t.Fatal("client followed the redirect")
	}
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream for the 302 response", err)
	}
}
