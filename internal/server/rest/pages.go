package rest

import (
	"net/http"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// ListPages handles GET /bridge/v1/pages.
func (h *Handler) ListPages(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.ListPages(r.Context(), bridge.ListPagesInput{
		SpaceID:      r.URL.Query().Get("space_id"),
		ParentPageID: r.URL.Query().Get("parent_page_id"),
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

// ListChildPages handles GET /bridge/v1/pages/{page_id}/children.
func (h *Handler) ListChildPages(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	offset, err := queryInt(r, "offset", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.ListPages(r.Context(), bridge.ListPagesInput{
		SpaceID:      r.URL.Query().Get("space_id"),
		ParentPageID: r.PathValue("page_id"),
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

// GetPage handles GET /bridge/v1/pages/{page_id}.
func (h *Handler) GetPage(w http.ResponseWriter, r *http.Request) {
	includeAttachments, err := queryBool(r, "include_attachments", false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.GetPage(r.Context(), bridge.GetPageInput{
		PageID:             r.PathValue("page_id"),
		Format:             bridge.ContentFormat(r.URL.Query().Get("format")),
		IncludeAttachments: includeAttachments,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

type createPageRequest struct {
	SpaceID      string `json:"space_id"`
	ParentPageID string `json:"parent_page_id"`
	Title        string `json:"title"`
	Content      string `json:"content"`
	Format       string `json:"format"`
}

// CreatePage handles POST /bridge/v1/pages.
func (h *Handler) CreatePage(w http.ResponseWriter, r *http.Request) {
	var req createPageRequest
	if err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.CreatePage(r.Context(), bridge.CreatePageInput{
		SpaceID:      req.SpaceID,
		ParentPageID: req.ParentPageID,
		Title:        req.Title,
		Content:      req.Content,
		Format:       bridge.ContentFormat(req.Format),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusCreated, result)
}

type updatePageRequest struct {
	Title     *string `json:"title"`
	Content   *string `json:"content"`
	Operation string  `json:"operation"`
}

// UpdatePage handles PATCH /bridge/v1/pages/{page_id}.
func (h *Handler) UpdatePage(w http.ResponseWriter, r *http.Request) {
	var req updatePageRequest
	if err := decodeJSON(w, r, h.maxBody, &req); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.UpdatePage(r.Context(), bridge.UpdatePageInput{
		PageID:    r.PathValue("page_id"),
		Title:     req.Title,
		Content:   req.Content,
		Operation: bridge.ContentOperation(req.Operation),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}
