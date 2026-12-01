package article_test

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"articlesvc/internal/article"
)

type fakeStore struct {
	listCalls int
	ids       []string
}

func (f *fakeStore) Create(context.Context, article.Article) error { return nil }
func (f *fakeStore) Update(context.Context, string, *string, *string) (article.Article, error) {
	return article.Article{}, article.ErrNotFound
}
func (f *fakeStore) AuthorIDsByName(context.Context, string) ([]string, error) { return f.ids, nil }
func (f *fakeStore) List(context.Context, []string, int, *article.Cursor) ([]article.Article, error) {
	f.listCalls++
	return []article.Article{{ID: "x"}}, nil
}

type fakeSearch struct{ calls int }

func (f *fakeSearch) Search(context.Context, article.ListParams) ([]article.Article, error) {
	f.calls++
	return []article.Article{{ID: "s"}}, nil
}

func TestRouting(t *testing.T) {
	st, se := &fakeStore{ids: []string{"a1"}}, &fakeSearch{}
	svc := article.NewService(st, se, 0)
	ctx := context.Background()

	if _, err := svc.List(ctx, article.ListParams{Query: "banjir"}); err != nil || se.calls != 1 || st.listCalls != 0 {
		t.Fatalf("query must go to search: err=%v search=%d pg=%d", err, se.calls, st.listCalls)
	}
	if _, err := svc.List(ctx, article.ListParams{Author: "Budi"}); err != nil || st.listCalls != 1 {
		t.Fatalf("author-only must go to postgres")
	}
	if _, err := svc.List(ctx, article.ListParams{Query: "x", Author: "Budi"}); err != nil || se.calls != 2 {
		t.Fatalf("query+author must go to search")
	}
}

func TestUnknownAuthorReturnsEmpty(t *testing.T) {
	svc := article.NewService(&fakeStore{}, &fakeSearch{}, 0)
	items, err := svc.List(context.Background(), article.ListParams{Author: "nobody"})
	if err != nil || len(items) != 0 {
		t.Fatalf("want empty, got %v %v", items, err)
	}
}

func TestFirstPageCache(t *testing.T) {
	st := &fakeStore{}
	svc := article.NewService(st, &fakeSearch{}, time.Minute)
	for i := 0; i < 3; i++ {
		if _, err := svc.List(context.Background(), article.ListParams{}); err != nil {
			t.Fatal(err)
		}
	}
	if st.listCalls != 1 {
		t.Fatalf("expected 1 db call, got %d", st.listCalls)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	in := article.Cursor{CreatedAt: time.Now().UTC(), ID: "abc"}
	out, err := article.DecodeCursor(article.EncodeCursor(in))
	if err != nil || !out.CreatedAt.Equal(in.CreatedAt) || out.ID != in.ID {
		t.Fatalf("roundtrip failed: %v %+v", err, out)
	}
	if _, err := article.DecodeCursor("!!bad"); err == nil {
		t.Fatal("expected error")
	}
	malformed := base64.RawURLEncoding.EncodeToString([]byte("not-a-time\nabc"))
	if _, err := article.DecodeCursor(malformed); err == nil {
		t.Fatal("expected malformed timestamp error")
	}
}

func TestCreateValidation(t *testing.T) {
	svc := article.NewService(&fakeStore{}, &fakeSearch{}, 0)
	if _, err := svc.Create(context.Background(), article.CreateInput{AuthorID: "a", Title: " ", Body: "b"}); err == nil {
		t.Fatal("empty title must fail")
	}
}
