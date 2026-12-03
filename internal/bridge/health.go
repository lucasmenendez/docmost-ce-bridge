package bridge

import "context"

// Health verifies that the bridge can reach Docmost with its session.
func (s *Service) Health(ctx context.Context) error {
	if _, err := s.authorize(ctx, ScopeRead); err != nil {
		return err
	}
	if err := s.client.Health(ctx); err != nil {
		return mapDocmost(err, ErrUpstream)
	}
	return nil
}
