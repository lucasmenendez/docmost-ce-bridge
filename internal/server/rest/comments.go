package rest

import (
	"net/http"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// ListComments handles GET /bridge/v1/pages/{page_id}/comments.
func (h *Handler) ListComments(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	includeContent, err := queryBool(r, "include_content", false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.ListPageComments(r.Context(), bridge.ListPageCommentsInput{
		PageID:         r.PathValue("page_id"),
		Limit:          limit,
		Cursor:         r.URL.Query().Get("cursor"),
		IncludeContent: includeContent,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

type replyToCommentRequest struct {
	Text string `json:"text"`
}

// ReplyToComment handles POST /bridge/v1/comments/{comment_id}/replies.
func (h *Handler) ReplyToComment(w http.ResponseWriter, r *http.Request) {
	var req replyToCommentRequest
	if err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		writeError(w, r, err)
		return
	}
	comment, err := h.svc.ReplyToComment(r.Context(), bridge.ReplyToCommentInput{
		CommentID: r.PathValue("comment_id"),
		Text:      req.Text,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusCreated, comment)
}
