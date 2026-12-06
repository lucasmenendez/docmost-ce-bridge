package bridge

import (
	"encoding/json"
	"time"
)

// ContentFormat is a supported page content representation.
type ContentFormat string

const (
	FormatMarkdown ContentFormat = "markdown"
	FormatHTML     ContentFormat = "html"
	FormatJSON     ContentFormat = "json"
)

// ContentOperation selects how content is applied to an existing page.
type ContentOperation string

const (
	OperationAppend  ContentOperation = "append"
	OperationPrepend ContentOperation = "prepend"
	OperationReplace ContentOperation = "replace"
)

// Space is the public representation of a Docmost space.
type Space struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description,omitempty"`
	Role        string     `json:"role,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// Page is the public representation of a Docmost page.
type Page struct {
	ID           string     `json:"id"`
	SpaceID      string     `json:"space_id"`
	ParentPageID *string    `json:"parent_page_id"`
	SlugID       string     `json:"slug_id,omitempty"`
	Title        string     `json:"title"`
	HasChildren  *bool      `json:"has_children,omitempty"`
	CanEdit      *bool      `json:"can_edit,omitempty"`
	CreatedAt    *time.Time `json:"created_at,omitempty"`
	UpdatedAt    *time.Time `json:"updated_at,omitempty"`
}

// PageContent is a page together with its content.
type PageContent struct {
	Page
	Format      ContentFormat           `json:"format"`
	Content     json.RawMessage         `json:"content"`
	Attachments *ListResult[Attachment] `json:"attachments,omitempty"`
}

// AttachmentKind classifies an attachment for clients.
type AttachmentKind string

const (
	AttachmentKindImage AttachmentKind = "image"
	AttachmentKindVideo AttachmentKind = "video"
	AttachmentKindPDF   AttachmentKind = "pdf"
	AttachmentKindFile  AttachmentKind = "file"
)

// Attachment is the public representation of a page file attachment.
type Attachment struct {
	ID        string         `json:"id"`
	PageID    string         `json:"page_id"`
	SpaceID   string         `json:"space_id"`
	FileName  string         `json:"file_name"`
	MIMEType  string         `json:"mime_type,omitempty"`
	Size      *int64         `json:"size,omitempty"`
	Kind      AttachmentKind `json:"kind"`
	CreatedAt *time.Time     `json:"created_at,omitempty"`
}

// AttachmentRender is how an attachment body should be presented.
type AttachmentRender string

const (
	RenderImage  AttachmentRender = "image"
	RenderText   AttachmentRender = "text"
	RenderBinary AttachmentRender = "binary"
)

// AttachmentEmbed selects how an uploaded attachment is embedded in Markdown.
type AttachmentEmbed string

const (
	EmbedLink  AttachmentEmbed = "link"
	EmbedImage AttachmentEmbed = "image"
)

// AttachmentUpload is the result of attaching a file to a page.
type AttachmentUpload struct {
	Attachment Attachment `json:"attachment"`
	URL        string     `json:"url"`
	Path       string     `json:"path"`
	Markdown   string     `json:"markdown"`
	Bytes      int64      `json:"bytes"`
	SHA256     string     `json:"sha256"`
}

// AttachmentDownload is an attachment together with its raw body.
type AttachmentDownload struct {
	Attachment
	Data        []byte           `json:"-"`
	ContentType string           `json:"content_type"`
	Render      AttachmentRender `json:"render"`
	Inline      bool             `json:"inline"`
}

// SearchResult is a public search hit.
type SearchResult struct {
	PageID  string   `json:"page_id"`
	SpaceID string   `json:"space_id"`
	Title   string   `json:"title"`
	Excerpt string   `json:"excerpt,omitempty"`
	Score   *float64 `json:"score,omitempty"`
}

// ListResult is a page of results.
type ListResult[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
	HasMore    *bool  `json:"has_more,omitempty"`
}

// Inputs.

type ListSpacesInput struct {
	Limit  int
	Offset int
}

type GetSpaceInput struct {
	SpaceID string
}

type ListPagesInput struct {
	SpaceID      string
	ParentPageID string
	Limit        int
	Offset       int
}

type GetPageInput struct {
	PageID             string
	Format             ContentFormat
	IncludeAttachments bool
}

type ListAttachmentsInput struct {
	PageID string
	Limit  int
	Cursor string
}

type GetAttachmentInput struct {
	AttachmentID string
	MaxBytes     int64
}

type AttachFileInput struct {
	PageID   string
	FileName string
	MIMEType string
	Data     []byte
	As       AttachmentEmbed
}

type CreatePageInput struct {
	SpaceID      string
	ParentPageID string
	Title        string
	Content      string
	Format       ContentFormat
}

type UpdatePageInput struct {
	PageID    string
	Title     *string
	Content   *string
	Operation ContentOperation
}

type SearchInput struct {
	Query   string
	SpaceID string
	Limit   int
	Offset  int
}
