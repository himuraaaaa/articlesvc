CREATE TABLE authors (
  id   text PRIMARY KEY,
  name text NOT NULL
);
CREATE INDEX idx_authors_name ON authors (lower(name));

CREATE TABLE articles (
  id         text PRIMARY KEY,
  author_id  text NOT NULL REFERENCES authors(id),
  title      text NOT NULL,
  body       text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_articles_created        ON articles (created_at DESC, id DESC);
CREATE INDEX idx_articles_author_created ON articles (author_id, created_at DESC, id DESC);

-- outbox: sinkronisasi ke Elasticsearch
CREATE TABLE outbox (
  id           bigserial PRIMARY KEY,
  article_id   text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  processed_at timestamptz
);
CREATE INDEX idx_outbox_pending ON outbox (id) WHERE processed_at IS NULL;