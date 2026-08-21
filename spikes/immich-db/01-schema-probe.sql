-- Spike A, phase 1 — what does Immich 3.x actually expose?
--
-- Read-only introspection. Produces the raw material for the schema-mapping package and for the
-- startup schema guard (see docs/immich-integration.md). Deliberately prints no user content:
-- table and column names only, plus counts — so its output is safe to paste around.

\echo '### server & extensions'
SELECT current_database() AS db, version() AS server;
SELECT extname, extversion FROM pg_extension ORDER BY extname;

\echo ''
\echo '### tables by size (top 40) — where the data actually is'
SELECT
    c.relname                                        AS table_name,
    pg_size_pretty(pg_total_relation_size(c.oid))    AS total_size,
    c.reltuples::bigint                              AS approx_rows
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind = 'r' AND n.nspname = 'public'
ORDER BY pg_total_relation_size(c.oid) DESC
LIMIT 40;

\echo ''
\echo '### columns of the tables the selection model needs'
-- Names are matched loosely on purpose: v2 -> v3 renamed things, and this probe is what tells us
-- the current truth rather than assuming either generation's naming.
SELECT
    table_name,
    ordinal_position AS pos,
    column_name,
    data_type,
    is_nullable
FROM information_schema.columns
WHERE table_schema = 'public'
  AND (
        table_name ILIKE '%asset%'
     OR table_name ILIKE '%album%'
     OR table_name ILIKE '%exif%'
     OR table_name ILIKE '%face%'
     OR table_name ILIKE '%person%'
     OR table_name ILIKE '%embedding%'
     OR table_name ILIKE '%smart%'
     OR table_name ILIKE '%search%'
  )
ORDER BY table_name, ordinal_position;

\echo ''
\echo '### vector columns — the embeddings we want for diversity sampling'
SELECT
    c.relname AS table_name,
    a.attname AS column_name,
    format_type(a.atttypid, a.atttypmod) AS type
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND a.attnum > 0
  AND NOT a.attisdropped
  AND format_type(a.atttypid, a.atttypmod) ILIKE '%vector%'
ORDER BY c.relname, a.attname;

\echo ''
\echo '### indexes on those tables — what we can lean on for pool assembly'
SELECT tablename, indexname, indexdef
FROM pg_indexes
WHERE schemaname = 'public'
  AND (
        tablename ILIKE '%asset%'
     OR tablename ILIKE '%album%'
     OR tablename ILIKE '%face%'
     OR tablename ILIKE '%embedding%'
     OR tablename ILIKE '%smart%'
  )
ORDER BY tablename, indexname;

\echo ''
\echo '### shape of the library (counts only, no content)'
SELECT
    (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
      WHERE n.nspname = 'public' AND c.relkind = 'r') AS public_tables;
