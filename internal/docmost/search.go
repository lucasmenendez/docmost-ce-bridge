package docmost

import (
	"context"
	"net/http"
)

const searchPath = "/api/search/"

// SearchPages delegates full-text search to Docmost.
func (c *Client) SearchPages(ctx context.Context, p SearchParams) (SearchResults, error) {
	limit := clampLimit(p.Limit)
	offset := clampOffset(p.Offset)
	payload := map[string]any{
		"query":  p.Query,
		"limit":  limit,
		"offset": offset,
	}
	if p.SpaceID != "" {
		payload["spaceId"] = p.SpaceID
	}
	var raw searchEnvelope
	if err := c.do(ctx, http.MethodPost, searchPath, payload, &raw, false); err != nil {
		return SearchResults{}, err
	}
	items := raw.values()
	if items == nil {
		items = []SearchHit{}
	}
	hasMore := false
	if raw.Meta.HasNextPage != nil {
		hasMore = *raw.Meta.HasNextPage
	} else if raw.Meta.Total != nil {
		hasMore = offset+len(items) < *raw.Meta.Total
	}
	return SearchResults{
		Items:      items,
		HasMore:    hasMore,
		NextOffset: offset + len(items),
	}, nil
}
