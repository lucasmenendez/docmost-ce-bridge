package rest

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// ListAttachments handles GET /bridge/v1/pages/{page_id}/attachments.
func (h *Handler) ListAttachments(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0)
	if err != nil {
		writeError(w, r, err)
		return
	}
	result, err := h.svc.ListAttachments(r.Context(), bridge.ListAttachmentsInput{
		PageID: r.PathValue("page_id"),
		Limit:  limit,
		Cursor: r.URL.Query().Get("cursor"),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

// GetAttachment handles GET /bridge/v1/attachments/{attachment_id}.
func (h *Handler) GetAttachment(w http.ResponseWriter, r *http.Request) {
	file, err := h.svc.GetAttachment(r.Context(), bridge.GetAttachmentInput{
		AttachmentID: r.PathValue("attachment_id"),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	disposition := "attachment"
	if file.Inline {
		disposition = "inline"
	}
	if value := mime.FormatMediaType(disposition, map[string]string{"filename": file.FileName}); value != "" {
		w.Header().Set("Content-Disposition", value)
	} else {
		w.Header().Set("Content-Disposition", disposition)
	}
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Data)
}
