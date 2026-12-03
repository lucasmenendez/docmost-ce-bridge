package docmost

import (
	"encoding/json"
	"time"
)

// Space is the upstream representation of a Docmost space.
type Space struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description,omitempty"`
	Role        string     `json:"role,omitempty"`
	CreatedAt   *time.Time `json:"createdAt,omitempty"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
}

// Page is the upstream representation of a Docmost page.
type Page struct {
	ID           string     `json:"id"`
	SpaceID      string     `json:"spaceId"`
	ParentPageID *string    `json:"parentPageId"`
	SlugID       string     `json:"slugId,omitempty"`
	Title        string     `json:"title"`
	HasChildren  *bool      `json:"hasChildren,omitempty"`
	CanEdit      *bool      `json:"canEdit,omitempty"`
	CreatedAt    *time.Time `json:"createdAt,omitempty"`
	UpdatedAt    *time.Time `json:"updatedAt,omitempty"`
}

// PageContent is a page together with its content in the requested format.
type PageContent struct {
	Page
	Content json.RawMessage `json:"content"`
}

// SearchHit is an upstream search result.
type SearchHit struct {
	ID      string  `json:"id,omitempty"`
	PageID  string  `json:"pageId,omitempty"`
	SpaceID string  `json:"spaceId,omitempty"`
	Title   string  `json:"title"`
	Excerpt string  `json:"excerpt,omitempty"`
	Score   float64 `json:"score,omitempty"`
}

// ListSpacesParams filters and paginates space listings.
type ListSpacesParams struct {
	Limit  int
	Offset int
}

// ListPagesParams filters and paginates page listings. When ParentPageID is
// set, children of that page are requested; otherwise root pages of SpaceID.
type ListPagesParams struct {
	SpaceID      string
	ParentPageID string
	Limit        int
	Offset       int
}

// GetPageParams selects the page and content format.
type GetPageParams struct {
	PageID string
	Format string
}

// SearchParams filters searches.
type SearchParams struct {
	Query   string
	SpaceID string
	Limit   int
	Offset  int
}

// CreatePageParams describes a new page.
type CreatePageParams struct {
	SpaceID      string
	ParentPageID string
	Title        string
	Content      string
	Format       string
}

// UpdatePageParams describes a page update. Nil fields are not sent upstream.
type UpdatePageParams struct {
	PageID    string
	Title     *string
	Content   *string
	Format    string
	Operation string
}

// SpaceList is a page of spaces.
type SpaceList struct {
	Items      []Space
	HasMore    bool
	NextOffset int
}

// PageList is a page of pages.
type PageList struct {
	Items      []Page
	HasMore    bool
	NextOffset int
}

// SearchResults is a page of search hits.
type SearchResults struct {
	Items      []SearchHit
	HasMore    bool
	NextOffset int
}

type listMeta struct {
	HasNextPage *bool  `json:"hasNextPage,omitempty"`
	NextCursor  string `json:"nextCursor,omitempty"`
	Total       *int   `json:"total,omitempty"`
}

type listEnvelope[T any] struct {
	Items []T      `json:"items"`
	Data  []T      `json:"data,omitempty"`
	Meta  listMeta `json:"meta,omitempty"`
}

func (l listEnvelope[T]) values() []T {
	if l.Items != nil {
		return l.Items
	}
	return l.Data
}

func (l listEnvelope[T]) hasMore(offset, limit int) bool {
	if l.Meta.HasNextPage != nil {
		return *l.Meta.HasNextPage
	}
	if l.Meta.Total != nil {
		return offset+len(l.values()) < *l.Meta.Total
	}
	return false
}

type searchEnvelope struct {
	Items   []SearchHit `json:"items"`
	Results []SearchHit `json:"results"`
	Meta    listMeta    `json:"meta,omitempty"`
}

func (s searchEnvelope) values() []SearchHit {
	if s.Items != nil {
		return s.Items
	}
	return s.Results
}
