package docmost

import (
	"context"
	"net/http"
)

const (
	sidebarPagesPath = "/api/pages/sidebar-pages"
	pageInfoPath     = "/api/pages/info"
	pageCreatePath   = "/api/pages/create"
	pageUpdatePath   = "/api/pages/update"
)

// ListPages returns root pages for a space or direct children of a page.
func (c *Client) ListPages(ctx context.Context, p ListPagesParams) (PageList, error) {
	limit := clampLimit(p.Limit)
	offset := clampOffset(p.Offset)
	payload := map[string]any{"limit": limit, "offset": offset}
	if p.ParentPageID != "" {
		// Docmost resolves the space from the page ID; do not send both.
		payload["pageId"] = p.ParentPageID
	} else if p.SpaceID != "" {
		payload["spaceId"] = p.SpaceID
	}
	var raw listEnvelope[Page]
	if err := c.do(ctx, http.MethodPost, sidebarPagesPath, payload, &raw, false); err != nil {
		return PageList{}, err
	}
	items := raw.values()
	if items == nil {
		items = []Page{}
	}
	return PageList{
		Items:      items,
		HasMore:    raw.hasMore(offset, limit),
		NextOffset: offset + len(items),
	}, nil
}

// GetPage returns a page and its content in the requested format.
func (c *Client) GetPage(ctx context.Context, p GetPageParams) (PageContent, error) {
	format := p.Format
	if format == "" {
		format = "markdown"
	}
	payload := map[string]string{"pageId": p.PageID, "format": format}
	var page PageContent
	if err := c.do(ctx, http.MethodPost, pageInfoPath, payload, &page, false); err != nil {
		return PageContent{}, err
	}
	return page, nil
}

// CreatePage creates a page and returns the upstream representation.
func (c *Client) CreatePage(ctx context.Context, p CreatePageParams) (Page, error) {
	format := p.Format
	if format == "" {
		format = "markdown"
	}
	payload := map[string]any{
		"spaceId": p.SpaceID,
		"title":   p.Title,
		"content": p.Content,
		"format":  format,
	}
	if p.ParentPageID != "" {
		payload["parentPageId"] = p.ParentPageID
	}
	var page Page
	if err := c.do(ctx, http.MethodPost, pageCreatePath, payload, &page, true); err != nil {
		return Page{}, err
	}
	return page, nil
}

// UpdatePage updates a page. Only fields present in p are sent upstream.
func (c *Client) UpdatePage(ctx context.Context, p UpdatePageParams) (Page, error) {
	format := p.Format
	if format == "" {
		format = "markdown"
	}
	payload := map[string]any{"pageId": p.PageID, "format": format}
	if p.Title != nil {
		payload["title"] = *p.Title
	}
	if p.Content != nil {
		payload["content"] = *p.Content
	}
	if p.Operation != "" {
		payload["operation"] = p.Operation
	}
	var page Page
	if err := c.do(ctx, http.MethodPost, pageUpdatePath, payload, &page, true); err != nil {
		return Page{}, err
	}
	return page, nil
}
