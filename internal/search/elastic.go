package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"articlesvc/internal/article"
)

const indexName = "articles"

const mapping = `{
  "settings": {
    "number_of_shards": 3,
    "number_of_replicas": 1,
    "analysis": {
      "normalizer": { "lc": { "type": "custom", "filter": ["lowercase"] } },
      "filter": {
        "indonesian_stop": { "type": "stop", "stopwords": "_indonesian_" },
        "english_stop":    { "type": "stop", "stopwords": "_english_" },
        "english_stemmer": { "type": "stemmer", "language": "english" }
      },
      "analyzer": {
        "id_text": { "tokenizer": "standard", "filter": ["lowercase", "asciifolding", "indonesian_stop"] },
        "en_text": { "tokenizer": "standard", "filter": ["lowercase", "asciifolding", "english_stop", "english_stemmer"] }
      }
    }
  },
  "mappings": {
    "properties": {
      "id":          { "type": "keyword" },
      "author_id":   { "type": "keyword" },
      "author_name": { "type": "keyword", "normalizer": "lc" },
      "title": { "type": "text", "analyzer": "id_text", "fields": { "en": { "type": "text", "analyzer": "en_text" } } },
      "body":  { "type": "text", "analyzer": "id_text", "fields": { "en": { "type": "text", "analyzer": "en_text" } } },
      "created_at": { "type": "date" }
    }
  }
}`

type Elastic struct {
	base string
	hc   *http.Client

	mu        sync.Mutex
	fails     int
	openUntil time.Time
}

func NewElastic(base string) *Elastic {
	return &Elastic{base: strings.TrimRight(base, "/"), hc: &http.Client{}}
}

func (e *Elastic) req(ctx context.Context, method, path, ctype string, body io.Reader, out any) (int, error) {
	r, err := http.NewRequestWithContext(ctx, method, e.base+path, body)
	if err != nil {
		return 0, err
	}
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	resp, err := e.hc.Do(r)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode < 300 {
		return resp.StatusCode, json.NewDecoder(resp.Body).Decode(out)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

func (e *Elastic) jsonReq(ctx context.Context, method, path string, in, out any) (int, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	return e.req(ctx, method, path, "application/json", bytes.NewReader(b), out)
}

func (e *Elastic) EnsureIndex(ctx context.Context) error {
	st, err := e.req(ctx, http.MethodHead, "/"+indexName, "", nil, nil)
	if err != nil {
		return err
	}
	if st == http.StatusOK {
		return nil
	}
	st, err = e.req(ctx, http.MethodPut, "/"+indexName, "application/json", strings.NewReader(mapping), nil)
	if err != nil {
		return err
	}
	if st >= 300 {
		return fmt.Errorf("create index: status %d", st)
	}
	return nil
}

func (e *Elastic) Index(ctx context.Context, a article.Article) error {
	st, err := e.jsonReq(ctx, http.MethodPut, "/"+indexName+"/_doc/"+url.PathEscape(a.ID), a, nil)
	if err != nil {
		return err
	}
	if st >= 300 {
		return fmt.Errorf("index doc: status %d", st)
	}
	return nil
}

func (e *Elastic) Bulk(ctx context.Context, items []article.Article) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, a := range items {
		_ = enc.Encode(map[string]any{"index": map[string]any{"_index": indexName, "_id": a.ID}})
		_ = enc.Encode(a)
	}
	var res struct {
		Errors bool `json:"errors"`
	}
	st, err := e.req(ctx, http.MethodPost, "/_bulk", "application/x-ndjson", &buf, &res)
	if err != nil {
		return err
	}
	if st >= 300 || res.Errors {
		return fmt.Errorf("bulk failed: status %d errors=%v", st, res.Errors)
	}
	return nil
}

func (e *Elastic) Refresh(ctx context.Context) error {
	_, err := e.req(ctx, http.MethodPost, "/"+indexName+"/_refresh", "", nil, nil)
	return err
}

func (e *Elastic) isOpen() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return time.Now().Before(e.openUntil)
}

// Circuit breaker sederhana: 5 gagal berturut-turut -> buka 10 detik.
func (e *Elastic) record(ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ok {
		e.fails = 0
		return
	}
	e.fails++
	if e.fails >= 5 {
		e.openUntil = time.Now().Add(10 * time.Second)
		e.fails = 0
	}
}

func buildSearch(p article.ListParams) map[string]any {
	must := map[string]any{"multi_match": map[string]any{
		"query":  p.Query,
		"type":   "most_fields",
		"fields": []string{"title^2", "title.en^2", "body", "body.en"},
	}}
	filter := []any{}
	if p.Author != "" {
		filter = append(filter, map[string]any{"term": map[string]any{"author_name": strings.ToLower(p.Author)}})
	}
	req := map[string]any{
		"size":             p.Limit,
		"track_total_hits": false,
		"query":            map[string]any{"bool": map[string]any{"must": []any{must}, "filter": filter}},
		"sort":             []any{map[string]any{"created_at": "desc"}, map[string]any{"id": "desc"}},
	}
	if p.Cursor != nil {
		req["search_after"] = []any{p.Cursor.CreatedAt.UnixMilli(), p.Cursor.ID}
	}
	return req
}

// BuildSearchForProfile dipakai untuk mengambil plan (profile) dari ES.
func BuildSearchForProfile(p article.ListParams) map[string]any {
	r := buildSearch(p)
	r["profile"] = true
	return r
}

func (e *Elastic) Search(ctx context.Context, p article.ListParams) ([]article.Article, error) {
	if e.isOpen() {
		return nil, article.ErrSearchUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()

	var res struct {
		Hits struct {
			Hits []struct {
				Source article.Article `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	st, err := e.jsonReq(ctx, http.MethodPost, "/"+indexName+"/_search", buildSearch(p), &res)
	if err != nil || st >= 300 {
		e.record(false)
		return nil, article.ErrSearchUnavailable
	}
	e.record(true)

	out := make([]article.Article, 0, len(res.Hits.Hits))
	for _, h := range res.Hits.Hits {
		out = append(out, h.Source)
	}
	return out, nil
}