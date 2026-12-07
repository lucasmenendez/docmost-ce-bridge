package rest

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/bridge"
)

const (
	// defaultMaxUploadBytes is the last-resort fallback when neither Options
	// nor the service carry a limit.
	defaultMaxUploadBytes int64 = 16 << 20
	// uploadRequestBodySlack bounds multipart headers and text fields on top of
	// the file limit. The file itself is still capped separately.
	uploadRequestBodySlack int64 = 1 << 20
	// maxUploadFieldBytes bounds every non-file part.
	maxUploadFieldBytes int64 = 8 << 10
	// uploadBodyConcurrency bounds how many multipart bodies are buffered at
	// once (memory). Upstream writes have a separate shared limit in the
	// service, also used by MCP.
	uploadBodyConcurrency = 4
)

var errUploadFieldTooLarge = errors.New("upload form field too large")

// UploadAttachment handles POST /bridge/v1/pages/{page_id}/attachments.
func (h *Handler) UploadAttachment(w http.ResponseWriter, r *http.Request) {
	maxUpload := h.maxUpload
	if maxUpload <= 0 {
		maxUpload = defaultMaxUploadBytes
	}
	maxRequest := maxUpload + uploadRequestBodySlack

	// A declared oversized body is rejected before it can occupy a slot.
	if r.ContentLength > maxRequest {
		writeError(w, r, bridge.ErrTooLarge)
		return
	}

	// A slot here bounds buffered multipart memory; the service separately
	// bounds upstream upload writes, shared with MCP.
	select {
	case h.uploadBodySem <- struct{}{}:
		defer func() { <-h.uploadBodySem }()
	default:
		writeError(w, r, bridge.ErrServerBusy)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, r, withMessage(bridge.ErrInvalid, "Content-Type must be multipart/form-data."))
		return
	}

	var (
		fileData      []byte
		fileSeen      bool
		partFileName  string
		fileNameField string
		mimeType      string
		asField       string
	)
	seen := make(map[string]bool, 4)

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, r, mapUploadReadError(err))
			return
		}

		name := part.FormName()
		switch name {
		case "file", "file_name", "mime_type", "as":
			if seen[name] {
				writeError(w, r, withMessage(bridge.ErrValidation, name+" must appear at most once."))
				return
			}
			seen[name] = true
		default:
			writeError(w, r, withMessage(bridge.ErrValidation, "unknown multipart field."))
			return
		}

		switch name {
		case "file":
			data, err := readUploadPart(part, maxUpload)
			if err != nil {
				writeError(w, r, mapUploadPartError(err))
				return
			}
			fileSeen = true
			fileData = data
			partFileName = part.FileName()
		case "file_name":
			value, err := readUploadTextField(part)
			if err != nil {
				writeError(w, r, err)
				return
			}
			fileNameField = value
		case "mime_type":
			value, err := readUploadTextField(part)
			if err != nil {
				writeError(w, r, err)
				return
			}
			mimeType = value
		case "as":
			value, err := readUploadTextField(part)
			if err != nil {
				writeError(w, r, err)
				return
			}
			asField = value
		}
	}

	if !fileSeen || len(fileData) == 0 {
		writeError(w, r, withMessage(bridge.ErrValidation, "file is required."))
		return
	}

	fileName := strings.TrimSpace(fileNameField)
	if fileName == "" {
		fileName = partFileName
	}
	if strings.TrimSpace(fileName) == "" {
		writeError(w, r, withMessage(bridge.ErrValidation, "file_name is required."))
		return
	}

	as := bridge.EmbedLink
	switch bridge.AttachmentEmbed(asField) {
	case "", bridge.EmbedLink:
		as = bridge.EmbedLink
	case bridge.EmbedImage:
		as = bridge.EmbedImage
	default:
		writeError(w, r, withMessage(bridge.ErrValidation, "as must be link or image."))
		return
	}

	result, err := h.svc.AttachFile(r.Context(), bridge.AttachFileInput{
		PageID:   r.PathValue("page_id"),
		FileName: fileName,
		MIMEType: mimeType,
		Data:     fileData,
		As:       as,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeSuccess(w, http.StatusCreated, result)
}

// readUploadPart reads at most limit bytes and reports errUploadFieldTooLarge
// when the part is larger, without draining the rest of the request.
func readUploadPart(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errUploadFieldTooLarge
	}
	return data, nil
}

func readUploadTextField(part io.Reader) (string, error) {
	data, err := readUploadPart(part, maxUploadFieldBytes)
	if errors.Is(err, errUploadFieldTooLarge) {
		return "", withMessage(bridge.ErrValidation, "multipart text fields are too large.")
	}
	if err != nil {
		return "", mapUploadReadError(err)
	}
	return string(data), nil
}

func mapUploadPartError(err error) error {
	if errors.Is(err, errUploadFieldTooLarge) {
		return bridge.ErrTooLarge
	}
	return mapUploadReadError(err)
}

func mapUploadReadError(err error) error {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return bridge.ErrTooLarge
	}
	return withMessage(bridge.ErrInvalid, "The multipart body is malformed.")
}
