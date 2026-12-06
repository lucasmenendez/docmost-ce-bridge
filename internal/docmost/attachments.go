package docmost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	pageAttachmentsPath = "/api/pages/attachments"
	fileInfoPath        = "/api/files/info"
	filesPath           = "/api/files/"
)

// FileSize is the upstream int8 file size. Depending on the PostgreSQL driver
// and Docmost release it arrives as a JSON number or as a decimal string.
type FileSize int64

// UnmarshalJSON accepts both a JSON number and a quoted decimal string.
func (s *FileSize) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*s = 0
		return nil
	}
	text = strings.Trim(text, `"`)
	if text == "" {
		*s = 0
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return fmt.Errorf("docmost: invalid file size %q: %w", text, err)
	}
	*s = FileSize(n)
	return nil
}

// MarshalJSON emits the size as a JSON number.
func (s FileSize) MarshalJSON() ([]byte, error) {
	return []byte(strconv.FormatInt(int64(s), 10)), nil
}

// Attachment is the upstream representation of a page file attachment.
type Attachment struct {
	ID        string     `json:"id"`
	FileName  string     `json:"fileName"`
	FileExt   string     `json:"fileExt,omitempty"`
	FileSize  *FileSize  `json:"fileSize,omitempty"`
	MIMEType  *string    `json:"mimeType,omitempty"`
	PageID    *string    `json:"pageId,omitempty"`
	SpaceID   *string    `json:"spaceId,omitempty"`
	Type      string     `json:"type,omitempty"`
	CreatedAt *time.Time `json:"createdAt,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	URL       string     `json:"url,omitempty"`
}

// AttachmentList is a cursor page of attachments.
type AttachmentList struct {
	Items      []Attachment
	HasMore    bool
	NextCursor string
}

// ListPageAttachmentsParams selects a page and a cursor window.
type ListPageAttachmentsParams struct {
	PageID string
	Limit  int
	Cursor string
}

// DownloadAttachmentParams selects an attachment file and a byte limit.
type DownloadAttachmentParams struct {
	AttachmentID string
	FileName     string
	MaxBytes     int64
}

// AttachmentFile is the raw upstream file body and its declared content type.
type AttachmentFile struct {
	Data        []byte
	ContentType string
}

type attachmentListEnvelope struct {
	Items []Attachment `json:"items"`
	Meta  struct {
		HasNextPage bool    `json:"hasNextPage"`
		NextCursor  *string `json:"nextCursor"`
	} `json:"meta"`
}

// ListPageAttachments returns the real file attachments of a page.
func (c *Client) ListPageAttachments(ctx context.Context, p ListPageAttachmentsParams) (AttachmentList, error) {
	limit := clampLimit(p.Limit)
	payload := map[string]any{"pageId": p.PageID, "limit": limit}
	if p.Cursor != "" {
		payload["cursor"] = p.Cursor
	}
	var raw attachmentListEnvelope
	if err := c.do(ctx, http.MethodPost, pageAttachmentsPath, payload, &raw, false); err != nil {
		return AttachmentList{}, err
	}
	items := raw.Items
	if items == nil {
		items = []Attachment{}
	}
	next := ""
	if raw.Meta.NextCursor != nil {
		next = *raw.Meta.NextCursor
	}
	return AttachmentList{Items: items, HasMore: raw.Meta.HasNextPage, NextCursor: next}, nil
}

// GetAttachmentInfo resolves an attachment and verifies the upstream account
// can view its page.
func (c *Client) GetAttachmentInfo(ctx context.Context, attachmentID string) (Attachment, error) {
	var attachment Attachment
	payload := map[string]string{"attachmentId": attachmentID}
	if err := c.do(ctx, http.MethodPost, fileInfoPath, payload, &attachment, false); err != nil {
		return Attachment{}, err
	}
	return attachment, nil
}

// DownloadAttachment fetches an attachment body with the stored session. A
// single 401 renews the session; network failures are not retried.
func (c *Client) DownloadAttachment(ctx context.Context, p DownloadAttachmentParams) (AttachmentFile, error) {
	limit := p.MaxBytes
	if limit <= 0 {
		limit = c.maxResponse
	}
	fileName := p.FileName
	if fileName == "" {
		fileName = p.AttachmentID
	}
	endpoint := filesPath + url.PathEscape(p.AttachmentID) + "/" + url.PathEscape(fileName)

	for attempt := 0; attempt < 2; attempt++ {
		sess, err := c.ensureSession(ctx)
		if err != nil {
			return AttachmentFile{}, err
		}
		resp, err := c.send(ctx, http.MethodGet, endpoint, nil, sess.token, "*/*")
		if err != nil {
			return AttachmentFile{}, c.networkError(ctx, err, false)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			if err := c.renew(ctx, sess.generation); err != nil {
				return AttachmentFile{}, err
			}
			continue
		}
		return c.readAttachment(resp, limit)
	}
	return AttachmentFile{}, newError(KindProtocol, "Docmost rejected the session repeatedly")
}

func (c *Client) readAttachment(resp *http.Response, limit int64) (AttachmentFile, error) {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return AttachmentFile{}, statusError(resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return AttachmentFile{}, &Error{Kind: KindTooLarge, Message: "Docmost attachment exceeded the size limit"}
	}
	data, err := readLimited(resp.Body, limit)
	if err != nil {
		var tooLarge *Error
		if errors.As(err, &tooLarge) {
			return AttachmentFile{}, tooLarge
		}
		return AttachmentFile{}, &Error{Kind: KindProtocol, Message: "Could not read the Docmost attachment", Err: err}
	}
	return AttachmentFile{Data: data, ContentType: resp.Header.Get("Content-Type")}, nil
}
