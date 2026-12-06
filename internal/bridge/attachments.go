package bridge

import (
	"context"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// ListAttachments returns the file attachments of a page.
func (s *Service) ListAttachments(ctx context.Context, in ListAttachmentsInput) (ListResult[Attachment], error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return ListResult[Attachment]{}, err
	}
	if err := validateID("page_id", in.PageID); err != nil {
		return ListResult[Attachment]{}, err
	}
	limit, err := s.pageSize(in.Limit)
	if err != nil {
		return ListResult[Attachment]{}, err
	}
	cursor, err := validateCursor(in.Cursor)
	if err != nil {
		return ListResult[Attachment]{}, err
	}

	page, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.PageID, Format: string(FormatMarkdown)})
	if err != nil {
		return ListResult[Attachment]{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(page.SpaceID) {
		return ListResult[Attachment]{}, ErrPageNotFound
	}
	return s.listAttachments(ctx, p, page.Page, limit, cursor)
}

// GetAttachment downloads an attachment after resolving and checking its real
// page space and applying the media policy.
func (s *Service) GetAttachment(ctx context.Context, in GetAttachmentInput) (AttachmentDownload, error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return AttachmentDownload{}, err
	}
	if err := validateID("attachment_id", in.AttachmentID); err != nil {
		return AttachmentDownload{}, err
	}
	maxBytes := s.opts.MaxAttachmentBytes
	if in.MaxBytes < 0 {
		return AttachmentDownload{}, validationError("max_bytes must not be negative")
	}
	if in.MaxBytes > 0 {
		if in.MaxBytes > maxBytes {
			return AttachmentDownload{}, validationError("max_bytes must be at most %d", maxBytes)
		}
		maxBytes = in.MaxBytes
	}

	info, err := s.client.GetAttachmentInfo(ctx, in.AttachmentID)
	if err != nil {
		return AttachmentDownload{}, mapDocmost(err, ErrAttachmentNotFound)
	}
	if info.PageID == nil || *info.PageID == "" || info.SpaceID == nil || *info.SpaceID == "" {
		return AttachmentDownload{}, ErrAttachmentNotFound
	}
	if !p.CanAccessSpace(*info.SpaceID) {
		return AttachmentDownload{}, ErrAttachmentNotFound
	}

	declared := ""
	if info.MIMEType != nil {
		declared = strings.TrimSpace(*info.MIMEType)
	}
	if isDeniedMIME(declared) {
		return AttachmentDownload{}, ErrUnsupportedMediaType
	}

	fileName := sanitizeFileName(info.FileName, in.AttachmentID)
	file, err := s.client.DownloadAttachment(ctx, docmost.DownloadAttachmentParams{
		AttachmentID: in.AttachmentID,
		FileName:     fileName,
		MaxBytes:     maxBytes,
	})
	if err != nil {
		return AttachmentDownload{}, mapDocmost(err, ErrAttachmentNotFound)
	}

	contentType := resolveMIME(declared, file.ContentType, fileName, file.Data)
	if isDeniedMIME(contentType) {
		return AttachmentDownload{}, ErrUnsupportedMediaType
	}
	attachment := normalizeAttachmentWith(info, fileName, contentType)
	return AttachmentDownload{
		Attachment:  attachment,
		Data:        file.Data,
		ContentType: contentType,
		Render:      renderMode(contentType, file.Data),
		Inline:      inlineSafe(contentType),
	}, nil
}

func (s *Service) listAttachments(ctx context.Context, p Principal, page docmost.Page, limit int, cursor string) (ListResult[Attachment], error) {
	list, err := s.client.ListPageAttachments(ctx, docmost.ListPageAttachmentsParams{
		PageID: page.ID,
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return ListResult[Attachment]{}, mapDocmost(err, ErrPageNotFound)
	}
	items := make([]Attachment, 0, len(list.Items))
	for _, attachment := range list.Items {
		if attachment.PageID == nil || *attachment.PageID != page.ID {
			continue
		}
		if attachment.SpaceID == nil || !p.CanAccessSpace(*attachment.SpaceID) {
			continue
		}
		items = append(items, normalizeAttachment(attachment))
	}
	hasMore := list.HasMore
	return ListResult[Attachment]{
		Items:      items,
		HasMore:    &hasMore,
		NextCursor: list.NextCursor,
	}, nil
}

func normalizeAttachment(a docmost.Attachment) Attachment {
	mimeType := ""
	if a.MIMEType != nil {
		mimeType = *a.MIMEType
	}
	return normalizeAttachmentWith(a, sanitizeFileName(a.FileName, a.ID), mimeType)
}

func normalizeAttachmentWith(a docmost.Attachment, fileName, mimeType string) Attachment {
	var size *int64
	if a.FileSize != nil {
		value := int64(*a.FileSize)
		size = &value
	}
	pageID := ""
	if a.PageID != nil {
		pageID = *a.PageID
	}
	spaceID := ""
	if a.SpaceID != nil {
		spaceID = *a.SpaceID
	}
	return Attachment{
		ID:        a.ID,
		PageID:    pageID,
		SpaceID:   spaceID,
		FileName:  fileName,
		MIMEType:  mimeType,
		Size:      size,
		Kind:      classifyKind(mimeType),
		CreatedAt: a.CreatedAt,
	}
}

func classifyKind(raw string) AttachmentKind {
	base := mediaBase(raw)
	switch {
	case strings.HasPrefix(base, "image/"):
		return AttachmentKindImage
	case strings.HasPrefix(base, "video/"):
		return AttachmentKindVideo
	case base == "application/pdf":
		return AttachmentKindPDF
	default:
		return AttachmentKindFile
	}
}

func renderMode(raw string, data []byte) AttachmentRender {
	base := mediaBase(raw)
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return RenderImage
	}
	if isTextLike(base) && utf8.Valid(data) {
		return RenderText
	}
	return RenderBinary
}

func isTextLike(base string) bool {
	if base == "image/svg+xml" {
		return false
	}
	return strings.HasPrefix(base, "text/") ||
		base == "application/json" || strings.HasSuffix(base, "+json") ||
		base == "application/xml" || strings.HasSuffix(base, "+xml")
}

func inlineSafe(raw string) bool {
	base := mediaBase(raw)
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain":
		return true
	}
	return strings.HasPrefix(base, "video/") || strings.HasPrefix(base, "audio/")
}

var deniedMediaTypes = map[string]struct{}{
	"application/javascript":                        {},
	"text/javascript":                               {},
	"application/ecmascript":                        {},
	"text/ecmascript":                               {},
	"application/x-shockwave-flash":                 {},
	"application/x-msdownload":                      {},
	"application/x-executable":                      {},
	"application/vnd.microsoft.portable-executable": {},
	"application/x-dosexec":                         {},
	"application/x-httpd-php":                       {},
}

func isDeniedMIME(raw string) bool {
	_, denied := deniedMediaTypes[mediaBase(raw)]
	return denied
}

func resolveMIME(declared, header, fileName string, data []byte) string {
	if contentType := normalizeContentType(declared); contentType != "" && mediaBase(contentType) != "application/octet-stream" {
		return contentType
	}
	if ext := strings.ToLower(path.Ext(fileName)); ext != "" {
		if contentType := normalizeContentType(mime.TypeByExtension(ext)); contentType != "" {
			return contentType
		}
	}
	if contentType := normalizeContentType(header); contentType != "" && mediaBase(contentType) != "application/octet-stream" {
		return contentType
	}
	if len(data) > 0 {
		limit := min(512, len(data))
		if contentType := normalizeContentType(http.DetectContentType(data[:limit])); contentType != "" {
			return contentType
		}
	}
	return "application/octet-stream"
}

func normalizeContentType(raw string) string {
	if raw == "" {
		return ""
	}
	mediaType, params, err := mime.ParseMediaType(raw)
	if err != nil {
		return ""
	}
	return mime.FormatMediaType(strings.ToLower(mediaType), params)
}

func mediaBase(raw string) string {
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(mediaType)
}

func sanitizeFileName(name, fallback string) string {
	name = strings.TrimSpace(name)
	var cleaned strings.Builder
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			cleaned.WriteRune('_')
			continue
		}
		cleaned.WriteRune(r)
	}
	name = strings.Trim(cleaned.String(), ". ")
	if name == "" || name == "." || name == ".." {
		name = fallback
	}
	if len(name) > 255 {
		name = truncateUTF8(name, 255)
	}
	if name == "" {
		return fallback
	}
	return name
}

func truncateUTF8(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	var truncated strings.Builder
	for _, r := range value {
		if truncated.Len()+utf8.RuneLen(r) > limit {
			break
		}
		truncated.WriteRune(r)
	}
	return truncated.String()
}
