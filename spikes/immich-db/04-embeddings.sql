-- Spike A, phase 2c — are Immich's CLIP embeddings usable for visual-diversity sampling?
--
-- The feature this enables (docs/selection-model.md): penalise a candidate whose embedding sits
-- close to the last few shown assets, so consecutive slots don't repeat a look even when they come
-- from different albums and different days.
--
-- Read-only. Prints asset ids and distances so the neighbours can be eyeballed in Immich's own UI;
-- no file names or album names.

\echo '### 2c.1 — coverage and index'
SELECT
    (SELECT count(*) FROM smart_search)                                   AS embedded_assets,
    (SELECT count(*) FROM asset WHERE "deletedAt" IS NULL)                AS live_assets;

SELECT indexname, indexdef FROM pg_indexes
WHERE schemaname = 'public' AND tablename IN ('smart_search', 'clip_index');

\echo ''
\echo '### 2c.2 — plan for a nearest-neighbour query (is the vector index actually used?)'
EXPLAIN
SELECT s."assetId", s.embedding <=> (SELECT embedding FROM smart_search LIMIT 1) AS distance
FROM smart_search s
ORDER BY distance
LIMIT 8;

\echo ''
\echo '### 2c.3 — nearest neighbours of one asset (paste ids into Immich to eyeball)'
-- A deterministic pick: the embedded asset with the lowest id, so the run is repeatable.
WITH probe AS (
    SELECT "assetId", embedding
    FROM smart_search
    ORDER BY "assetId"
    LIMIT 1
)
SELECT
    'probe' AS role, p."assetId", 0::float AS distance, a."localDateTime"::date AS taken
FROM probe p JOIN asset a ON a.id = p."assetId"
UNION ALL
SELECT
    'neighbour', s."assetId", (s.embedding <=> p.embedding)::float, a."localDateTime"::date
FROM smart_search s, probe p
JOIN asset a ON true
WHERE a.id = s."assetId" AND s."assetId" <> p."assetId"
ORDER BY distance
LIMIT 9;

\echo ''
\echo '### 2c.4 — distance distribution: does the metric separate anything at all?'
-- If near neighbours and random pairs have indistinguishable distances, the embeddings are useless
-- for diversity scoring and the feature dies here.
WITH probe AS (
    SELECT "assetId", embedding FROM smart_search ORDER BY "assetId" LIMIT 1
), sample AS (
    SELECT s.embedding <=> p.embedding AS d
    FROM smart_search s, probe p
    WHERE s."assetId" <> p."assetId"
    LIMIT 5000
)
SELECT
    round(min(d)::numeric, 4)                                              AS nearest,
    round(percentile_cont(0.05) WITHIN GROUP (ORDER BY d)::numeric, 4)     AS p05,
    round(percentile_cont(0.50) WITHIN GROUP (ORDER BY d)::numeric, 4)     AS median,
    round(percentile_cont(0.95) WITHIN GROUP (ORDER BY d)::numeric, 4)     AS p95,
    round(max(d)::numeric, 4)                                              AS farthest
FROM sample;
