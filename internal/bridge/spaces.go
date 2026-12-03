package bridge

import (
	"context"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// ListSpaces returns the spaces the principal may access.
func (s *Service) ListSpaces(ctx context.Context, in ListSpacesInput) (ListResult[Space], error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return ListResult[Space]{}, err
	}
	limit, err := s.pageSize(in.Limit)
	if err != nil {
		return ListResult[Space]{}, err
	}
	offset, err := s.offset(in.Offset)
	if err != nil {
		return ListResult[Space]{}, err
	}
	list, err := s.client.ListSpaces(ctx, docmost.ListSpacesParams{Limit: limit, Offset: offset})
	if err != nil {
		return ListResult[Space]{}, mapDocmost(err, ErrSpaceNotFound)
	}
	items := make([]Space, 0, len(list.Items))
	for _, space := range list.Items {
		if !p.CanAccessSpace(space.ID) {
			continue
		}
		items = append(items, normalizeSpace(space))
	}
	hasMore := list.HasMore
	return ListResult[Space]{Items: items, HasMore: &hasMore}, nil
}

// GetSpace returns a single space if the principal may access it.
func (s *Service) GetSpace(ctx context.Context, in GetSpaceInput) (Space, error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return Space{}, err
	}
	if err := validateID("space_id", in.SpaceID); err != nil {
		return Space{}, err
	}
	if !p.CanAccessSpace(in.SpaceID) {
		return Space{}, ErrSpaceNotFound
	}
	space, err := s.client.GetSpace(ctx, in.SpaceID)
	if err != nil {
		return Space{}, mapDocmost(err, ErrSpaceNotFound)
	}
	if !p.CanAccessSpace(space.ID) {
		return Space{}, ErrSpaceNotFound
	}
	return normalizeSpace(space), nil
}
