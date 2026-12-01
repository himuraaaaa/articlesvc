package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"articlesvc/internal/article"
	"articlesvc/internal/httpapi"
)

type store struct{}

func (store) Create(context.Context, article.Article) error { return nil }
func (store) Update(context.Context, string, *string, *string) (article.Article, error) {
	return article.Article{}, article.ErrNotFound
}
func (store) AuthorIDsByName(context.Context, string) ([]string, error) { return []string{"a1"}, nil }
func (store) List(context.Context, []string, int, *article.Cursor) ([]article.Article, error) {
	return []article.Article{{ID: "x", CreatedAt: time.Now()}}, nil
}

type downSearch struct{}

func (downSearch) Search(context.Context, article.ListParams) ([]article.Article, error) {
	return nil, article.ErrSearchUnavailable
}

type ping struct{}

func (ping) PingContext(context.Context) error { return nil }

func do(h http.Handler, method, url, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestEndpoints(t *testing.T) {
	h := httpapi.New(article.NewService(store{}, downSearch{}, 0), ping{})

	cases := []struct {
		name, method, url, body string
		want                    int
	}{
		{"create ok", "POST", "/articles", `{"author_id":"a1","title":"t","body":"b"}`, 201},
		{"create invalid", "POST", "/articles", `{"author_id":"a1","title":"","body":"b"}`, 400},
		{"list", "GET", "/articles", "", 200},
		{"list by author", "GET", "/articles?author=Budi", "", 200},
		{"search down -> 503", "GET", "/articles?query=banjir", "", 503},
		{"bad cursor", "GET", "/articles?cursor=!!", "", 400},
		{"bad limit", "GET", "/articles?limit=0", "", 400},
		{"patch unknown", "PATCH", "/articles/zzz", `{"title":"x"}`, 404},
		{"patch empty", "PATCH", "/articles/zzz", `{}`, 400},
		{"readyz", "GET", "/readyz", "", 200},
	}
	for _, c := range cases {
		if got := do(h, c.method, c.url, c.body).Code; got != c.want {
			t.Errorf("%s: want %d got %d", c.name, c.want, got)
		}
	}
}