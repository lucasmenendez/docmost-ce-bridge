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
	// MaxUploadBytes is consumed by the upload handler (see upload.go).
	MaxUploadBytes int64
	Version        version.Info
	Features       Features
}

// Handler implements the REST endpoints.
type Handler struct {
	svc           *bridge.Service
	maxBody       int64
	maxUpload     int64
	uploadBodySem chan struct{}
	version       version.Info
	features      Features
}

// NewHandler builds a REST handler.
func NewHandler(svc *bridge.Service, opts Options) *Handler {
	maxUpload := opts.MaxUploadBytes
	if maxUpload <= 0 && svc != nil {
		maxUpload = svc.MaxUploadBytes()
	}
	if maxUpload <= 0 {
		maxUpload = defaultMaxUploadBytes
	}
	return &Handler{
		svc:           svc,
		maxBody:       opts.MaxBodySize,
		maxUpload:     maxUpload,
		uploadBodySem: make(chan struct{}, uploadBodyConcurrency),
		version:       opts.Version,
		features:      opts.Features,
	}
}

type route struct {
	method  string
	pattern string
	handler http.HandlerFunc
}

func (h *Handler) routes() []route {
	return []route{
		{http.MethodGet, "/bridge/v1/info", h.Info},
		{http.MethodGet, "/bridge/v1/spaces", h.ListSpaces},
		{http.MethodGet, "/bridge/v1/spaces/{space_id}", h.GetSpace},
		{http.MethodGet, "/bridge/v1/pages", h.ListPages},
		{http.MethodGet, "/bridge/v1/pages/{page_id}", h.GetPage},
		{http.MethodGet, "/bridge/v1/pages/{page_id}/children", h.ListChildPages},
		{http.MethodGet, "/bridge/v1/pages/{page_id}/attachments", h.ListAttachments},
		{http.MethodPost, "/bridge/v1/pages/{page_id}/attachments", h.UploadAttachment},
		{http.MethodGet, "/bridge/v1/pages/{page_id}/comments", h.ListComments},
		{http.MethodGet, "/bridge/v1/attachments/{attachment_id}", h.GetAttachment},
		{http.MethodPost, "/bridge/v1/pages", h.CreatePage},
		{http.MethodPost, "/bridge/v1/comments/{comment_id}/replies", h.ReplyToComment},
		{http.MethodPatch, "/bridge/v1/pages/{page_id}", h.UpdatePage},
		{http.MethodGet, "/bridge/v1/search", h.Search},
		{http.MethodGet, "/bridge/v1/openapi.yaml", h.OpenAPI},
	}
}

// Register mounts the REST routes on mux.
func Register(mux *http.ServeMux, h *Handler) {
	for _, rt := range h.routes() {
		mux.HandleFunc(rt.method+" "+rt.pattern, rt.handler)
	}
}
