package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"articlesvc/internal/article"
)

type Pinger interface {
	PingContext(ctx context.Context) error
}

type Handler struct {
	svc *article.Service
	db  Pinger
}

func New(svc *article.Service, db Pinger) http.Handler {
	h := &Handler{svc: svc, db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /articles", h.create)
	mux.HandleFunc("GET /articles", h.list)
	mux.HandleFunc("PATCH /articles/{id}", h.update)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", h.ready)
	return mux
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var in article.CreateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, article.ErrInvalid)
		return
	}
	a, err := h.svc.Create(r.Context(), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var in article.UpdateInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, article.ErrInvalid)
		return
	}
	a, err := h.svc.Update(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	limit := 20
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100 {
			writeErr(w, article.ErrInvalid)
			return
		}
		limit = n
	}
	var cur *article.Cursor
	if s := q.Get("cursor"); s != "" {
		c, err := article.DecodeCursor(s)
		if err != nil {
			writeErr(w, err)
			return
		}
		cur = c
	}

	items, err := h.svc.List(r.Context(), article.ListParams{
		Query: q.Get("query"), Author: q.Get("author"), Limit: limit, Cursor: cur,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	page := article.Page{Items: items}
	if len(items) == limit {
		last := items[len(items)-1]
		page.NextCursor = article.EncodeCursor(article.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.db.PingContext(ctx); err != nil {
		http.Error(w, "db down", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code, msg := http.StatusInternalServerError, "internal error"
	switch {
	case errors.Is(err, article.ErrInvalid):
		code, msg = http.StatusBadRequest, "invalid input"
	case errors.Is(err, article.ErrNotFound):
		code, msg = http.StatusNotFound, "article not found"
	case errors.Is(err, article.ErrAuthorNotFound):
		code, msg = http.StatusUnprocessableEntity, "author not found"
	case errors.Is(err, article.ErrSearchUnavailable):
		code, msg = http.StatusServiceUnavailable, "search temporarily unavailable"
	}
	writeJSON(w, code, map[string]string{"error": msg})
}