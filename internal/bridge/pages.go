package bridge

import (
	"context"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

// ListPages returns root pages of a space or direct children of a page.
func (s *Service) ListPages(ctx context.Context, in ListPagesInput) (ListResult[Page], error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return ListResult[Page]{}, err
	}
	limit, err := s.pageSize(in.Limit)
	if err != nil {
		return ListResult[Page]{}, err
	}
	offset, err := s.offset(in.Offset)
	if err != nil {
		return ListResult[Page]{}, err
	}

	spaceID := in.SpaceID
	if in.ParentPageID != "" {
		if err := validateID("parent_page_id", in.ParentPageID); err != nil {
			return ListResult[Page]{}, err
		}
		parent, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.ParentPageID, Format: string(FormatMarkdown)})
		if err != nil {
			return ListResult[Page]{}, mapDocmost(err, ErrPageNotFound)
		}
		if !p.CanAccessSpace(parent.SpaceID) {
			return ListResult[Page]{}, ErrPageNotFound
		}
		if spaceID != "" && spaceID != parent.SpaceID {
			return ListResult[Page]{}, validationError("parent_page_id does not belong to space_id")
		}
		spaceID = parent.SpaceID
	}

	spaceID, err = s.resolveSpace(p, spaceID)
	if err != nil {
		return ListResult[Page]{}, err
	}

	list, err := s.client.ListPages(ctx, docmost.ListPagesParams{
		SpaceID:      spaceID,
		ParentPageID: in.ParentPageID,
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		return ListResult[Page]{}, mapDocmost(err, ErrPageNotFound)
	}
	items := make([]Page, 0, len(list.Items))
	for _, page := range list.Items {
		if !p.CanAccessSpace(page.SpaceID) {
			continue
		}
		items = append(items, normalizePage(page))
	}
	hasMore := list.HasMore
	return ListResult[Page]{Items: items, HasMore: &hasMore}, nil
}

// GetPage returns a page and its content.
func (s *Service) GetPage(ctx context.Context, in GetPageInput) (PageContent, error) {
	p, err := s.authorize(ctx, ScopeRead)
	if err != nil {
		return PageContent{}, err
	}
	if err := validateID("page_id", in.PageID); err != nil {
		return PageContent{}, err
	}
	format, err := validateReadFormat(in.Format)
	if err != nil {
		return PageContent{}, err
	}
	page, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.PageID, Format: string(format)})
	if err != nil {
		return PageContent{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(page.SpaceID) {
		return PageContent{}, ErrPageNotFound
	}
	result := normalizePageContent(page, format)
	if in.IncludeAttachments {
		attachments, err := s.listAttachments(ctx, p, page.Page, s.limits().DefaultPageSize, "")
		if err != nil {
			return PageContent{}, err
		}
		result.Attachments = &attachments
	}
	return result, nil
}

// CreatePage creates a Markdown page.
func (s *Service) CreatePage(ctx context.Context, in CreatePageInput) (Page, error) {
	p, err := s.authorizeWrite(ctx)
	if err != nil {
		return Page{}, err
	}
	title, err := validateTitle(in.Title)
	if err != nil {
		return Page{}, err
	}
	if err := s.validateContent(in.Content); err != nil {
		return Page{}, err
	}
	format, err := validateWriteFormat(in.Format)
	if err != nil {
		return Page{}, err
	}

	spaceID := in.SpaceID
	if in.ParentPageID != "" {
		if err := validateID("parent_page_id", in.ParentPageID); err != nil {
			return Page{}, err
		}
		parent, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.ParentPageID, Format: string(FormatMarkdown)})
		if err != nil {
			return Page{}, mapDocmost(err, ErrPageNotFound)
		}
		if !p.CanAccessSpace(parent.SpaceID) {
			return Page{}, ErrPageNotFound
		}
		if spaceID != "" && spaceID != parent.SpaceID {
			return Page{}, validationError("parent_page_id does not belong to space_id")
		}
		spaceID = parent.SpaceID
	}
	if err := validateID("space_id", spaceID); err != nil {
		return Page{}, err
	}
	if !p.CanAccessSpace(spaceID) {
		return Page{}, ErrSpaceNotFound
	}

	page, err := s.client.CreatePage(ctx, docmost.CreatePageParams{
		SpaceID:      spaceID,
		ParentPageID: in.ParentPageID,
		Title:        title,
		Content:      in.Content,
		Format:       string(format),
	})
	if err != nil {
		return Page{}, mapDocmost(err, ErrSpaceNotFound)
	}
	return normalizePage(page), nil
}

// UpdatePage updates a page using Docmost's native append, prepend or replace
// operations.
func (s *Service) UpdatePage(ctx context.Context, in UpdatePageInput) (Page, error) {
	p, err := s.authorizeWrite(ctx)
	if err != nil {
		return Page{}, err
	}
	if err := validateID("page_id", in.PageID); err != nil {
		return Page{}, err
	}
	if in.Title == nil && in.Content == nil {
		return Page{}, validationError("title or content is required")
	}

	var title *string
	if in.Title != nil {
		normalized, err := validateTitle(*in.Title)
		if err != nil {
			return Page{}, err
		}
		title = &normalized
	}

	var content *string
	operation := OperationAppend
	if in.Content != nil {
		if err := s.validateContent(*in.Content); err != nil {
			return Page{}, err
		}
		operation, err = validateOperation(in.Operation)
		if err != nil {
			return Page{}, err
		}
		if *in.Content == "" && operation != OperationReplace {
			return Page{}, validationError("empty content is only allowed with replace")
		}
		content = in.Content
	}

	current, err := s.client.GetPage(ctx, docmost.GetPageParams{PageID: in.PageID, Format: string(FormatMarkdown)})
	if err != nil {
		return Page{}, mapDocmost(err, ErrPageNotFound)
	}
	if !p.CanAccessSpace(current.SpaceID) {
		return Page{}, ErrPageNotFound
	}

	page, err := s.client.UpdatePage(ctx, docmost.UpdatePageParams{
		PageID:    in.PageID,
		Title:     title,
		Content:   content,
		Format:    string(FormatMarkdown),
		Operation: string(operation),
	})
	if err != nil {
		return Page{}, mapDocmost(err, ErrPageNotFound)
	}
	return normalizePage(page), nil
}

func (s *Service) resolveSpace(p Principal, spaceID string) (string, error) {
	if spaceID != "" {
		if err := validateID("space_id", spaceID); err != nil {
			return "", err
		}
		if !p.CanAccessSpace(spaceID) {
			return "", ErrSpaceNotFound
		}
		return spaceID, nil
	}
	if !p.AllSpaces {
		switch len(p.AllowedSpaces) {
		case 1:
			return p.AllowedSpaces[0], nil
		case 0:
			return "", ErrForbidden
		default:
			return "", validationError("space_id is required when the token allows multiple spaces")
		}
	}
	return "", validationError("space_id is required")
}
