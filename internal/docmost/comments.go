package docmost

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

const (
	pageCommentsPath  = "/api/comments"
	commentInfoPath   = "/api/comments/info"
	commentCreatePath = "/api/comments/create"
)

// CommentAuthor is the upstream subset of a user embedded in a comment.
type CommentAuthor struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

// Comment is the upstream representation of a page comment.
type Comment struct {
	ID              string          `json:"id"`
	PageID          string          `json:"pageId"`
	SpaceID         string          `json:"spaceId,omitempty"`
	ParentCommentID *string         `json:"parentCommentId"`
	Type            string          `json:"type,omitempty"`
	Content         json.RawMessage `json:"content"`
	Selection       string          `json:"selection,omitempty"`
	Creator         *CommentAuthor  `json:"creator"`
	ResolvedBy      *CommentAuthor  `json:"resolvedBy"`
	ResolvedAt      *time.Time      `json:"resolvedAt,omitempty"`
	CreatedAt       *time.Time      `json:"createdAt,omitempty"`
	EditedAt        *time.Time      `json:"editedAt,omitempty"`
}

// CommentList is a cursor page of comments.
type CommentList struct {
	Items      []Comment
	HasMore    bool
	NextCursor string
}

// ListPageCommentsParams selects a page and a cursor window.
type ListPageCommentsParams struct {
	PageID string
	Limit  int
	Cursor string
}

// commentListEnvelope matches the direct (non-success/data) response of
// POST /api/comments, where hasNextPage is non-null and nextCursor may be null.
type commentListEnvelope struct {
	Items []Comment `json:"items"`
	Meta  struct {
		HasNextPage bool    `json:"hasNextPage"`
		NextCursor  *string `json:"nextCursor"`
	} `json:"meta"`
}

// ListPageComments returns the comments of a page.
func (c *Client) ListPageComments(ctx context.Context, p ListPageCommentsParams) (CommentList, error) {
	limit := clampLimit(p.Limit)
	payload := map[string]any{"pageId": p.PageID, "limit": limit}
	if p.Cursor != "" {
		payload["cursor"] = p.Cursor
	}
	var raw commentListEnvelope
	if err := c.do(ctx, http.MethodPost, pageCommentsPath, payload, &raw, false); err != nil {
		return CommentList{}, err
	}
	items := raw.Items
	if items == nil {
		items = []Comment{}
	}
	next := ""
	if raw.Meta.NextCursor != nil {
		next = *raw.Meta.NextCursor
	}
	return CommentList{Items: items, HasMore: raw.Meta.HasNextPage, NextCursor: next}, nil
}

// GetComment returns a single comment after the upstream permission check.
func (c *Client) GetComment(ctx context.Context, commentID string) (Comment, error) {
	var comment Comment
	payload := map[string]string{"commentId": commentID}
	if err := c.do(ctx, http.MethodPost, commentInfoPath, payload, &comment, false); err != nil {
		return Comment{}, err
	}
	return comment, nil
}

// CreateCommentParams describes a new comment or reply.
type CreateCommentParams struct {
	PageID          string
	ParentCommentID string
	Content         string // ProseMirror document as a JSON string
	Type            string
}

// CreateComment creates a comment. The write is never retried after an
// ambiguous network failure.
func (c *Client) CreateComment(ctx context.Context, p CreateCommentParams) (Comment, error) {
	payload := map[string]any{
		"pageId":  p.PageID,
		"content": p.Content,
	}
	if p.ParentCommentID != "" {
		payload["parentCommentId"] = p.ParentCommentID
	}
	if p.Type != "" {
		payload["type"] = p.Type
	}
	var comment Comment
	if err := c.do(ctx, http.MethodPost, commentCreatePath, payload, &comment, true); err != nil {
		return Comment{}, err
	}
	return comment, nil
}
