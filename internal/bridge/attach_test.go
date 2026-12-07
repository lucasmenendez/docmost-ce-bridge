package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

const uploadAttachmentID = "55555555-5555-5555-5555-555555555555"

func attachFake(fileName string) *fakeClient {
	pageID := pageA
	spaceID := spaceA
	return &fakeClient{
		page: docmost.PageContent{
			Page:    docmost.Page{ID: pageA, SpaceID: spaceA, Title: "Doc", CanEdit: boolPtr(true)},
			Content: []byte(`"# Doc"`),
		},
		uploaded: docmost.Attachment{
			ID:       uploadAttachmentID,
			FileName: fileName,
			PageID:   &pageID,
			SpaceID:  &spaceID,
		},
	}
}

func attachInput(fileName string) AttachFileInput {
	return AttachFileInput{PageID: pageA, FileName: fileName, Data: []byte("hello world")}
}

func TestAttachFileRequiresPagesWrite(t *testing.T) {
	cases := []struct {
		name string
		ctx  context.Context
		opts Options
		want error
	}{
		{"read scope", ctxWith(readPrincipal()), Options{}, ErrForbidden},
		{"read only", ctxWith(writePrincipal()), Options{ReadOnly: true}, ErrReadOnly},
		{"no principal", context.Background(), Options{}, ErrUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := attachFake("report.txt")
			svc := New(f, tc.opts, nil)
			if _, err := svc.AttachFile(tc.ctx, attachInput("report.txt")); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if f.uploadCalls != 0 {
				t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
			}
		})
	}
}

func TestAttachFileValidatesPageAndSpace(t *testing.T) {
	t.Run("page not found", func(t *testing.T) {
		f := attachFake("report.txt")
		f.err = docmost.ErrNotFound
		svc := New(f, Options{}, nil)
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("report.txt")); !errors.Is(err, ErrPageNotFound) {
			t.Fatalf("err = %v, want ErrPageNotFound", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})

	t.Run("space outside allowlist", func(t *testing.T) {
		f := attachFake("report.txt")
		svc := New(f, Options{}, nil)
		p := Principal{ID: "restricted", Scopes: []Scope{ScopeRead, ScopePagesWrite}, AllowedSpaces: []string{spaceB}}
		if _, err := svc.AttachFile(ctxWith(p), attachInput("report.txt")); !errors.Is(err, ErrPageNotFound) {
			t.Fatalf("err = %v, want ErrPageNotFound", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})

	t.Run("cannot edit", func(t *testing.T) {
		f := attachFake("report.txt")
		f.page.CanEdit = boolPtr(false)
		svc := New(f, Options{}, nil)
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("report.txt")); !errors.Is(err, ErrForbidden) {
			t.Fatalf("err = %v, want ErrForbidden", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})
}

func TestAttachFileValidatesFileName(t *testing.T) {
	names := []string{
		"",
		"   ",
		".",
		"..",
		"a/b",
		`a\b`,
		"a\nb",
		strings.Repeat("a", 256),
		"..%2Fsecret.zip",
		"%2e%2e%2fsecret.zip",
	}
	for i, name := range names {
		t.Run(fmt.Sprintf("%d", i), func(t *testing.T) {
			f := attachFake(name)
			svc := New(f, Options{}, nil)
			in := AttachFileInput{PageID: pageA, FileName: name, Data: []byte("hello world")}
			if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrValidation) {
				t.Fatalf("file_name %q: err = %v, want ErrValidation", name, err)
			}
			if f.uploadCalls != 0 {
				t.Fatalf("file_name %q: upload calls = %d, want 0", name, f.uploadCalls)
			}
		})
	}
}

func TestAttachFileValidatesSize(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		f := attachFake("report.txt")
		svc := New(f, Options{}, nil)
		in := AttachFileInput{PageID: pageA, FileName: "report.txt"}
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})

	t.Run("over limit", func(t *testing.T) {
		f := attachFake("report.txt")
		svc := New(f, Options{MaxUploadBytes: 4}, nil)
		in := AttachFileInput{PageID: pageA, FileName: "report.txt", Data: []byte("12345")}
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v, want ErrTooLarge", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})
}

func TestAttachFileMIMEByExtension(t *testing.T) {
	denied := []string{".js", ".mjs", ".cjs", ".exe", ".dll", ".bat", ".cmd", ".com", ".scr", ".msi", ".php", ".phtml", ".swf"}
	for _, ext := range denied {
		t.Run("denied"+ext, func(t *testing.T) {
			f := attachFake("file" + ext)
			svc := New(f, Options{}, nil)
			if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("file"+ext)); !errors.Is(err, ErrUnsupportedMediaType) {
				t.Fatalf("ext %s: err = %v, want ErrUnsupportedMediaType", ext, err)
			}
			if f.uploadCalls != 0 {
				t.Fatalf("ext %s: upload calls = %d, want 0", ext, f.uploadCalls)
			}
		})
	}

	allowed := []string{".png", ".pdf", ".zip", ".csv", ".log", ".svg"}
	for _, ext := range allowed {
		t.Run("allowed"+ext, func(t *testing.T) {
			f := attachFake("file" + ext)
			svc := New(f, Options{}, nil)
			if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("file"+ext)); err != nil {
				t.Fatalf("ext %s: err = %v, want nil", ext, err)
			}
		})
	}

	t.Run("declared denied with safe extension", func(t *testing.T) {
		f := attachFake("image.png")
		svc := New(f, Options{}, nil)
		in := attachInput("image.png")
		in.MIMEType = "application/javascript"
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrUnsupportedMediaType) {
			t.Fatalf("err = %v, want ErrUnsupportedMediaType", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})

	t.Run("no extension and no declared type", func(t *testing.T) {
		f := attachFake("README")
		svc := New(f, Options{}, nil)
		up, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("README"))
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if up.Attachment.MIMEType != "application/octet-stream" {
			t.Fatalf("mime type = %q, want application/octet-stream", up.Attachment.MIMEType)
		}
	})
}

func TestAttachFileReportsStoredMediaType(t *testing.T) {
	// .zzyzx is in neither Go's builtin MIME table nor the host table, so the
	// extension-derived type is application/octet-stream on every host.
	const fileName = "notes.zzyzx"

	t.Run("upstream media type", func(t *testing.T) {
		f := attachFake(fileName)
		f.uploaded.MIMEType = stringPtr("text/plain")
		svc := New(f, Options{}, nil)
		up, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput(fileName))
		if err != nil {
			t.Fatalf("AttachFile: %v", err)
		}
		if up.Attachment.MIMEType != "text/plain" {
			t.Fatalf("mime type = %q, want text/plain", up.Attachment.MIMEType)
		}
		if up.Attachment.Kind != AttachmentKindFile {
			t.Fatalf("kind = %q, want file", up.Attachment.Kind)
		}
	})

	t.Run("falls back to extension", func(t *testing.T) {
		f := attachFake(fileName)
		svc := New(f, Options{}, nil)
		up, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput(fileName))
		if err != nil {
			t.Fatalf("AttachFile: %v", err)
		}
		if up.Attachment.MIMEType != "application/octet-stream" {
			t.Fatalf("mime type = %q, want application/octet-stream", up.Attachment.MIMEType)
		}
		if up.Attachment.Kind != AttachmentKindFile {
			t.Fatalf("kind = %q, want file", up.Attachment.Kind)
		}
	})
}

func TestImageUploadExtensions(t *testing.T) {
	cases := []struct {
		fileName string
		want     bool
	}{
		{"diagram.heic", true},
		{"photo.HEIF", true},
		{"notes.txt", false},
	}
	for _, tc := range cases {
		if got := isImageUploadExtension(tc.fileName); got != tc.want {
			t.Errorf("isImageUploadExtension(%q) = %t, want %t", tc.fileName, got, tc.want)
		}
	}
}

func TestAttachFileReturnsMetadataAndMarkdown(t *testing.T) {
	data := []byte("hello world")
	f := attachFake("my file #1.png")
	svc := New(f, Options{}, nil)
	up, err := svc.AttachFile(ctxWith(writePrincipal()), AttachFileInput{
		PageID:   pageA,
		FileName: "my file #1.png",
		Data:     data,
	})
	if err != nil {
		t.Fatalf("AttachFile: %v", err)
	}

	wantPath := "/api/files/" + uploadAttachmentID + "/my%20file%20%231.png"
	if up.Path != wantPath {
		t.Fatalf("path = %q, want %q", up.Path, wantPath)
	}
	if up.URL != up.Path {
		t.Fatalf("url = %q, want relative path %q", up.URL, up.Path)
	}
	sum := sha256.Sum256(data)
	if want := hex.EncodeToString(sum[:]); up.SHA256 != want {
		t.Fatalf("sha256 = %q, want %q", up.SHA256, want)
	}
	if up.Bytes != int64(len(data)) {
		t.Fatalf("bytes = %d, want %d", up.Bytes, len(data))
	}
	if want := "[" + "my file #1.png" + "](" + wantPath + ")"; up.Markdown != want {
		t.Fatalf("markdown = %q, want %q", up.Markdown, want)
	}
	if up.Attachment.FileName != "my file #1.png" || up.Attachment.ID != uploadAttachmentID {
		t.Fatalf("attachment = %+v", up.Attachment)
	}
	if up.Attachment.SpaceID != spaceA {
		t.Fatalf("attachment space_id = %q, want %q", up.Attachment.SpaceID, spaceA)
	}
	if f.uploadParams.PageID != pageA || f.uploadParams.FileName != "my file #1.png" {
		t.Fatalf("upload params = %+v", f.uploadParams)
	}
	if string(f.uploadParams.Data) != string(data) {
		t.Fatal("upload data does not match the input bytes")
	}

	t.Run("escapes markdown label", func(t *testing.T) {
		f := attachFake("a[b]c.txt")
		svc := New(f, Options{}, nil)
		up, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("a[b]c.txt"))
		if err != nil {
			t.Fatalf("AttachFile: %v", err)
		}
		wantPath := "/api/files/" + uploadAttachmentID + "/" + url.PathEscape("a[b]c.txt")
		if want := `[a\[b\]c.txt](` + wantPath + `)`; up.Markdown != want {
			t.Fatalf("markdown = %q, want %q", up.Markdown, want)
		}
	})

	t.Run("image embed", func(t *testing.T) {
		f := attachFake("image.png")
		svc := New(f, Options{}, nil)
		in := attachInput("image.png")
		in.As = EmbedImage
		up, err := svc.AttachFile(ctxWith(writePrincipal()), in)
		if err != nil {
			t.Fatalf("AttachFile: %v", err)
		}
		if !strings.HasPrefix(up.Markdown, "![image.png](") {
			t.Fatalf("markdown = %q, want an image embed", up.Markdown)
		}
	})

	t.Run("image embed requires an image", func(t *testing.T) {
		f := attachFake("doc.pdf")
		svc := New(f, Options{}, nil)
		in := attachInput("doc.pdf")
		in.As = EmbedImage
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})

	t.Run("image embed requires an image extension", func(t *testing.T) {
		f := attachFake("image")
		svc := New(f, Options{}, nil)
		in := attachInput("image")
		in.MIMEType = "image/png"
		in.As = EmbedImage
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})
}

func TestAttachFileImageEmbedExtensions(t *testing.T) {
	t.Run("heic without a declared type", func(t *testing.T) {
		f := attachFake("diagram.heic")
		svc := New(f, Options{}, nil)
		in := attachInput("diagram.heic")
		in.As = EmbedImage
		up, err := svc.AttachFile(ctxWith(writePrincipal()), in)
		if err != nil {
			t.Fatalf("AttachFile: %v", err)
		}
		if f.uploadCalls != 1 {
			t.Fatalf("upload calls = %d, want 1", f.uploadCalls)
		}
		if !strings.HasPrefix(up.Markdown, "![diagram.heic](") {
			t.Fatalf("markdown = %q, want an image embed", up.Markdown)
		}
	})

	t.Run("text is rejected before upload", func(t *testing.T) {
		f := attachFake("notes.txt")
		svc := New(f, Options{}, nil)
		in := attachInput("notes.txt")
		in.As = EmbedImage
		if _, err := svc.AttachFile(ctxWith(writePrincipal()), in); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		if f.uploadCalls != 0 {
			t.Fatalf("upload calls = %d, want 0", f.uploadCalls)
		}
	})
}

func TestAttachFileUpstreamErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"forbidden", docmost.ErrForbidden, ErrForbidden},
		{"not found", docmost.ErrNotFound, ErrPageNotFound},
		{"too large", docmost.ErrTooLarge, ErrTooLarge},
		{"timeout", docmost.ErrTimeout, ErrOutcomeUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := attachFake("report.txt")
			f.uploadErr = tc.err
			svc := New(f, Options{}, nil)
			if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("report.txt")); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestAttachFileRejectsUpstreamMismatch(t *testing.T) {
	otherPage := pageB
	cases := []struct {
		name string
		edit func(*docmost.Attachment)
	}{
		{"missing id", func(a *docmost.Attachment) { a.ID = "" }},
		{"missing file name", func(a *docmost.Attachment) { a.FileName = "" }},
		{"other page", func(a *docmost.Attachment) { a.PageID = &otherPage }},
		{"missing page", func(a *docmost.Attachment) { a.PageID = nil }},
		{"other space", func(a *docmost.Attachment) {
			otherSpace := spaceB
			a.SpaceID = &otherSpace
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := attachFake("report.txt")
			tc.edit(&f.uploaded)
			svc := New(f, Options{}, nil)
			if _, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("report.txt")); !errors.Is(err, ErrUpstream) {
				t.Fatalf("err = %v, want ErrUpstream", err)
			}
		})
	}
}

// blockingUploadClient holds UploadAttachment calls open until release is
// closed, so the shared upload limit can be exercised deterministically.
type blockingUploadClient struct {
	DocmostClient
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	uploads int
}

func (f *blockingUploadClient) GetPage(context.Context, docmost.GetPageParams) (docmost.PageContent, error) {
	return docmost.PageContent{
		Page:    docmost.Page{ID: pageA, SpaceID: spaceA, Title: "Doc", CanEdit: boolPtr(true)},
		Content: []byte(`"# Doc"`),
	}, nil
}

func (f *blockingUploadClient) UploadAttachment(ctx context.Context, p docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	f.mu.Lock()
	f.uploads++
	f.mu.Unlock()

	f.started <- struct{}{}
	select {
	case <-f.release:
	case <-ctx.Done():
		return docmost.Attachment{}, ctx.Err()
	}

	pageID := pageA
	spaceID := spaceA
	return docmost.Attachment{
		ID:       uploadAttachmentID,
		FileName: p.FileName,
		PageID:   &pageID,
		SpaceID:  &spaceID,
	}, nil
}

func (f *blockingUploadClient) uploadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads
}

func TestAttachFileSharedUploadLimit(t *testing.T) {
	f := &blockingUploadClient{
		started: make(chan struct{}, maxConcurrentUploads+1),
		release: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(f.release) }) }
	defer release()

	svc := New(f, Options{}, nil)
	ctx := ctxWith(writePrincipal())

	var wg sync.WaitGroup
	errs := make(chan error, maxConcurrentUploads)
	for range maxConcurrentUploads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.AttachFile(ctx, attachInput("report.txt"))
			errs <- err
		}()
	}

	for i := range maxConcurrentUploads {
		select {
		case <-f.started:
		case <-time.After(5 * time.Second):
			t.Fatalf("upload %d did not start", i)
		}
	}
	if got := f.uploadCount(); got != maxConcurrentUploads {
		t.Fatalf("uploads in flight = %d, want %d", got, maxConcurrentUploads)
	}

	// A fifth call fails fast without reaching the upstream upload.
	if _, err := svc.AttachFile(ctx, attachInput("report.txt")); !errors.Is(err, ErrServerBusy) {
		t.Fatalf("fifth AttachFile err = %v, want ErrServerBusy", err)
	}
	if got := f.uploadCount(); got != maxConcurrentUploads {
		t.Fatalf("uploads after busy = %d, want %d", got, maxConcurrentUploads)
	}

	release()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("AttachFile calls did not finish after release")
	}
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("AttachFile err = %v, want nil", err)
		}
	}
}

func TestAttachFileFillsMissingSpace(t *testing.T) {
	f := attachFake("report.txt")
	f.uploaded.SpaceID = nil
	svc := New(f, Options{}, nil)

	up, err := svc.AttachFile(ctxWith(writePrincipal()), attachInput("report.txt"))
	if err != nil {
		t.Fatalf("AttachFile: %v", err)
	}
	if up.Attachment.SpaceID != spaceA {
		t.Fatalf("attachment space_id = %q, want %q", up.Attachment.SpaceID, spaceA)
	}
}

func TestServiceMaxUploadBytes(t *testing.T) {
	if got := New(&fakeClient{}, Options{}, nil).MaxUploadBytes(); got != defaultMaxUploadBytes {
		t.Fatalf("default max upload bytes = %d, want %d", got, defaultMaxUploadBytes)
	}
	if got := New(&fakeClient{}, Options{MaxUploadBytes: 1024}, nil).MaxUploadBytes(); got != 1024 {
		t.Fatalf("max upload bytes = %d, want 1024", got)
	}
}
