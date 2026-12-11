package bridge

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// DocmostClient is the upstream surface consumed by the application service.
type DocmostClient interface {
	Health(ctx context.Context) error
	ListSpaces(ctx context.Context, params docmost.ListSpacesParams) (docmost.SpaceList, error)
	GetSpace(ctx context.Context, id string) (docmost.Space, error)
	ListPages(ctx context.Context, params docmost.ListPagesParams) (docmost.PageList, error)
	GetPage(ctx context.Context, params docmost.GetPageParams) (docmost.PageContent, error)
	SearchPages(ctx context.Context, params docmost.SearchParams) (docmost.SearchResults, error)
	CreatePage(ctx context.Context, params docmost.CreatePageParams) (docmost.Page, error)
	UpdatePage(ctx context.Context, params docmost.UpdatePageParams) (docmost.Page, error)
	ListPageAttachments(ctx context.Context, params docmost.ListPageAttachmentsParams) (docmost.AttachmentList, error)
	GetAttachmentInfo(ctx context.Context, attachmentID string) (docmost.Attachment, error)
	DownloadAttachment(ctx context.Context, params docmost.DownloadAttachmentParams) (docmost.AttachmentFile, error)
	ListPageComments(ctx context.Context, params docmost.ListPageCommentsParams) (docmost.CommentList, error)
	GetComment(ctx context.Context, commentID string) (docmost.Comment, error)
	CreateComment(ctx context.Context, params docmost.CreateCommentParams) (docmost.Comment, error)
	UploadAttachment(ctx context.Context, params docmost.UploadAttachmentParams) (docmost.Attachment, error)
}

const (
	defaultMaxAttachmentBytes int64 = 16 << 20
	defaultMaxUploadBytes     int64 = 16 << 20

	// maxConcurrentUploads bounds simultaneous upstream uploads, shared by the
	// REST and MCP transports.
	maxConcurrentUploads = 4
)

// Limits bounds request sizes and pagination.
type Limits struct {
	DefaultPageSize  int
	MaxPageSize      int
	DefaultSearch    int
	MaxSearch        int
	MaxQueryLength   int
	MaxTitleLength   int
	MaxContentLength int
	MaxOffset        int
	MaxCommentLength int
}

// DefaultLimits returns the documented initial limits.
func DefaultLimits() Limits {
	return Limits{
		DefaultPageSize:  50,
		MaxPageSize:      100,
		DefaultSearch:    25,
		MaxSearch:        100,
		MaxQueryLength:   1024,
		MaxTitleLength:   255,
		MaxContentLength: 1 << 20,
		MaxOffset:        100000,
		MaxCommentLength: 10000,
	}
}

// Options configures the service policy.
type Options struct {
	ReadOnly           bool
	EnableSpaceCreate  bool
	EnableDestructive  bool
	Limits             Limits
	MaxAttachmentBytes int64
	MaxUploadBytes     int64
}

// Service applies validation and authorization before calling Docmost.
type Service struct {
	client DocmostClient
	opts   Options
	logger *slog.Logger
	// uploadSem bounds upstream upload writes across REST and MCP.
	uploadSem chan struct{}
}

// New builds the application service.
func New(client DocmostClient, opts Options, logger *slog.Logger) *Service {
	if opts.Limits.DefaultPageSize == 0 {
		opts.Limits = DefaultLimits()
	}
	if opts.MaxAttachmentBytes <= 0 {
		opts.MaxAttachmentBytes = defaultMaxAttachmentBytes
	}
	if opts.MaxUploadBytes <= 0 {
		opts.MaxUploadBytes = defaultMaxUploadBytes
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		client:    client,
		opts:      opts,
		logger:    logger,
		uploadSem: make(chan struct{}, maxConcurrentUploads),
	}
}

func (s *Service) limits() Limits { return s.opts.Limits }

// MaxUploadBytes returns the largest file the bridge accepts in an upload.
func (s *Service) MaxUploadBytes() int64 { return s.opts.MaxUploadBytes }

func (s *Service) authorize(ctx context.Context, scope Scope) (Principal, error) {
	p, ok := PrincipalFromContext(ctx)
	if !ok {
		return Principal{}, ErrUnauthorized
	}
	if !p.HasScope(scope) {
		return Principal{}, ErrForbidden
	}
	return p, nil
}

func (s *Service) authorizeWrite(ctx context.Context) (Principal, error) {
	p, err := s.authorize(ctx, ScopePagesWrite)
	if err != nil {
		return Principal{}, err
	}
	if s.opts.ReadOnly {
		return Principal{}, ErrReadOnly
	}
	return p, nil
}

// mapDocmost translates upstream errors into stable bridge errors.
func mapDocmost(err error, notFound *Error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, docmost.ErrAuth):
		return ErrUpstreamAuth
	case errors.Is(err, docmost.ErrForbidden):
		return ErrForbidden
	case errors.Is(err, docmost.ErrNotFound):
		return notFound
	case errors.Is(err, docmost.ErrInvalid):
		return ErrValidation
	case errors.Is(err, docmost.ErrConflict):
		return ErrConflict
	case errors.Is(err, docmost.ErrRateLimited):
		return ErrRateLimited
	case errors.Is(err, docmost.ErrTooLarge):
		return ErrTooLarge
	case errors.Is(err, docmost.ErrUnsupported):
		return ErrUnsupportedMediaType
	case errors.Is(err, docmost.ErrTimeout):
		return ErrTimeout
	case errors.Is(err, docmost.ErrOutcomeUnknown):
		return ErrOutcomeUnknown
	case errors.Is(err, docmost.ErrUnavailable):
		return ErrUnavailable
	case errors.Is(err, docmost.ErrProtocol), errors.Is(err, docmost.ErrUpstream):
		return ErrUpstream
	}
	return ErrUpstream
}

func boolPtr(v bool) *bool { return &v }

func normalizeSpace(s docmost.Space) Space {
	return Space{
		ID:          s.ID,
		Name:        s.Name,
		Slug:        s.Slug,
		Description: s.Description,
		Role:        s.Role,
		CreatedAt:   s.CreatedAt,
		UpdatedAt:   s.UpdatedAt,
	}
}

func normalizePage(p docmost.Page) Page {
	return Page{
		ID:           p.ID,
		SpaceID:      p.SpaceID,
		ParentPageID: p.ParentPageID,
		SlugID:       p.SlugID,
		Title:        p.Title,
		HasChildren:  p.HasChildren,
		CanEdit:      p.CanEdit,
		CreatedAt:    p.CreatedAt,
		UpdatedAt:    p.UpdatedAt,
	}
}

func normalizePageContent(p docmost.PageContent, format ContentFormat) PageContent {
	content := p.Content
	if len(content) == 0 {
		content = []byte("null")
	}
	return PageContent{
		Page:    normalizePage(p.Page),
		Format:  format,
		Content: content,
	}
}

func normalizeSearchHit(h docmost.SearchHit) SearchResult {
	id := h.PageID
	if id == "" {
		id = h.ID
	}
	var score *float64
	if h.Score != 0 {
		score = &h.Score
	}
	return SearchResult{
		PageID:  id,
		SpaceID: h.SpaceID,
		Title:   h.Title,
		Excerpt: h.Excerpt,
		Score:   score,
	}
}
