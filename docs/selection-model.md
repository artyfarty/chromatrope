# Selection model — what appears in the next slot

The "value system" of the slideshow, carried over from the predecessor AerialViews fork where it was
developed and tuned against a real library. This doc is the specification; the transport it reads
through is described in [immich-integration.md](immich-integration.md).

## The two failure modes it exists to fix

Naïve behaviour — pick albums, flatten to one pool, randomise — fails in two ways that are obvious on
a TV within ten minutes:

1. **A large album dominates.** Sampling uniformly from a flat pool gives a 500-photo collection a
   hundred times the airtime of a 5-photo event, so small albums effectively never appear.
2. **Bursts eat consecutive slots.** Photos taken seconds apart are near-duplicates; showing six of
   them in a row wastes six slots on one scene.

The reference bar is the built-in Google TV screensaver, which spreads across albums noticeably
better than the naïve approach.

## Source pools

The playback pool is assembled from independently-configured sources, and the sampler works *across*
them rather than concatenating them:

- **Selected albums** — a set of album ids chosen in config.
- **Favorites** — up to N favourited assets.
- **Rated** — assets at configured star ratings.
- **Random** — N random assets.
- **Recent** — the N most recently added assets.

Per-asset **album attribution** must survive into the render plan: it feeds both the on-screen
source label and the album-weighted sampling below.

## Temporal clustering of bursts

Assets within a configurable time gap of each other form a **cluster**, and a cluster occupies a
single slideshow slot — one representative stands in for the burst.

Two details that were learned the hard way:

- **Pick the representative at render time, not at fetch time.** Choosing once when the pool is built
  makes the same photo represent that burst forever; re-randomising among cluster members each time
  the slot comes up keeps the library feeling larger.
- **An exempt pattern is required.** Albums whose names match a user-supplied regex bypass clustering
  entirely — the case is bulk-digitised material (film scans and similar) whose capture timestamps
  are all identical or all wrong, which clustering would otherwise collapse into a single slot. The
  committed default for that pattern must be **empty**; any real pattern belongs in the user's config
  only.

## Spread-weighted album sampling

Sample an **album first, then a photo within it** — this alone fixes failure mode 1 — and then damp
the weight of albums whose assets are tightly clustered in time.

The intuition: a tight date spread means a single event ("one afternoon, 200 frames"), while a wide
spread means a curated collection ("everything from that country, 200 frames"). Events should not get
the same airtime per photo as collections, but they must not be starved either.

These two mechanisms are **in deliberate tension** — variety across events versus not starving large
collections — and the tuning between them is the actual product decision. Keep both knobs exposed
rather than baking in one balance.

## Things the database makes possible that the API did not

Immich stores CLIP embeddings for its smart search. With the brain co-located (see
[adr/0002](adr/0002-brain-placement.md)) these become available to the sampler, which opens:

- **visual-diversity sampling** — penalise a candidate whose embedding is close to the last few shown
  assets, so consecutive slots don't repeat a look (three sunsets in a row) even when they come from
  different albums and different days;
- **similarity sequencing** — the opposite move, deliberately walking a short chain of related images
  when a "themed run" is wanted;
- **semantic pools** — "photos of the sea" without anyone curating an album.

Treat these as extensions of the sampler's scoring, not as a separate mode: the sampler should end up
scoring candidates on several axes (pool weight, temporal spread, recency of display, visual
distance) rather than accumulating parallel special cases.

## History and dedup

The brain owns playback history, so:

- an asset shown recently is penalised rather than merely excluded, and the window is configurable;
- **history is shared across devices** — two TVs in one home should not show the same photo minutes
  apart;
- the TV reports what it actually displayed (a slot may be skipped by the user), so history reflects
  reality rather than intent.
