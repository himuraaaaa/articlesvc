\echo '--- machine/row counts'
SELECT count(*) AS articles FROM articles;
SELECT count(*) AS syndicate FROM articles WHERE author_id = 'syndicate';
SELECT count(*) AS budi_authors FROM authors WHERE lower(name) = 'budi santoso';

\echo '--- 1. unfiltered'
EXPLAIN (ANALYZE, BUFFERS)
SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id
ORDER BY a.created_at DESC, a.id DESC LIMIT 20;

\echo '--- 2. author besar'
EXPLAIN (ANALYZE, BUFFERS)
SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id
WHERE a.author_id = ANY(ARRAY['syndicate'])
ORDER BY a.created_at DESC, a.id DESC LIMIT 20;

\echo '--- 3. author long-tail'
EXPLAIN (ANALYZE, BUFFERS)
SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id
WHERE a.author_id = ANY(ARRAY['a1234'])
ORDER BY a.created_at DESC, a.id DESC LIMIT 20;

\echo '--- 3b. nama kembar (5 id)'
EXPLAIN (ANALYZE, BUFFERS)
SELECT a.id, a.author_id, au.name, a.title, a.body, a.created_at
FROM articles a JOIN authors au ON au.id = a.author_id
WHERE a.author_id = ANY(ARRAY['a1','a2','a3','a4','a5'])
ORDER BY a.created_at DESC, a.id DESC LIMIT 20;