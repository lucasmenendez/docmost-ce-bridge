package bridge

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

const attachmentID = "01a24bfd-23ec-779e-b446-effe52043372"

func stringPtr(value string) *string { return &value }

func sizePtr(value int64) *docmost.FileSize {
	size := docmost.FileSize(value)
	return &size
}

func TestListAttachmentsChecksRealSpace(t *testing.T) {
	fake := &fakeClient{
		page: docmost.PageContent{Page: docmost.Page{ID: pageB, SpaceID: spaceB}},
	}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	_, err := svc.ListAttachments(ctxWith(p), ListAttachmentsInput{PageID: pageB})
	if !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("err = %v, want ErrPageNotFound", err)
	}
}

func TestListAttachmentsFiltersBySpace(t *testing.T) {
	fake := &fakeClient{
		page: docmost.PageContent{Page: docmost.Page{ID: pageA, SpaceID: spaceA}},
		attachments: docmost.AttachmentList{Items: []docmost.Attachment{
			{ID: attachmentID, FileName: "visible.png", PageID: stringPtr(pageA), SpaceID: stringPtr(spaceA), MIMEType: stringPtr("image/png")},
			{ID: "11111111-2222-3333-4444-555555555555", FileName: "hidden.png", PageID: stringPtr(pageA), SpaceID: stringPtr(spaceB), MIMEType: stringPtr("image/png")},
		}, HasMore: true, NextCursor: "next"},
	}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	result, err := svc.ListAttachments(ctxWith(p), ListAttachmentsInput{PageID: pageA})
	if err != nil {
		t.Fatalf("ListAttachments: %v", err)
	}
	if len(result.Items) != 1 || result.Items[0].FileName != "visible.png" {
		t.Fatalf("items = %+v", result.Items)
	}
	if result.HasMore == nil || !*result.HasMore || result.NextCursor != "next" {
		t.Fatalf("pagination = %+v, want has_more=true next_cursor=next", result)
	}
	if fake.attachmentListParams.PageID != pageA || fake.attachmentListParams.Limit != DefaultLimits().DefaultPageSize {
		t.Fatalf("params = %+v", fake.attachmentListParams)
	}
}

func TestGetAttachmentRejectsForbiddenSpace(t *testing.T) {
	fake := &fakeClient{attachment: docmost.Attachment{
		ID:       attachmentID,
		FileName: "shot.png",
		PageID:   stringPtr(pageB),
		SpaceID:  stringPtr(spaceB),
	}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	_, err := svc.GetAttachment(ctxWith(p), GetAttachmentInput{AttachmentID: attachmentID})
	if !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("err = %v, want ErrAttachmentNotFound", err)
	}
}

func TestGetAttachmentClassifiesImage(t *testing.T) {
	fake := &fakeClient{
		attachment: docmost.Attachment{
			ID:       attachmentID,
			FileName: "shot.png",
			FileSize: sizePtr(3),
			PageID:   stringPtr(pageA),
			SpaceID:  stringPtr(spaceA),
			MIMEType: stringPtr("image/png"),
		},
		attachmentFile: docmost.AttachmentFile{Data: []byte("png")},
	}
	svc := New(fake, Options{}, nil)
	out, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if out.Kind != AttachmentKindImage || out.Render != RenderImage || !out.Inline {
		t.Fatalf("classification = %+v", out)
	}
	if out.ContentType != "image/png" || out.Size == nil || *out.Size != 3 {
		t.Fatalf("metadata = %+v", out)
	}
}

func TestGetAttachmentRejectsDeniedMIME(t *testing.T) {
	fake := &fakeClient{attachment: docmost.Attachment{
		ID:       attachmentID,
		FileName: "run.js",
		PageID:   stringPtr(pageA),
		SpaceID:  stringPtr(spaceA),
		MIMEType: stringPtr("application/javascript"),
	}}
	svc := New(fake, Options{}, nil)
	_, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
	if !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("err = %v, want ErrUnsupportedMediaType", err)
	}
}

func TestGetAttachmentValidatesMaxBytes(t *testing.T) {
	svc := New(&fakeClient{}, Options{MaxAttachmentBytes: 100}, nil)
	_, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID, MaxBytes: 101})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
	_, err = svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID, MaxBytes: -1})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestGetAttachmentSanitizesFileName(t *testing.T) {
	fake := &fakeClient{
		attachment: docmost.Attachment{
			ID:       attachmentID,
			FileName: "../../evil\r\n.png",
			PageID:   stringPtr(pageA),
			SpaceID:  stringPtr(spaceA),
			MIMEType: stringPtr("image/png"),
		},
		attachmentFile: docmost.AttachmentFile{Data: []byte("png")},
	}
	svc := New(fake, Options{}, nil)
	out, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if strings.ContainsAny(out.FileName, "/\\\r\n") {
		t.Fatalf("file name = %q", out.FileName)
	}
	if fake.downloadParams.FileName != out.FileName {
		t.Fatalf("download file name = %q, want %q", fake.downloadParams.FileName, out.FileName)
	}
}

func TestGetAttachmentDetectsMissingMIME(t *testing.T) {
	fake := &fakeClient{
		attachment: docmost.Attachment{
			ID:       attachmentID,
			FileName: "shot.png",
			PageID:   stringPtr(pageA),
			SpaceID:  stringPtr(spaceA),
		},
		attachmentFile: docmost.AttachmentFile{Data: []byte("\x89PNG\r\n\x1a\n")},
	}
	svc := New(fake, Options{}, nil)
	out, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
	if err != nil {
		t.Fatalf("GetAttachment: %v", err)
	}
	if out.ContentType != "image/png" || out.Kind != AttachmentKindImage {
		t.Fatalf("classification = %+v", out)
	}
}

func TestGetPageIncludesAttachments(t *testing.T) {
	fake := &fakeClient{
		page: docmost.PageContent{
			Page:    docmost.Page{ID: pageA, SpaceID: spaceA, Title: "Doc"},
			Content: []byte(`"# Doc"`),
		},
		attachments: docmost.AttachmentList{Items: []docmost.Attachment{{
			ID:       attachmentID,
			FileName: "shot.png",
			PageID:   stringPtr(pageA),
			SpaceID:  stringPtr(spaceA),
			MIMEType: stringPtr("image/png"),
		}}, NextCursor: "next"},
	}
	svc := New(fake, Options{}, nil)
	out, err := svc.GetPage(ctxWith(readPrincipal()), GetPageInput{
		PageID:             pageA,
		IncludeAttachments: true,
	})
	if err != nil {
		t.Fatalf("GetPage: %v", err)
	}
	if out.Attachments == nil || len(out.Attachments.Items) != 1 || out.Attachments.NextCursor != "next" {
		t.Fatalf("attachments = %+v", out.Attachments)
	}

	without, err := svc.GetPage(ctxWith(readPrincipal()), GetPageInput{PageID: pageA})
	if err != nil {
		t.Fatalf("GetPage: %v", err)
	}
	if without.Attachments != nil {
		t.Fatalf("attachments = %+v, want nil", without.Attachments)
	}
}

func TestGetAttachmentActiveContentIsNotInline(t *testing.T) {
	cases := []struct {
		name     string
		mimeType string
		kind     AttachmentKind
	}{
		{name: "svg", mimeType: "image/svg+xml", kind: AttachmentKindImage},
		{name: "pdf", mimeType: "application/pdf", kind: AttachmentKindPDF},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeClient{
				attachment: docmost.Attachment{
					ID:       attachmentID,
					FileName: "file",
					PageID:   stringPtr(pageA),
					SpaceID:  stringPtr(spaceA),
					MIMEType: stringPtr(tc.mimeType),
				},
				attachmentFile: docmost.AttachmentFile{Data: []byte("<svg/>")},
			}
			svc := New(fake, Options{}, nil)
			out, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
			if err != nil {
				t.Fatalf("GetAttachment: %v", err)
			}
			if out.Kind != tc.kind {
				t.Fatalf("kind = %q, want %q", out.Kind, tc.kind)
			}
			if out.Render != RenderBinary || out.Inline {
				t.Fatalf("render = %q inline=%t, want binary and not inline", out.Render, out.Inline)
			}
		})
	}
}

func TestGetAttachmentRejectsDeniedResolvedMIME(t *testing.T) {
	fake := &fakeClient{
		attachment: docmost.Attachment{
			ID:       attachmentID,
			FileName: "file",
			PageID:   stringPtr(pageA),
			SpaceID:  stringPtr(spaceA),
		},
		attachmentFile: docmost.AttachmentFile{
			Data:        []byte("alert(1)"),
			ContentType: "text/javascript",
		},
	}
	svc := New(fake, Options{}, nil)
	_, err := svc.GetAttachment(ctxWith(readPrincipal()), GetAttachmentInput{AttachmentID: attachmentID})
	if !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("err = %v, want ErrUnsupportedMediaType", err)
	}
}

func TestResolveMIME(t *testing.T) {
	cases := []struct {
		name     string
		declared string
		header   string
		fileName string
		data     []byte
		want     string
	}{
		{name: "declared wins", declared: "image/png", header: "text/html", fileName: "file.txt", want: "image/png"},
		{name: "octet-stream falls through to extension", declared: "application/octet-stream", fileName: "file.PNG", want: "image/png"},
		{name: "header fallback", header: "text/plain", fileName: "file", want: "text/plain"},
		{name: "detect fallback", fileName: "file", data: []byte("hello"), want: "text/plain; charset=utf-8"},
		{name: "unknown", fileName: "file", want: "application/octet-stream"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveMIME(tc.declared, tc.header, tc.fileName, tc.data)
			if got != tc.want {
				t.Fatalf("resolveMIME() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSanitizeFileName(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		fallback string
		want     string
	}{
		{name: "traversal", value: "../../evil.png", fallback: "id", want: "_.._evil.png"},
		{name: "dots only", value: "...", fallback: "id", want: "id"},
		{name: "whitespace", value: "   ", fallback: "id", want: "id"},
		{name: "control only", value: "\x00\x01", fallback: "id", want: "__"},
		{name: "long", value: strings.Repeat("é", 200), fallback: "id", want: strings.Repeat("é", 127)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeFileName(tc.value, tc.fallback)
			if got != tc.want {
				t.Fatalf("sanitizeFileName() = %q, want %q", got, tc.want)
			}
			if len(got) > 255 || !utf8.ValidString(got) {
				t.Fatalf("sanitizeFileName() = %q, want <=255 valid UTF-8 bytes", got)
			}
		})
	}
}

func TestListAttachmentsValidatesCursor(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	_, err := svc.ListAttachments(ctxWith(readPrincipal()), ListAttachmentsInput{
		PageID: pageA,
		Cursor: strings.Repeat("x", 2049),
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}
