package rest

import (
	"net/http"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// ListSpaces handles GET /bridge/v1/spaces.
func (h *Handler) ListSpaces(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.svc.ListSpaces(r.Context(), bridge.ListSpacesInput{Limit: limit, Offset: offset})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}

// GetSpace handles GET /bridge/v1/spaces/{space_id}.
func (h *Handler) GetSpace(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.GetSpace(r.Context(), bridge.GetSpaceInput{SpaceID: r.PathValue("space_id")})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}
