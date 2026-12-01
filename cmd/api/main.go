package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"articlesvc/internal/article"
	"articlesvc/internal/httpapi"
	"articlesvc/internal/outbox"
	"articlesvc/internal/postgres"
	"articlesvc/internal/search"
)

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	db, err := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(25)
	db.SetConnMaxLifetime(30 * time.Minute)

	es := search.NewElastic(getenv("ES_URL", "http://localhost:9200"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// ES boleh belum siap saat start: API tetap jalan, worker menunggu.
	go func() {
		for ctx.Err() == nil {
			c, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := es.EnsureIndex(c)
			cancel()
			if err == nil {
				break
			}
			log.Printf("es not ready: %v", err)
			time.Sleep(3 * time.Second)
		}
		outbox.NewWorker(db, es, 100, time.Second).Run(ctx)
	}()

	svc := article.NewService(postgres.New(db), es, 5*time.Second)
	srv := &http.Server{
		Addr:              getenv("ADDR", ":8080"),
		Handler:           httpapi.New(svc, db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sh)
	}()

	log.Printf("listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}