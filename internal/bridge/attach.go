package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime"
	"net/url"
	"path"
	"strings"
	"unicode"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

const maxUploadFileNameBytes = 255

// deniedUploadExtensions blocks active content and executables regardless of
// what the platform MIME table reports for the extension.
var deniedUploadExtensions = map[string]struct{}{
	".js":    {},
	".mjs":   {},
	".cjs":   {},
	".exe":   {},
	".dll":   {},
	".bat":   {},
	".cmd":   {},
	".com":   {},
	".scr":   {},
	".msi":   {},
	".php":   {},
	".phtml": {},
	".swf":   {},
}

// imageUploadExtensions are accepted for as=image independently of the host
// MIME table, which is absent in the scratch image.
var imageUploadExtensions = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {}, ".avif": {},
	".bmp": {}, ".tif": {}, ".tiff": {}, ".ico": {}, ".svg": {},
	".heic": {}, ".heif": {}, ".apng": {},
}

func isImageUploadExtension(fileName string) bool {
	_, ok := imageUploadExtensions[strings.ToLower(path.Ext(fileName))]
	return ok
}

var markdownNameEscaper = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`)

// AttachFile uploads a single file to an existing page after authorizing the
// caller, validating the name, size and media type, and resolving the real page
// space. Nothing is sent upstream when a validation step fails, so a rejected
// request never leaves an orphan attachment.
func (s *Service) AttachFile(ctx context.Context, in AttachFileInput) (AttachmentUpload, error) {
	p, err := s.authorizeWrite(ctx)
	if err != nil {
		return AttachmentUpload{}, err
	}
	if err := validateID("page_id", in.PageID); err != nil {
		return AttachmentUpload{}, err
	}
	fileName, err := validateUploadFileName(in.FileName)
	if err != nil {
		return AttachmentUpload{}, err
	}
	if len(in.Data) == 0 {
		return AttachmentUpload{}, validationError("file is required")
	}
	if int64(len(in.Data)) > s.opts.MaxUploadBytes {
		return AttachmentUpload{}, withMessage(ErrTooLarge, "file exceeds the maximum upload size")
	}
	mimeType, err := effectiveUploadMIME(fileName, in.MIMEType)
	if err != nil {
		return AttachmentUpload{}, err
	}
	as, err := validateAttachmentEmbed(in.As)
	if err != nil {
		return AttachmentUpload{}, err
	}
	if as == EmbedImage && !isImageUploadExtension(fileName) {
		return AttachmentUpload{}, validationError("as=image requires an image file")
	}

	page, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.PageID, Format: string(FormatMarkdown)})
	if err != nil {
		return AttachmentUpload{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(page.SpaceID) {
		return AttachmentUpload{}, ErrPageNotFound
	}
	if page.CanEdit != nil && !*page.CanEdit {
		return AttachmentUpload{}, ErrForbidden
	}

	// The shared limit bounds upstream upload writes across REST and MCP. A
	// fifth concurrent call fails fast instead of queueing.
	select {
	case s.uploadSem <- struct{}{}:
		defer func() { <-s.uploadSem }()
	default:
		return AttachmentUpload{}, ErrServerBusy
	}

	att, err := s.client.UploadAttachment(ctx, docmost.UploadAttachmentParams{
		PageID:   in.PageID,
		FileName: fileName,
		Data:     in.Data,
	})
	if err != nil {
		return AttachmentUpload{}, mapUploadError(err)
	}
	if att.ID == "" || att.FileName == "" || att.PageID == nil || *att.PageID != in.PageID {
		return AttachmentUpload{}, ErrUpstream
	}
	// The attachment must belong to the page's real space. Fill a missing space
	// from the page; reject a mismatch instead of publishing inconsistent
	// metadata.
	if att.SpaceID == nil {
		spaceID := page.SpaceID
		att.SpaceID = &spaceID
	} else if *att.SpaceID != page.SpaceID {
		return AttachmentUpload{}, ErrUpstream
	}

	// Prefer the media type Docmost stored; fall back to the extension-derived
	// type when the upstream response omits or carries an unparseable one.
	storedMIME := ""
	if att.MIMEType != nil {
		storedMIME = normalizeContentType(*att.MIMEType)
	}
	if storedMIME == "" {
		storedMIME = mimeType
	}

	filePath := attachmentPath(att.ID, att.FileName)
	sum := sha256.Sum256(in.Data)
	return AttachmentUpload{
		Attachment: normalizeAttachmentWith(att, att.FileName, storedMIME),
		URL:        filePath,
		Path:       filePath,
		Markdown:   attachmentMarkdown(att.FileName, filePath, as),
		Bytes:      int64(len(in.Data)),
		SHA256:     hex.EncodeToString(sum[:]),
	}, nil
}

// validateUploadFileName enforces a single, literal path segment.
func validateUploadFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", validationError("file_name is required")
	}
	if name == "." || name == ".." {
		return "", validationError("file_name is not a valid file name")
	}
	if strings.ContainsAny(name, `/\`) {
		return "", validationError("file_name must not contain path separators")
	}
	if containsControl(name) {
		return "", validationError("file_name must not contain control characters")
	}
	if len(name) > maxUploadFileNameBytes {
		return "", validationError("file_name must be at most %d bytes", maxUploadFileNameBytes)
	}
	if decoded, err := url.PathUnescape(name); err == nil && decoded != name {
		if strings.ContainsAny(decoded, `/\`) || decoded == "." || decoded == ".." || containsControl(decoded) {
			return "", validationError("file_name must not contain an encoded path")
		}
	}
	return name, nil
}

func containsControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// effectiveUploadMIME derives the media type from the extension and applies the
// extension and media-type denylists. A declared media type is rejected even
// when the extension maps to an allowed type.
func effectiveUploadMIME(fileName, declared string) (string, error) {
	ext := strings.ToLower(path.Ext(fileName))
	if _, denied := deniedUploadExtensions[ext]; denied {
		return "", ErrUnsupportedMediaType
	}
	effective := extensionUploadMIME(fileName)
	if effective == "" {
		effective = normalizeContentType(declared)
	}
	if effective == "" {
		effective = "application/octet-stream"
	}
	if isDeniedMIME(effective) || isDeniedMIME(declared) {
		return "", ErrUnsupportedMediaType
	}
	return effective, nil
}

// extensionUploadMIME returns the MIME type implied by the file name extension,
// or "" when the name has none. Docmost stores the media type from the
// extension, so image embeds must not rely on a declared type alone.
func extensionUploadMIME(fileName string) string {
	ext := strings.ToLower(path.Ext(fileName))
	if ext == "" {
		return ""
	}
	return normalizeContentType(mime.TypeByExtension(ext))
}

func validateAttachmentEmbed(as AttachmentEmbed) (AttachmentEmbed, error) {
	switch as {
	case "", EmbedLink:
		return EmbedLink, nil
	case EmbedImage:
		return EmbedImage, nil
	default:
		return "", validationError("as must be link or image")
	}
}

// attachmentPath is the relative Docmost route for a stored attachment. The
// upstream absolute URL is intentionally not exposed.
func attachmentPath(id, fileName string) string {
	return "/api/files/" + url.PathEscape(id) + "/" + url.PathEscape(fileName)
}

// attachmentMarkdown builds embeddable Markdown, escaping only the characters
// that could break the link label.
func attachmentMarkdown(name, filePath string, as AttachmentEmbed) string {
	label := markdownNameEscaper.Replace(name)
	if as == EmbedImage {
		return "![" + label + "](" + filePath + ")"
	}
	return "[" + label + "](" + filePath + ")"
}

// mapUploadError treats an upstream timeout as an ambiguous write: the file may
// have been stored even though the response never arrived.
func mapUploadError(err error) error {
	if errors.Is(err, docmost.ErrTimeout) {
		return ErrOutcomeUnknown
	}
	return mapDocmost(err, ErrPageNotFound)
}
