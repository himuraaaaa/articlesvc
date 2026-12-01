TRUNCATE outbox, articles, authors CASCADE;

INSERT INTO authors (id, name)
SELECT 'a' || g, 'Penulis ' || g FROM generate_series(1, 20000) g;
INSERT INTO authors VALUES ('syndicate', 'Berita Syndikasi');
UPDATE authors SET name = 'Budi Santoso' WHERE id IN ('a1','a2','a3','a4','a5');

WITH w AS (SELECT
  ARRAY['banjir','jakarta','ekonomi','pemerintah','harga','sekolah','kesehatan','teknologi','pemilu','energi'] AS idw,
  ARRAY['flood','economy','government','price','school','health','technology','election','energy','market'] AS enw)
INSERT INTO articles (id, author_id, title, body, created_at)
SELECT
  md5(g::text),
  CASE WHEN random() < 0.3 THEN 'syndicate'
       ELSE 'a' || (1 + floor(random() * 20000))::int END,
  idw[1 + floor(random()*10)::int] || ' ' || enw[1 + floor(random()*10)::int] || ' ' || idw[1 + floor(random()*10)::int],
  (SELECT string_agg(CASE WHEN random() < 0.5 THEN body_words.idw[1 + floor(random()*10)::int]
                         ELSE body_words.enw[1 + floor(random()*10)::int] END, ' ')
  FROM generate_series(1, 40) k CROSS JOIN w AS body_words
  WHERE g IS NOT NULL),
  now() - random() * interval '365 days'
FROM generate_series(1, 1000000) g, w;

ANALYZE;