package docmost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

const (
	testAttachmentID = "01a24bfd-23ec-779e-b446-effe52043372"
	testAttachmentPN = "33333333-3333-3333-3333-333333333333"
	testAttachmentSP = "11111111-1111-1111-1111-111111111111"
)

func TestListPageAttachments(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case pageAttachmentsPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"` + testAttachmentID + `","fileName":"shot.png","fileSize":"128","mimeType":"image/png","pageId":"` + testAttachmentPN + `","spaceId":"` + testAttachmentSP + `"}],"meta":{"hasNextPage":true,"nextCursor":"next"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	list, err := c.ListPageAttachments(context.Background(), ListPageAttachmentsParams{
		PageID: testAttachmentPN,
		Limit:  10,
		Cursor: "cur",
	})
	if err != nil {
		t.Fatalf("ListPageAttachments: %v", err)
	}
	if payload["pageId"] != testAttachmentPN || payload["cursor"] != "cur" || payload["limit"] != float64(10) {
		t.Fatalf("payload = %#v", payload)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(list.Items))
	}
	item := list.Items[0]
	if item.ID != testAttachmentID || item.FileName != "shot.png" {
		t.Fatalf("item = %+v", item)
	}
	if item.FileSize == nil || int64(*item.FileSize) != 128 {
		t.Fatalf("file size = %v, want 128", item.FileSize)
	}
	if item.MIMEType == nil || *item.MIMEType != "image/png" {
		t.Fatalf("mime type = %v", item.MIMEType)
	}
	if !list.HasMore || list.NextCursor != "next" {
		t.Fatalf("pagination = %+v", list)
	}
}

func TestGetAttachmentInfo(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case fileInfoPath:
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode payload: %v", err)
			}
			_, _ = w.Write([]byte(`{"id":"` + testAttachmentID + `","fileName":"shot.png","fileSize":128,"mimeType":"image/png","pageId":"` + testAttachmentPN + `","spaceId":"` + testAttachmentSP + `"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	info, err := c.GetAttachmentInfo(context.Background(), testAttachmentID)
	if err != nil {
		t.Fatalf("GetAttachmentInfo: %v", err)
	}
	if payload["attachmentId"] != testAttachmentID {
		t.Fatalf("payload = %#v", payload)
	}
	if info.ID != testAttachmentID || info.FileSize == nil || int64(*info.FileSize) != 128 {
		t.Fatalf("info = %+v", info)
	}
}

func TestDownloadAttachment(t *testing.T) {
	var accepted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case filesPath + testAttachmentID + "/shot.png":
			accepted = r.Header.Get("Accept")
			if _, err := r.Cookie(authToken); err != nil {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("png"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	file, err := c.DownloadAttachment(context.Background(), DownloadAttachmentParams{
		AttachmentID: testAttachmentID,
		FileName:     "shot.png",
		MaxBytes:     1024,
	})
	if err != nil {
		t.Fatalf("DownloadAttachment: %v", err)
	}
	if string(file.Data) != "png" {
		t.Fatalf("data = %q, want png", file.Data)
	}
	if accepted != "*/*" {
		t.Fatalf("Accept = %q, want */*", accepted)
	}
}

func TestDownloadAttachmentRenewsSessionOnce(t *testing.T) {
	var logins atomic.Int32
	var fileRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case loginPath:
			logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
		case filesPath + testAttachmentID + "/shot.png":
			if fileRequests.Add(1) == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("png"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	file, err := c.DownloadAttachment(context.Background(), DownloadAttachmentParams{
		AttachmentID: testAttachmentID,
		FileName:     "shot.png",
		MaxBytes:     1024,
	})
	if err != nil {
		t.Fatalf("DownloadAttachment: %v", err)
	}
	if string(file.Data) != "png" {
		t.Fatalf("data = %q", file.Data)
	}
	if got := logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2", got)
	}
}

func TestDownloadAttachmentTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write(make([]byte, 100))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	_, err := c.DownloadAttachment(context.Background(), DownloadAttachmentParams{
		AttachmentID: testAttachmentID,
		FileName:     "shot.png",
		MaxBytes:     10,
	})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
}

func TestDownloadAttachmentDoesNotFollowRedirects(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
	}))
	defer target.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: authToken, Value: "tok"})
			return
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, 0)
	if _, err := c.DownloadAttachment(context.Background(), DownloadAttachmentParams{
		AttachmentID: testAttachmentID,
		FileName:     "shot.png",
		MaxBytes:     1024,
	}); err == nil {
		t.Fatal("expected error for redirect")
	}
	if followed.Load() {
		t.Fatal("client followed redirect")
	}
}
