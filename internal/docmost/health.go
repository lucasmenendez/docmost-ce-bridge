package docmost

import "context"

// Health performs an authenticated, low-cost upstream check. Unauthenticated
// /api/health endpoints are not sufficient for readiness.
func (c *Client) Health(ctx context.Context) error {
	_, err := c.ListSpaces(ctx, ListSpacesParams{Limit: 1})
	return err
}
