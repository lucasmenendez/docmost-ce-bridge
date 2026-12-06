package docmost

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
)

const fileUploadPath = "/api/files/upload"

// UploadAttachmentParams describes a create-only page attachment upload.
type UploadAttachmentParams struct {
	PageID   string
	FileName string
	Data     []byte
}

// UploadAttachment posts a single file to an existing page. The multipart body
// carries pageId before the file part, which Docmost requires because it reads
// pageId from the parsed fields. A 401 renews the session exactly once and
// replays the same bytes; any other network failure is an ambiguous write and
// is never retried.
func (c *Client) UploadAttachment(ctx context.Context, p UploadAttachmentParams) (Attachment, error) {
	head, tail, boundary, length, err := buildUploadBody(p)
	if err != nil {
		return Attachment{}, err
	}
	body := func() io.Reader {
		return io.MultiReader(bytes.NewReader(head), bytes.NewReader(p.Data), bytes.NewReader(tail))
	}

	for attempt := 0; attempt < 2; attempt++ {
		sess, err := c.ensureSession(ctx)
		if err != nil {
			return Attachment{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+fileUploadPath, body())
		if err != nil {
			return Attachment{}, &Error{Kind: KindProtocol, Message: "Could not build the Docmost request", Err: err}
		}
		req.ContentLength = length
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		req.AddCookie(&http.Cookie{Name: authToken, Value: sess.token})

		resp, err := c.http.Do(req)
		if err != nil {
			return Attachment{}, c.networkError(ctx, err, true)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			if err := c.renew(ctx, sess.generation); err != nil {
				return Attachment{}, err
			}
			continue
		}

		var att Attachment
		if err := c.handleResponse(resp, &att); err != nil {
			return Attachment{}, err
		}
		return validateUploadedAttachment(att, p.PageID)
	}
	return Attachment{}, newError(KindProtocol, "Docmost rejected the session repeatedly")
}

// buildUploadBody writes the multipart head (pageId and the file part header)
// and tail (closing boundary) without copying the file payload.
func buildUploadBody(p UploadAttachmentParams) (head, tail []byte, boundary string, length int64, err error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.WriteField("pageId", p.PageID); err != nil {
		return nil, nil, "", 0, &Error{Kind: KindProtocol, Message: "Could not encode the Docmost request", Err: err}
	}
	if _, err := w.CreateFormFile("file", p.FileName); err != nil {
		return nil, nil, "", 0, &Error{Kind: KindProtocol, Message: "Could not encode the Docmost request", Err: err}
	}
	head = append([]byte(nil), buf.Bytes()...)
	buf.Reset()
	if err := w.Close(); err != nil {
		return nil, nil, "", 0, &Error{Kind: KindProtocol, Message: "Could not encode the Docmost request", Err: err}
	}
	tail = append([]byte(nil), buf.Bytes()...)
	length = int64(len(head) + len(p.Data) + len(tail))
	return head, tail, w.Boundary(), length, nil
}

// validateUploadedAttachment rejects a 2xx response that does not identify the
// attachment the caller asked for.
func validateUploadedAttachment(att Attachment, pageID string) (Attachment, error) {
	if att.ID == "" || att.FileName == "" || att.PageID == nil || *att.PageID != pageID {
		return Attachment{}, newError(KindProtocol, "Docmost returned an unexpected upload response")
	}
	return att, nil
}
