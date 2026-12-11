package bridge

import (
	"context"
	"errors"
	"testing"

	"github.com/lucasmenendez/docmost-ce-bridge/internal/docmost"
)

const (
	spaceA = "11111111-1111-1111-1111-111111111111"
	spaceB = "22222222-2222-2222-2222-222222222222"
	pageA  = "33333333-3333-3333-3333-333333333333"
	pageB  = "44444444-4444-4444-4444-444444444444"
)

type fakeClient struct {
	spaces               docmost.SpaceList
	space                docmost.Space
	pages                docmost.PageList
	page                 docmost.PageContent
	created              docmost.Page
	updated              docmost.Page
	search               docmost.SearchResults
	attachments          docmost.AttachmentList
	attachment           docmost.Attachment
	attachmentFile       docmost.AttachmentFile
	comments             docmost.CommentList
	comment              docmost.Comment
	createdComment       docmost.Comment
	commentErr           error
	getCommentErr        error
	createCommentErr     error
	uploadErr            error
	err                  error
	listParams           docmost.ListPagesParams
	searchParam          docmost.SearchParams
	attachmentListParams docmost.ListPageAttachmentsParams
	commentListParams    docmost.ListPageCommentsParams
	createCommentParams  docmost.CreateCommentParams
	uploaded             docmost.Attachment
	uploadParams         docmost.UploadAttachmentParams
	uploadCalls          int
	getCommentID         string
	createCommentCalls   int
	attachmentInfoID     string
	downloadParams       docmost.DownloadAttachmentParams
	createCalls          int
	updateCalls          int
	commentCalls         int
}

func (f *fakeClient) Health(context.Context) error { return f.err }

func (f *fakeClient) ListSpaces(context.Context, docmost.ListSpacesParams) (docmost.SpaceList, error) {
	return f.spaces, f.err
}

func (f *fakeClient) GetSpace(context.Context, string) (docmost.Space, error) {
	return f.space, f.err
}

func (f *fakeClient) ListPages(_ context.Context, p docmost.ListPagesParams) (docmost.PageList, error) {
	f.listParams = p
	return f.pages, f.err
}

func (f *fakeClient) GetPage(_ context.Context, p docmost.GetPageParams) (docmost.PageContent, error) {
	if f.page.ID != "" && f.page.ID != p.PageID {
		return docmost.PageContent{}, docmost.ErrNotFound
	}
	return f.page, f.err
}

func (f *fakeClient) SearchPages(_ context.Context, p docmost.SearchParams) (docmost.SearchResults, error) {
	f.searchParam = p
	return f.search, f.err
}

func (f *fakeClient) CreatePage(_ context.Context, p docmost.CreatePageParams) (docmost.Page, error) {
	f.createCalls++
	return f.created, f.err
}

func (f *fakeClient) UpdatePage(_ context.Context, p docmost.UpdatePageParams) (docmost.Page, error) {
	f.updateCalls++
	return f.updated, f.err
}

func (f *fakeClient) ListPageAttachments(_ context.Context, p docmost.ListPageAttachmentsParams) (docmost.AttachmentList, error) {
	f.attachmentListParams = p
	return f.attachments, f.err
}

func (f *fakeClient) GetAttachmentInfo(_ context.Context, id string) (docmost.Attachment, error) {
	f.attachmentInfoID = id
	return f.attachment, f.err
}

func (f *fakeClient) DownloadAttachment(_ context.Context, p docmost.DownloadAttachmentParams) (docmost.AttachmentFile, error) {
	f.downloadParams = p
	return f.attachmentFile, f.err
}

func (f *fakeClient) ListPageComments(_ context.Context, p docmost.ListPageCommentsParams) (docmost.CommentList, error) {
	f.commentListParams = p
	f.commentCalls++
	return f.comments, f.commentErr
}

func (f *fakeClient) GetComment(_ context.Context, id string) (docmost.Comment, error) {
	f.getCommentID = id
	if f.getCommentErr != nil {
		return docmost.Comment{}, f.getCommentErr
	}
	return f.comment, nil
}

func (f *fakeClient) CreateComment(_ context.Context, p docmost.CreateCommentParams) (docmost.Comment, error) {
	f.createCommentCalls++
	f.createCommentParams = p
	if f.createCommentErr != nil {
		return docmost.Comment{}, f.createCommentErr
	}
	return f.createdComment, nil
}

func (f *fakeClient) UploadAttachment(_ context.Context, p docmost.UploadAttachmentParams) (docmost.Attachment, error) {
	f.uploadCalls++
	f.uploadParams = p
	return f.uploaded, f.uploadErr
}

func ctxWith(p Principal) context.Context {
	return WithPrincipal(context.Background(), p)
}

func readPrincipal() Principal {
	return Principal{ID: "test", Scopes: []Scope{ScopeRead}, AllSpaces: true}
}

func writePrincipal() Principal {
	return Principal{ID: "writer", Scopes: []Scope{ScopeRead, ScopePagesWrite}, AllSpaces: true}
}

func TestRequiresPrincipal(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	if _, err := svc.ListSpaces(context.Background(), ListSpacesInput{}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}

func TestReadOnlyRejectsWrites(t *testing.T) {
	svc := New(&fakeClient{}, Options{ReadOnly: true}, nil)
	_, err := svc.CreatePage(ctxWith(writePrincipal()), CreatePageInput{
		SpaceID: spaceA,
		Title:   "Title",
		Content: "Body",
	})
	if !errors.Is(err, ErrReadOnly) {
		t.Fatalf("err = %v, want ErrReadOnly", err)
	}
}

func TestMissingScopeRejectsWrites(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	_, err := svc.CreatePage(ctxWith(readPrincipal()), CreatePageInput{
		SpaceID: spaceA,
		Title:   "Title",
		Content: "Body",
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v, want ErrForbidden", err)
	}
}

func TestGetPageChecksRealSpace(t *testing.T) {
	fake := &fakeClient{page: docmost.PageContent{Page: docmost.Page{ID: pageB, SpaceID: spaceB}}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	_, err := svc.GetPage(ctxWith(p), GetPageInput{PageID: pageB})
	if !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("err = %v, want ErrPageNotFound", err)
	}
}

func TestCreatePageValidation(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	p := writePrincipal()

	cases := []struct {
		name  string
		input CreatePageInput
	}{
		{"missing title", CreatePageInput{SpaceID: spaceA, Content: "x"}},
		{"bad space", CreatePageInput{SpaceID: "nope", Title: "T"}},
		{"html write", CreatePageInput{SpaceID: spaceA, Title: "T", Format: FormatHTML}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.CreatePage(ctxWith(p), tc.input); !errors.Is(err, ErrValidation) {
				t.Fatalf("err = %v, want ErrValidation", err)
			}
		})
	}
}

func TestCreatePageParentMustMatchSpace(t *testing.T) {
	fake := &fakeClient{page: docmost.PageContent{Page: docmost.Page{ID: pageB, SpaceID: spaceB}}}
	svc := New(fake, Options{}, nil)
	_, err := svc.CreatePage(ctxWith(writePrincipal()), CreatePageInput{
		SpaceID:      spaceA,
		ParentPageID: pageB,
		Title:        "Title",
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestListPagesDerivesSingleAllowedSpace(t *testing.T) {
	fake := &fakeClient{pages: docmost.PageList{Items: []docmost.Page{{ID: pageA, SpaceID: spaceA}}}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	list, err := svc.ListPages(ctxWith(p), ListPagesInput{})
	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	if fake.listParams.SpaceID != spaceA {
		t.Fatalf("upstream space = %q, want %q", fake.listParams.SpaceID, spaceA)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(list.Items))
	}
}

func TestListPagesFiltersResultsBySpace(t *testing.T) {
	fake := &fakeClient{pages: docmost.PageList{Items: []docmost.Page{
		{ID: pageA, SpaceID: spaceA},
		{ID: pageB, SpaceID: spaceB},
	}}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	list, err := svc.ListPages(ctxWith(p), ListPagesInput{SpaceID: spaceA})
	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != pageA {
		t.Fatalf("unexpected items: %+v", list.Items)
	}
}

func TestSearchRequiresSpaceWhenMultipleAllowed(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	p := Principal{ID: "multi", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA, spaceB}}
	_, err := svc.Search(ctxWith(p), SearchInput{Query: "x"})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestSearchFiltersUnauthorizedHits(t *testing.T) {
	fake := &fakeClient{search: docmost.SearchResults{Items: []docmost.SearchHit{
		{ID: pageA, SpaceID: spaceA, Title: "A"},
		{ID: pageB, SpaceID: spaceB, Title: "B"},
	}}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	list, err := svc.Search(ctxWith(p), SearchInput{Query: "x"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].PageID != pageA {
		t.Fatalf("unexpected items: %+v", list.Items)
	}
}

func TestUpdatePageRequiresTitleOrContent(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	_, err := svc.UpdatePage(ctxWith(writePrincipal()), UpdatePageInput{PageID: pageA})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestUpdatePageRejectsEmptyAppend(t *testing.T) {
	empty := ""
	svc := New(&fakeClient{}, Options{}, nil)
	_, err := svc.UpdatePage(ctxWith(writePrincipal()), UpdatePageInput{
		PageID:    pageA,
		Content:   &empty,
		Operation: OperationAppend,
	})
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestUpdatePageAllowsEmptyReplace(t *testing.T) {
	empty := ""
	fake := &fakeClient{
		page:    docmost.PageContent{Page: docmost.Page{ID: pageA, SpaceID: spaceA}},
		updated: docmost.Page{ID: pageA, SpaceID: spaceA},
	}
	svc := New(fake, Options{}, nil)
	if _, err := svc.UpdatePage(ctxWith(writePrincipal()), UpdatePageInput{
		PageID:    pageA,
		Content:   &empty,
		Operation: OperationReplace,
	}); err != nil {
		t.Fatalf("UpdatePage: %v", err)
	}
	if fake.updateCalls != 1 {
		t.Fatalf("updateCalls = %d, want 1", fake.updateCalls)
	}
}

func TestListSpacesFiltersAllowlist(t *testing.T) {
	fake := &fakeClient{spaces: docmost.SpaceList{Items: []docmost.Space{
		{ID: spaceA, Name: "A"},
		{ID: spaceB, Name: "B"},
	}}}
	svc := New(fake, Options{}, nil)
	p := Principal{ID: "limited", Scopes: []Scope{ScopeRead}, AllowedSpaces: []string{spaceA}}
	list, err := svc.ListSpaces(ctxWith(p), ListSpacesInput{})
	if err != nil {
		t.Fatalf("ListSpaces: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != spaceA {
		t.Fatalf("unexpected items: %+v", list.Items)
	}
}
