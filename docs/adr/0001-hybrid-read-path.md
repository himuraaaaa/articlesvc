# ADR 0001: Hybrid read path (PostgreSQL + Elasticsearch)

Status: Accepted

## Context
- ~50M articles, +200k/day. One syndication author owns ~30%.
- Reads outnumber writes ~100:1 and are bursty (breaking news).
- Author names are not unique; content mixes Indonesian and English.
- Articles can be edited; `created_at` never changes.

## Decision
- PostgreSQL is the source of truth.
- Elasticsearch is a derived, rebuildable search index.
- Routing for `GET /articles`:

| Parameters            | Served by     |
|-----------------------|---------------|
| none                  | PostgreSQL    |
| `author`              | PostgreSQL    |
| `query`               | Elasticsearch |
| `query` + `author`    | Elasticsearch |

- Pagination: keyset on `(created_at, id)`, opaque base64 cursor. No OFFSET.
- Author names are not unique: `author` matches ALL author ids whose
  lowercased name equals the lowercased input (no `LIMIT 1`). Elasticsearch
  stores a denormalized `author_name` keyword (lowercase normalizer) so both
  paths behave the same.
- Mixed language: no language column. Title/body are indexed with two
  analyzers (Indonesian stopwords, English stopwords + stemmer) as multi-fields
  and queried with `multi_match`. Limitation: no Indonesian stemming.
- Edits: update PostgreSQL and insert an `outbox` row in the same transaction;
  a worker reindexes the document into Elasticsearch.

## Alternatives considered
- Everything through Elasticsearch: simpler code, but one failure takes down
  all reads, reads are eventually consistent, and renaming an author means
  reindexing millions of documents.
- PostgreSQL full-text only (`simple` config): fewer moving parts, but weak
  language handling at this scale.

## Consequences
- Good: feed and author pages survive an Elasticsearch outage; read-your-write
  on lists; cheap author rename.
- Bad: two code paths that must return the same shape and ordering (covered
  by contract tests); search results lag behind lists by the sync delay.