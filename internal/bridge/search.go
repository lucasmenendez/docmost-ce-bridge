package bridge

import (
	"context"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// Search searches pages through Docmost, enforcing the space allowlist.
func (s *Service) Search(ctx context.Context, in SearchInput) (ListResult[SearchResult], error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return ListResult[SearchResult]{}, err
	}
	query, err := validateQuery(in.Query)
	if err != nil {
		return ListResult[SearchResult]{}, err
	}
	limit, err := s.searchSize(in.Limit)
	if err != nil {
		return ListResult[SearchResult]{}, err
	}
	offset, err := s.offset(in.Offset)
	if err != nil {
		return ListResult[SearchResult]{}, err
	}
	spaceID, err := s.resolveSearchSpace(p, in.SpaceID)
	if err != nil {
		return ListResult[SearchResult]{}, err
	}

	results, err := s.client.SearchPages(ctx, docmost.SearchParams{
		Query:   query,
		SpaceID: spaceID,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return ListResult[SearchResult]{}, mapDocmost(err, ErrNotFound)
	}
	items := make([]SearchResult, 0, len(results.Items))
	for _, hit := range results.Items {
		if !p.AllSpaces && !p.CanAccessSpace(hit.SpaceID) {
			continue
		}
		items = append(items, normalizeSearchHit(hit))
	}
	hasMore := results.HasMore
	return ListResult[SearchResult]{Items: items, HasMore: &hasMore}, nil
}

func (s *Service) resolveSearchSpace(p Principal, spaceID string) (string, error) {
	if spaceID != "" {
		if err := validateID("space_id", spaceID); err != nil {
			return "", err
		}
		if !p.CanAccessSpace(spaceID) {
			return "", ErrSpaceNotFound
		}
		return spaceID, nil
	}
	if p.AllSpaces {
		return "", nil
	}
	switch len(p.AllowedSpaces) {
	case 1:
		return p.AllowedSpaces[0], nil
	case 0:
		return "", ErrForbidden
	default:
		return "", validationError("space_id is required when the token allows multiple spaces")
	}
}
