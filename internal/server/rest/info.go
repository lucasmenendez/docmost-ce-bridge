package rest

import "net/http"

type infoData struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Commit   string   `json:"commit"`
	Features Features `json:"features"`
}

// Info returns build information and enabled capabilities.
func (h *Handler) Info(w http.ResponseWriter, r *http.Request) {
	writeSuccess(w, http.StatusOK, infoData{
		Name:     h.version.Name,
		Version:  h.version.Version,
		Commit:   h.version.Commit,
		Features: h.features,
	})
}
