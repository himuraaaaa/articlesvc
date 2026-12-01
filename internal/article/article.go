package article

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type Article struct {
	ID         string    `json:"id"`
	AuthorID   string    `json:"author_id"`
	AuthorName string    `json:"author_name"`
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

type Cursor struct {
	CreatedAt time.Time
	ID        string
}

type ListParams struct {
	Query  string
	Author string
	Limit  int
	Cursor *Cursor
}

type Page struct {
	Items      []Article `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

type CreateInput struct {
	AuthorID string `json:"author_id"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

type UpdateInput struct {
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

type Store interface {
	Create(ctx context.Context, a Article) error
	Update(ctx context.Context, id string, title, body *string) (Article, error)
	AuthorIDsByName(ctx context.Context, name string) ([]string, error)
	List(ctx context.Context, authorIDs []string, limit int, cur *Cursor) ([]Article, error)
}

type Searcher interface {
	Search(ctx context.Context, p ListParams) ([]Article, error)
}

type cacheEntry struct {
	items []Article
	exp   time.Time
}

type Service struct {
	store  Store
	search Searcher
	ttl    time.Duration

	mu    sync.Mutex
	cache map[string]cacheEntry
	sf    singleflight.Group
}

// firstPageTTL <= 0 mematikan cache.
func NewService(st Store, se Searcher, firstPageTTL time.Duration) *Service {
	return &Service{store: st, search: se, ttl: firstPageTTL, cache: map[string]cacheEntry{}}
}

// Routing hybrid: ada query -> Elasticsearch, selain itu -> PostgreSQL.
func (s *Service) List(ctx context.Context, p ListParams) ([]Article, error) {
	p.Query = strings.TrimSpace(p.Query)
	p.Author = strings.TrimSpace(p.Author)
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 20
	}
	if p.Query != "" {
		return s.search.Search(ctx, p)
	}
	if p.Cursor != nil || s.ttl <= 0 {
		return s.load(ctx, p)
	}

	// Halaman pertama: cache TTL pendek + singleflight (redam lonjakan baca).
	key := strings.ToLower(p.Author) + "|" + strconv.Itoa(p.Limit)
	s.mu.Lock()
	if e, ok := s.cache[key]; ok && time.Now().Before(e.exp) {
		s.mu.Unlock()
		return e.items, nil
	}
	s.mu.Unlock()

	v, err, _ := s.sf.Do(key, func() (any, error) {
		items, err := s.load(ctx, p)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		if len(s.cache) > 1000 {
			s.cache = map[string]cacheEntry{}
		}
		s.cache[key] = cacheEntry{items: items, exp: time.Now().Add(s.ttl)}
		s.mu.Unlock()
		return items, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]Article), nil
}

func (s *Service) load(ctx context.Context, p ListParams) ([]Article, error) {
	var ids []string
	if p.Author != "" {
		var err error
		ids, err = s.store.AuthorIDsByName(ctx, p.Author)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return []Article{}, nil
		}
	}
	return s.store.List(ctx, ids, p.Limit, p.Cursor)
}

func (s *Service) invalidate() {
	s.mu.Lock()
	s.cache = map[string]cacheEntry{}
	s.mu.Unlock()
}

func (s *Service) Create(ctx context.Context, in CreateInput) (Article, error) {
	in.AuthorID = strings.TrimSpace(in.AuthorID)
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if in.AuthorID == "" || in.Title == "" || in.Body == "" ||
		len(in.Title) > 500 || len(in.Body) > 200_000 {
		return Article{}, ErrInvalid
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return Article{}, err
	}
	a := Article{
		ID: hex.EncodeToString(buf), AuthorID: in.AuthorID,
		Title: in.Title, Body: in.Body, CreatedAt: time.Now().UTC(),
	}
	if err := s.store.Create(ctx, a); err != nil {
		return Article{}, err
	}
	s.invalidate()
	return a, nil
}

// Update: hanya title/body. created_at tidak pernah berubah.
func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (Article, error) {
	if id == "" || (in.Title == nil && in.Body == nil) {
		return Article{}, ErrInvalid
	}
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" || len(t) > 500 {
			return Article{}, ErrInvalid
		}
		in.Title = &t
	}
	if in.Body != nil {
		b := strings.TrimSpace(*in.Body)
		if b == "" || len(b) > 200_000 {
			return Article{}, ErrInvalid
		}
		in.Body = &b
	}
	a, err := s.store.Update(ctx, id, in.Title, in.Body)
	if err != nil {
		return Article{}, err
	}
	s.invalidate()
	return a, nil
}