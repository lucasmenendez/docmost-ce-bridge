package rest

import (
	"net/http"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

// Search handles GET /bridge/v1/search.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.svc.Search(r.Context(), bridge.SearchInput{
		Query:   r.URL.Query().Get("q"),
		SpaceID: r.URL.Query().Get("space_id"),
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusOK, result)
}
