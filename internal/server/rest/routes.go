package rest

import (
	"net/http"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
	"github.com/lucasmenendez/docmost-ce-bridge/internal/version"
)

// Features describes the capabilities enabled in this instance.
type Features struct {
	REST                 bool `json:"rest"`
	MCP                  bool `json:"mcp"`
	ReadOnly             bool `json:"read_only"`
	SpaceCreation        bool `json:"space_creation"`
	DestructiveOperation bool `json:"destructive_operations"`
}

// Options configures the REST handler.
type Options struct {
	MaxBodySize int64
	Version     version.Info
	Features    Features
}

// Handler implements the REST endpoints.
type Handler struct {
	svc      *bridge.Service
	maxBody  int64
	version  version.Info
	features Features
}

// NewHandler builds a REST handler.
func NewHandler(svc *bridge.Service, opts Options) *Handler {
	return &Handler{
		svc:      svc,
		maxBody:  opts.MaxBodySize,
		version:  opts.Version,
		features: opts.Features,
	}
}

// Register mounts the REST routes on mux.
func Register(mux *http.ServeMux, h *Handler) {
	mux.HandleFunc("GET /bridge/v1/info", h.Info)
	mux.HandleFunc("GET /bridge/v1/spaces", h.ListSpaces)
	mux.HandleFunc("GET /bridge/v1/spaces/{space_id}", h.GetSpace)
	mux.HandleFunc("GET /bridge/v1/pages", h.ListPages)
	mux.HandleFunc("GET /bridge/v1/pages/{page_id}", h.GetPage)
	mux.HandleFunc("GET /bridge/v1/pages/{page_id}/children", h.ListChildPages)
	mux.HandleFunc("GET /bridge/v1/pages/{page_id}/attachments", h.ListAttachments)
	mux.HandleFunc("GET /bridge/v1/attachments/{attachment_id}", h.GetAttachment)
	mux.HandleFunc("POST /bridge/v1/pages", h.CreatePage)
	mux.HandleFunc("PATCH /bridge/v1/pages/{page_id}", h.UpdatePage)
	mux.HandleFunc("GET /bridge/v1/search", h.Search)
	mux.HandleFunc("GET /bridge/v1/openapi.yaml", h.OpenAPI)
}
