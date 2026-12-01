# articlesvc

A small Go HTTP service for articles. PostgreSQL is the source of truth;
Elasticsearch serves full-text searches. The service uses Go's `net/http` and
`database/sql` without an ORM.

The hybrid read-path decision is documented in
[`docs/adr/0001-hybrid-read-path.md`](docs/adr/0001-hybrid-read-path.md).

## Requirements

- Go version from `go.mod` (currently Go 1.27.4)
- Docker Desktop with Docker Compose
- `psql` client for migrations, seeding, and query plans

The commands below use Windows PowerShell.

## Run locally

Start only the backing services; run the Go API from the host:

```powershell
docker compose up -d postgres es

$env:PG = 'postgres://postgres:postgres@127.0.0.1:5434/articles?sslmode=disable'
$env:DATABASE_URL = $env:PG
$env:ES_URL = 'http://localhost:9200'
```

PostgreSQL is published on host port `5434` because a Windows PostgreSQL
service was already using `5432`. Inside the Compose network, PostgreSQL still
uses port `5432`.

On a fresh PostgreSQL data directory, the mounted
[`migrations/001_init.sql`](migrations/001_init.sql) runs automatically during
container initialization. If the database was initialized before the
migration file was added, apply it once manually, only when the tables do not
already exist:

```powershell
docker compose exec -T --user postgres postgres psql -v ON_ERROR_STOP=1 -d articles -f /docker-entrypoint-initdb.d/001_init.sql
```

The Compose file uses the development password `postgres`. Changing
`POSTGRES_PASSWORD` does not change the password of an already initialized
database. Do not use these development credentials or this unauthenticated
single-node Elasticsearch setup in production.

## Seed and reindex (optional)

The seed script creates 20,001 authors and 1,000,000 generated articles. It
starts with `TRUNCATE`, so it **deletes existing rows** in `outbox`, `articles`,
and `authors`. Use it only with a disposable development database.

```powershell
psql $env:PG -v ON_ERROR_STOP=1 -f .\scripts\seed\seed.sql
psql $env:PG -c 'SELECT count(*) FROM articles;'
```

Generate the PostgreSQL query-plan output:

```powershell
New-Item -ItemType Directory -Force .\docs\query-plans | Out-Null
psql $env:PG -v ON_ERROR_STOP=1 -f .\scripts\seed\plans.sql |
  Out-File .\docs\query-plans\postgres.txt -Encoding utf8
```

Reindex PostgreSQL articles into Elasticsearch:

```powershell
go run ./cmd/reindex
```

The reindex command creates the `articles` index if it is missing, indexes
PostgreSQL records in batches, refreshes the index, and logs its final count.
The saved Elasticsearch profile output is
[`docs/query-plans/es-profile.json`](docs/query-plans/es-profile.json).

## Run the API

Keep the environment variables above set in the same PowerShell session, then:

```powershell
go run ./cmd/api
```

The API listens on `:8080` by default. Keep this terminal open while testing.
There is no route at `/`; use one of the endpoints below.

## API

| Method | Path | Description |
|---|---|---|
| `GET` | `/healthz` | Process liveness; returns `200` |
| `GET` | `/readyz` | Checks the PostgreSQL connection |
| `POST` | `/articles` | Creates an article; returns `201` |
| `PATCH` | `/articles/{id}` | Updates the title and/or body |
| `GET` | `/articles` | Lists articles or searches by keyword |

`GET /articles` accepts:

- `author`: case-insensitive author name. Without `query`, this uses
  PostgreSQL and matches every author ID with that name.
- `query`: keyword query; routes to Elasticsearch. If `author` is also
  supplied, Elasticsearch filters by the normalized author name.
- `limit`: optional page size, from 1 to 100; defaults to 20.
- `cursor`: opaque URL-safe cursor for keyset pagination.

The response contains `items` and, when the returned page is full,
`next_cursor`. A next cursor can still be returned when that page happened
to contain the last records, so the following page may be empty.

Common error statuses: `400` invalid input, `404` article not found,
`422` unknown author, and `503` search unavailable. Search requests have a
500 ms Elasticsearch request timeout; after five consecutive failures, the
circuit breaker opens for 10 seconds.

### Postman examples

Run the API first, then use these requests in Postman:

- `GET http://localhost:8080/readyz`
- `GET http://localhost:8080/articles?author=Budi%20Santoso&limit=5`
- `GET http://localhost:8080/articles?query=banjir%20flood&limit=5`
- `POST http://localhost:8080/articles`, with `Body > raw > JSON`:

```json
{
  "author_id": "a1",
  "title": "Article from Postman",
  "body": "Example article body."
}
```

Use the returned article ID for `PATCH http://localhost:8080/articles/{id}`.
The POST/PATCH requests require the `Content-Type: application/json` header.
The seeded author `a1` is available only after running the seed script.

## Design and implementation

- PostgreSQL is authoritative. Feed and author-only reads use PostgreSQL;
  keyword searches use Elasticsearch.
- PostgreSQL pagination uses keyset ordering on `(created_at, id)` and the
  indexes defined in the migration. It does not use `OFFSET`.
- Author names are not unique. PostgreSQL resolves a name to all matching IDs;
  Elasticsearch stores a normalized `author_name` field for search filters.
- Article title and body have Indonesian and English analyzer subfields.
  English stemming is enabled; Indonesian stemming is not.
- Create and update write the article and an outbox record in one PostgreSQL
  transaction. The background worker retries pending records and indexes
  them asynchronously in Elasticsearch.
- The first PostgreSQL page is cached in-process for 5 seconds and
  simultaneous cache misses are coalesced. Writes invalidate that process's
  cache.
- `created_at` is immutable on update so keyset cursors remain stable.

## Query-plan results

The saved PostgreSQL plans were collected locally with 1,000,000 articles,
20,001 authors, 300,400 syndication articles, and five authors named
`Budi Santoso`.

| Query | PostgreSQL plan observation | Execution time |
|---|---|---:|
| Unfiltered latest articles | `idx_articles_created`; no sort | 3.458 ms |
| Syndication author | `idx_articles_created` with author filter; early stop | 2.054 ms |
| Long-tail author `a1234` | `idx_articles_author_created`; sort 33 matching rows | 0.942 ms |
| Five same-name authors | Bitmap index scan, hash join, top-N sort | 14.603 ms |

These are single-run local observations, not production performance
guarantees. The Elasticsearch profile request returned 20 hits across three
shards and reported `took: 2453` ms with profiling enabled; profiling adds
overhead, so this is not a normal search-latency measurement. See
[`docs/query-plans/postgres.txt`](docs/query-plans/postgres.txt) and
[`docs/query-plans/es-profile.json`](docs/query-plans/es-profile.json).

## Testing

```powershell
go vet ./...
go test ./...
```

The PostgreSQL integration test is skipped unless `TEST_DATABASE_URL` is set.
After the schema is initialized, run it with:

```powershell
$env:TEST_DATABASE_URL = $env:PG
go test ./...
Remove-Item Env:TEST_DATABASE_URL
```

## Runbook

- **API returns 404 at `/`:** there is no root route. Use `/readyz` or
  `/articles`.
- **`/readyz` fails:** check the PostgreSQL container and `DATABASE_URL`.
- **Keyword searches return 503:** check Elasticsearch and the API log. The
  API keeps running if Elasticsearch is unavailable; search requests fail
  until it recovers.
- **Index is missing or needs rebuilding:** run `go run ./cmd/reindex` with
  `DATABASE_URL` and `ES_URL` set. To replace an existing index, delete the
  derived index first, then reindex; deleting it removes current search
  documents until reindex completes.
- **Outbox has pending rows:** inspect the API log for `outbox:` errors and
  check Elasticsearch availability. Pending rows are retried by the worker.

## AI use and review

- The initial Go implementation, requirements, and first versions of the
  migration, seed, and query-plan SQL were written by me without AI. This
  corrects the earlier README attribution of the initial Go code to Claude.
- I ran the local setup, tests, data generation, reindex, and Postman checks
  myself. AI helped troubleshoot some failures; I checked its suggestions
  against command output and changed the approach when they were wrong.
- Claude was used to explore architecture trade-offs and help draft
  documentation. The accepted design is recorded in the ADR above.
- Copilot was used during Windows setup and troubleshooting. Its initial
  Docker diagnosis was incomplete, and its first proposed SQL fix did not
  resolve the seed error.

### Contributions I made without AI

- Defined the service requirements and the benchmark scenarios: a
  PostgreSQL-backed article feed, keyword search, a skewed syndication
  author, duplicate author names, and a 1,000,000-article dataset.
- Wrote the initial Go implementation and the first versions of the database
  migration, seed generator, and query-plan SQL.
- Personally ran the local services, tests, seed, reindex, and API checks;
  the AI-assisted troubleshooting and final SQL correction are credited
  separately above.

### One real AI failure

During Windows setup, I asked Copilot for help starting PostgreSQL and
Elasticsearch, seeding the database, and running the API.

- **Wrong guidance:** The first Docker diagnosis blamed a stopped engine.
  After Docker Desktop showed its engine running, AI recommended repairing or
  reinstalling before checking the CLI path. Later, AI suggested adding
  `GROUP BY g` to fix the seed query; the same PostgreSQL error persisted.
- **Evidence:** `docker.exe` was present in the per-user Docker Desktop
  installation. A Windows `postgres` process already listened on host port
  `5432`, so host connections did not reach the Compose database even after
  changing the container role password. The seed still failed with
  `column "g.g" must appear in the GROUP BY clause` after the first SQL
  change.
- **What worked:** PostgreSQL was published on
  `127.0.0.1:5434:5432`, and the seed subquery was changed to use its own
  `body_words` alias rather than capturing the outer word arrays. Integration
  tests then passed; the seed inserted 1,000,000 articles and Elasticsearch
  reported 1,000,000 indexed documents.
- **Correct API check:** A Postman request to `/` returned 404 because no root
  route exists. `/readyz` checks PostgreSQL readiness; article endpoints use
  `/articles`.

## Known limitations

- Elasticsearch is configured as a single node with security disabled, and
  the Compose PostgreSQL password is a development default. Keep this stack
  local; do not expose it to an untrusted network.
- The cache is process-local, so it is not coherent across multiple API
  instances.
- Search results are eventually consistent with PostgreSQL because indexing
  is asynchronous through the outbox.
- Indonesian analysis uses stopwords and ASCII folding but has no Indonesian
  stemmer.
- No authentication or authorization is implemented.
