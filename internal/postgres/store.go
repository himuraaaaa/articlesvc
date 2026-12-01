package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"articlesvc/internal/article"
)

type Store struct{ db *sql.DB }

func New(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) AuthorIDsByName(ctx context.Context, name string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM authors WHERE lower(name) = lower($1)`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// List: keyset pagination. Klausa WHERE disusun dinamis supaya planner
// bisa pakai index (tanpa pola "$1 IS NULL OR ...").
func (s *Store) List(ctx context.Context, authorIDs []string, limit int, cur *article.Cursor) ([]article.Article, error) {
	var (
		where []string
		args  []any
	)
	if len(authorIDs) > 0 {
		args = append(args, pq.Array(authorIDs))
		where = append(where, fmt.Sprintf("a.author_id = ANY($%d)", len(args)))
	}
	if cur != nil {
		args = append(args, cur.CreatedAt, cur.ID)
		where = append(where, fmt.Sprintf("(a.created_at, a.id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit)

	q := `SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += fmt.Sprintf(" ORDER BY a.created_at DESC, a.id DESC LIMIT $%d", len(args))

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]article.Article, 0, limit)
	for rows.Next() {
		var a article.Article
		if err := rows.Scan(&a.ID, &a.AuthorID, &a.AuthorName, &a.Title, &a.Body, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) Create(ctx context.Context, a article.Article) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO articles (id, author_id, title, body, created_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		a.ID, a.AuthorID, a.Title, a.Body, a.CreatedAt); err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23503" {
			return article.ErrAuthorNotFound
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO outbox (article_id) VALUES ($1)`, a.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// Update: ubah title/body (NULL = tidak diubah) + outbox, satu transaksi.
func (s *Store) Update(ctx context.Context, id string, title, body *string) (article.Article, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return article.Article{}, err
	}
	defer tx.Rollback()

	var a article.Article
	err = tx.QueryRowContext(ctx, `
UPDATE articles
SET title = COALESCE($2, title), body = COALESCE($3, body), updated_at = now()
WHERE id = $1
RETURNING id, author_id, title, body, created_at`, id, title, body).
		Scan(&a.ID, &a.AuthorID, &a.Title, &a.Body, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return article.Article{}, article.ErrNotFound
	}
	if err != nil {
		return article.Article{}, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT name FROM authors WHERE id = $1`, a.AuthorID).
		Scan(&a.AuthorName); err != nil {
		return article.Article{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO outbox (article_id) VALUES ($1)`, a.ID); err != nil {
		return article.Article{}, err
	}
	return a, tx.Commit()
}