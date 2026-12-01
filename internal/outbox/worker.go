package outbox

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/lib/pq"

	"articlesvc/internal/article"
)

type Indexer interface {
	Index(ctx context.Context, a article.Article) error
}

type Worker struct {
	db       *sql.DB
	idx      Indexer
	batch    int
	interval time.Duration
}

func NewWorker(db *sql.DB, idx Indexer, batch int, interval time.Duration) *Worker {
	return &Worker{db: db, idx: idx, batch: batch, interval: interval}
}

func (w *Worker) Run(ctx context.Context) {
	wait := w.interval
	for ctx.Err() == nil {
		n, err := w.tick(ctx)
		switch {
		case err != nil:
			log.Printf("outbox: %v", err)
			if wait < 30*time.Second {
				wait *= 2
			}
		case n == w.batch:
			wait = 0 // masih ada antrean, langsung lanjut
		default:
			wait = w.interval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// tick memproses satu batch. SKIP LOCKED: aman dijalankan banyak worker.
func (w *Worker) tick(ctx context.Context) (int, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
SELECT id, article_id FROM outbox
WHERE processed_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, w.batch)
	if err != nil {
		return 0, err
	}
	var ids []int64
	uniq := map[string]struct{}{}
	for rows.Next() {
		var id int64
		var aid string
		if err := rows.Scan(&id, &aid); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
		uniq[aid] = struct{}{}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}

	for aid := range uniq {
		var a article.Article
		err := tx.QueryRowContext(ctx, `
SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id WHERE a.id = $1`, aid).
			Scan(&a.ID, &a.AuthorID, &a.AuthorName, &a.Title, &a.Body, &a.CreatedAt)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return 0, err
		}
		if err := w.idx.Index(ctx, a); err != nil {
			return 0, err // rollback: baris outbox tetap pending, akan di-retry
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE outbox SET processed_at = now() WHERE id = ANY($1)`, pq.Array(ids)); err != nil {
		return 0, err
	}
	return len(ids), tx.Commit()
}