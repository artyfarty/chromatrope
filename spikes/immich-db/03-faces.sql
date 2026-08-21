-- Spike A, phase 2b — face data for the whole library in one query.
--
-- The API path costs one request per portrait (measured at roughly 13 minutes for a few thousand
-- assets in the predecessor project), which is why face bias was deferred there. This asks what the
-- same data costs as a join.
--
-- Read-only. Prints counts, timings and coordinate-frame statistics — no identities, no names.

\echo '### 2b.1 — face coverage, and specifically for portraits'
SELECT
    count(DISTINCT f."assetId")                                      AS assets_with_faces,
    count(*)                                                         AS faces_total,
    count(DISTINCT f."assetId") FILTER (WHERE a.height > a.width)    AS portraits_with_faces,
    (SELECT count(*) FROM asset
      WHERE height > width AND "deletedAt" IS NULL AND type = 'IMAGE') AS portraits_total
FROM asset_face f
JOIN asset a ON a.id = f."assetId"
WHERE f."deletedAt" IS NULL AND f."isVisible";

\echo ''
\echo '### 2b.2 — every portrait face box, in one query'
EXPLAIN (ANALYZE, BUFFERS, TIMING)
SELECT
    f."assetId",
    f."boundingBoxX1", f."boundingBoxY1", f."boundingBoxX2", f."boundingBoxY2",
    f."imageWidth", f."imageHeight",
    a.width, a.height
FROM asset_face f
JOIN asset a ON a.id = f."assetId"
WHERE f."deletedAt" IS NULL
  AND f."isVisible"
  AND a."deletedAt" IS NULL
  AND a.height > a.width;

\echo ''
\echo '### 2b.3 — the coordinate-frame trap, quantified'
-- docs/portrait-rendering.md: boxes live in the frame of the downscaled ML preview, NOT the
-- original. If that is true here, face.imageWidth/Height should differ from asset.width/height for
-- most rows, and the ML frame should be capped on its long side.
SELECT
    count(*)                                                              AS faces,
    count(*) FILTER (WHERE f."imageWidth" = a.width
                       AND f."imageHeight" = a.height)                    AS same_frame_as_asset,
    count(*) FILTER (WHERE f."imageWidth" <> a.width
                        OR f."imageHeight" <> a.height)                   AS different_frame,
    max(greatest(f."imageWidth", f."imageHeight"))                        AS ml_frame_long_side_max,
    min(greatest(f."imageWidth", f."imageHeight"))                        AS ml_frame_long_side_min
FROM asset_face f
JOIN asset a ON a.id = f."assetId"
WHERE f."deletedAt" IS NULL AND f."isVisible" AND a.width IS NOT NULL;

\echo ''
\echo '### 2b.4 — orientation sanity: how many assets disagree with their EXIF orientation'
-- The known defect (docs/portrait-rendering.md): some shot-in-portrait photos carry landscape pixel
-- dimensions. EXIF orientation values 5..8 mean the stored pixels are rotated 90 degrees, so for
-- those the stored width/height should be the transpose of the displayed shape.
SELECT
    e."orientation",
    count(*)                                              AS assets,
    count(*) FILTER (WHERE a.width > a.height)            AS stored_landscape,
    count(*) FILTER (WHERE a.height > a.width)            AS stored_portrait
FROM asset a
JOIN asset_exif e ON e."assetId" = a.id
WHERE a."deletedAt" IS NULL AND a.type = 'IMAGE'
GROUP BY e."orientation"
ORDER BY assets DESC;
