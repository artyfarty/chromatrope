-- Spike A, phase 2a — can the brain assemble a playback pool in one query, with attribution?
--
-- The API path needs one paginated request per album (because search/metadata never says which
-- album an asset came from) plus separate calls for EXIF. This asks whether a single join replaces
-- all of it, and what it costs on a real library.
--
-- Read-only. Prints shapes, counts and timings — never file names or album names.

\echo '### 2a.1 — candidate universe (what survives the playable filter)'
SELECT
    count(*) FILTER (WHERE a.type = 'IMAGE')                        AS images,
    count(*) FILTER (WHERE a.type = 'VIDEO')                        AS videos,
    count(*) FILTER (WHERE a.height > a.width)                      AS portraits,
    count(*) FILTER (WHERE a."thumbhash" IS NOT NULL)               AS with_thumbhash,
    count(*)                                                        AS total
FROM asset a
WHERE a."deletedAt" IS NULL
  AND a.visibility = 'timeline'
  AND a."isOffline" = false;

\echo ''
\echo '### 2a.2 — full album pool, attribution included, in ONE query'
-- This is the shape the brain would actually run: every asset that belongs to at least one album,
-- carrying its album ids, capture time, dimensions and display metadata.
EXPLAIN (ANALYZE, BUFFERS, TIMING)
SELECT
    a.id,
    a.type,
    a."localDateTime",
    a.width,
    a.height,
    a."isFavorite",
    a."thumbhash",
    e."orientation",
    e.rating,
    e.city,
    e.country,
    e."dateTimeOriginal",
    array_agg(aa."albumId") AS album_ids
FROM asset a
JOIN album_asset aa ON aa."assetId" = a.id
LEFT JOIN asset_exif e ON e."assetId" = a.id
WHERE a."deletedAt" IS NULL
  AND a.visibility = 'timeline'
  AND a."isOffline" = false
  AND a.type = 'IMAGE'
GROUP BY a.id, e."assetId";

\echo ''
\echo '### 2a.3 — same query, counted (the number the brain would hold in memory)'
SELECT count(*) AS pool_rows FROM (
    SELECT a.id
    FROM asset a
    JOIN album_asset aa ON aa."assetId" = a.id
    WHERE a."deletedAt" IS NULL
      AND a.visibility = 'timeline'
      AND a."isOffline" = false
      AND a.type = 'IMAGE'
    GROUP BY a.id
) t;

\echo ''
\echo '### 2a.4 — album shape: size and temporal spread per album'
-- Exactly the input the spread-weighted sampler needs (see docs/selection-model.md): one row per
-- album with its asset count and how tightly its assets cluster in time. Album names are NOT
-- selected — only ids and derived numbers.
SELECT
    aa."albumId",
    count(*)                                                             AS assets,
    (max(a."localDateTime")::date - min(a."localDateTime")::date)        AS spread_days
FROM album_asset aa
JOIN asset a ON a.id = aa."assetId"
WHERE a."deletedAt" IS NULL AND a.type = 'IMAGE'
GROUP BY aa."albumId"
ORDER BY assets DESC
LIMIT 15;

\echo ''
\echo '### 2a.5 — other pools: favourites, rated, recent'
SELECT
    (SELECT count(*) FROM asset WHERE "isFavorite" AND "deletedAt" IS NULL)              AS favorites,
    (SELECT count(*) FROM asset_exif WHERE rating > 0)                                   AS rated,
    (SELECT count(*) FROM asset_exif WHERE rating >= 4)                                  AS rated_4plus;

\echo ''
\echo '### 2a.6 — media files on disk (could bypass the API for bytes entirely)'
SELECT type, count(*) AS files
FROM asset_file
GROUP BY type
ORDER BY files DESC;
