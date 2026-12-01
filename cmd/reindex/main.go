package main

import (
	"context"
	"database/sql"
	"log"
	"os"

	_ "github.com/lib/pq"

	"articlesvc/internal/article"
	"articlesvc/internal/postgres"
	"articlesvc/internal/search"
)

func main() {
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	es := search.NewElastic(os.Getenv("ES_URL"))
	ctx := context.Background()

	if err := es.EnsureIndex(ctx); err != nil {
		log.Fatal(err)
	}
	st := postgres.New(db)
	var cur *article.Cursor
	total := 0
	for {
		items, err := st.List(ctx, nil, 2000, cur)
		if err != nil {
			log.Fatal(err)
		}
		if len(items) == 0 {
			break
		}
		if err := es.Bulk(ctx, items); err != nil {
			log.Fatal(err)
		}
		total += len(items)
		last := items[len(items)-1]
		cur = &article.Cursor{CreatedAt: last.CreatedAt, ID: last.ID}
		if total%100000 == 0 {
			log.Printf("indexed %d", total)
		}
	}
	_ = es.Refresh(ctx)
	log.Printf("done: %d documents", total)
}