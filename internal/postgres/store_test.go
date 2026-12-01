package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"articlesvc/internal/article"
	"articlesvc/internal/postgres"
)

func TestSameNameAuthorsAndKeyset(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := fmt.Sprintf("t%d", time.Now().UnixNano())
	name := "Same Name " + p

	t.Cleanup(func() {
		db.Exec(`DELETE FROM outbox WHERE article_id LIKE $1`, p+"%")
		db.Exec(`DELETE FROM articles WHERE id LIKE $1`, p+"%")
		db.Exec(`DELETE FROM authors WHERE id LIKE $1`, p+"%")
	})
	for _, id := range []string{p + "-a", p + "-b"} {
		if _, err := db.Exec(`INSERT INTO authors VALUES ($1, $2)`, id, name); err != nil {
			t.Fatal(err)
		}
	}

	s := postgres.New(db)
	base := time.Now().UTC().Truncate(time.Microsecond)
	for i := 0; i < 5; i++ {
		aid := p + "-a"
		if i%2 == 1 {
			aid = p + "-b"
		}
		err := s.Create(ctx, article.Article{
			ID: fmt.Sprintf("%s-%d", p, i), AuthorID: aid, Title: "t", Body: "b",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	ids, err := s.AuthorIDsByName(ctx, strings.ToUpper(name))
	if err != nil || len(ids) != 2 {
		t.Fatalf("want 2 author ids (case-insensitive), got %v %v", ids, err)
	}

	first, err := s.List(ctx, ids, 2, nil)
	if err != nil || len(first) != 2 || first[0].ID != p+"-4" {
		t.Fatalf("first page wrong: %+v %v", first, err)
	}
	cur := &article.Cursor{CreatedAt: first[1].CreatedAt, ID: first[1].ID}
	rest, err := s.List(ctx, ids, 10, cur)
	if err != nil || len(rest) != 3 || rest[0].ID != p+"-2" || rest[2].ID != p+"-0" {
		t.Fatalf("keyset page wrong: %+v %v", rest, err)
	}

	err = s.Create(ctx, article.Article{ID: p + "-x", AuthorID: "nope-" + p, Title: "t", Body: "b", CreatedAt: base})
	if !errors.Is(err, article.ErrAuthorNotFound) {
		t.Fatalf("want ErrAuthorNotFound, got %v", err)
	}

	title := "edited"
	u, err := s.Update(ctx, p+"-0", &title, nil)
	if err != nil || u.Title != "edited" || !u.CreatedAt.Equal(base) {
		t.Fatalf("update must keep created_at: %+v %v", u, err)
	}
}