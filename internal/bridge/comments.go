package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// CommentType classifies a page comment.
type CommentType string

const (
	CommentTypePage   CommentType = "page"
	CommentTypeInline CommentType = "inline"
)

// CommentAuthor is the public subset of a comment author.
type CommentAuthor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Comment is the public representation of a Docmost page comment.
type Comment struct {
	ID              string          `json:"id"`
	PageID          string          `json:"page_id"`
	ParentCommentID *string         `json:"parent_comment_id"`
	Type            CommentType     `json:"type"`
	Author          *CommentAuthor  `json:"author,omitempty"`
	Text            string          `json:"text"`
	TextTruncated   bool            `json:"text_truncated,omitempty"`
	Selection       string          `json:"selection,omitempty"`
	Resolved        *bool           `json:"resolved"`
	ResolvedBy      *CommentAuthor  `json:"resolved_by,omitempty"`
	ResolvedAt      *time.Time      `json:"resolved_at,omitempty"`
	CreatedAt       *time.Time      `json:"created_at,omitempty"`
	EditedAt        *time.Time      `json:"edited_at,omitempty"`
	Content         json.RawMessage `json:"content,omitempty"`
}

// ListPageCommentsInput selects a page and a cursor window.
type ListPageCommentsInput struct {
	PageID         string
	Limit          int
	Cursor         string
	IncludeContent bool
}

// ListPageComments returns the comments of a page after checking the real page
// space and the principal allowlist.
func (s *Service) ListPageComments(ctx context.Context, in ListPageCommentsInput) (ListResult[Comment], error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return ListResult[Comment]{}, err
	}
	if err := validateID("page_id", in.PageID); err != nil {
		return ListResult[Comment]{}, err
	}
	limit, err := s.pageSize(in.Limit)
	if err != nil {
		return ListResult[Comment]{}, err
	}
	cursor, err := validateCursor(in.Cursor)
	if err != nil {
		return ListResult[Comment]{}, err
	}

	page, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.PageID, Format: string(FormatMarkdown)})
	if err != nil {
		return ListResult[Comment]{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(page.SpaceID) {
		return ListResult[Comment]{}, ErrPageNotFound
	}

	list, err := s.client.ListPageComments(ctx, docmost.ListPageCommentsParams{
		PageID: page.ID,
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return ListResult[Comment]{}, mapDocmost(err, ErrPageNotFound)
	}

	items := make([]Comment, 0, len(list.Items))
	for _, c := range list.Items {
		if c.PageID != page.ID {
			continue
		}
		if c.SpaceID != "" && !p.CanAccessSpace(c.SpaceID) {
			continue
		}
		items = append(items, normalizeComment(c, in.IncludeContent))
	}
	hasMore := list.HasMore
	return ListResult[Comment]{Items: items, HasMore: &hasMore, NextCursor: list.NextCursor}, nil
}

// ReplyToCommentInput identifies the root comment and the reply body.
type ReplyToCommentInput struct {
	CommentID string
	Text      string
}

// ReplyToComment replies to a root comment after checking the real page space,
// the principal allowlist and the parent's root status. Failures never create.
func (s *Service) ReplyToComment(ctx context.Context, in ReplyToCommentInput) (Comment, error) {
	p, err := s.authorizeWrite(ctx)
	if err != nil {
		return Comment{}, err
	}
	if err := validateID("comment_id", in.CommentID); err != nil {
		return Comment{}, err
	}
	text, err := s.validateCommentText(in.Text)
	if err != nil {
		return Comment{}, err
	}

	parent, err := s.client.GetComment(ctx, in.CommentID)
	if err != nil {
		return Comment{}, mapDocmost(err, ErrCommentNotFound)
	}
	if parent.ParentCommentID != nil {
		return Comment{}, validationError("comment is a reply; reply to the thread root")
	}
	if err := validateID("page_id", parent.PageID); err != nil {
		return Comment{}, ErrCommentNotFound
	}

	page, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: parent.PageID, Format: string(FormatMarkdown)})
	if err != nil {
		return Comment{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(page.SpaceID) {
		return Comment{}, ErrCommentNotFound
	}
	if parent.SpaceID != "" && parent.SpaceID != page.SpaceID {
		return Comment{}, ErrCommentNotFound
	}

	content, err := commentContent(text)
	if err != nil {
		return Comment{}, err
	}
	created, err := s.client.CreateComment(ctx, docmost.CreateCommentParams{
		PageID:          page.ID,
		ParentCommentID: parent.ID,
		Content:         content,
		Type:            "page",
	})
	if err != nil {
		return Comment{}, mapDocmost(err, ErrCommentNotFound)
	}
	if created.PageID != "" && created.PageID != page.ID {
		return Comment{}, ErrUpstream
	}
	if created.ParentCommentID == nil || *created.ParentCommentID != parent.ID {
		return Comment{}, ErrUpstream
	}
	return normalizeComment(created, false), nil
}

func normalizeComment(c docmost.Comment, includeContent bool) Comment {
	out := Comment{
		ID:              c.ID,
		PageID:          c.PageID,
		ParentCommentID: c.ParentCommentID,
		Type:            normalizeCommentType(c.Type),
		Selection:       sanitizeCommentSelection(c.Selection),
		CreatedAt:       c.CreatedAt,
		EditedAt:        c.EditedAt,
	}
	if c.Creator != nil {
		out.Author = &CommentAuthor{ID: c.Creator.ID, Name: c.Creator.Name}
	}
	if c.ParentCommentID == nil {
		resolved := c.ResolvedAt != nil
		out.Resolved = &resolved
		out.ResolvedAt = c.ResolvedAt
		if resolved && c.ResolvedBy != nil {
			out.ResolvedBy = &CommentAuthor{ID: c.ResolvedBy.ID, Name: c.ResolvedBy.Name}
		}
	}
	out.Text, out.TextTruncated = projectCommentText(c.Content)
	if includeContent && len(c.Content) > 0 && string(c.Content) != "null" {
		out.Content = c.Content
	}
	return out
}

func normalizeCommentType(raw string) CommentType {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "inline":
		return CommentTypeInline
	default:
		return CommentTypePage
	}
}

// sanitizeCommentSelection keeps the quoted fragment on one line: tabs and
// line breaks become spaces, other control characters are dropped.
func sanitizeCommentSelection(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r):
			// drop
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
