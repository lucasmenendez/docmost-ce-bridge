package docmost

import (
	"context"
	"net/http"
)

const (
	spacesPath     = "/api/spaces/"
	spaceInfoPath  = "/api/spaces/info"
	defaultPerPage = 50
	maxPerPage     = 100
)

// ListSpaces returns the spaces visible to the configured Docmost account.
func (c *Client) ListSpaces(ctx context.Context, p ListSpacesParams) (SpaceList, error) {
	limit := clampLimit(p.Limit)
	offset := clampOffset(p.Offset)
	var raw listEnvelope[Space]
	payload := map[string]any{"limit": limit, "offset": offset}
	if err := c.do(ctx, http.MethodPost, spacesPath, payload, &raw, false); err != nil {
		return SpaceList{}, err
	}
	items := raw.values()
	if items == nil {
		items = []Space{}
	}
	return SpaceList{
		Items:      items,
		HasMore:    raw.hasMore(offset, limit),
		NextOffset: offset + len(items),
	}, nil
}

// GetSpace returns a single space by ID.
func (c *Client) GetSpace(ctx context.Context, id string) (Space, error) {
	var space Space
	payload := map[string]string{"spaceId": id}
	if err := c.do(ctx, http.MethodPost, spaceInfoPath, payload, &space, false); err != nil {
		return Space{}, err
	}
	return space, nil
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultPerPage
	}
	if limit > maxPerPage {
		return maxPerPage
	}
	return limit
}

func clampOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}
