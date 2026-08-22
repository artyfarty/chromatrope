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
- **Recent** — the N most recent assets, measured by **capture date** by default. Measuring by when
  Immich learned of an asset is right for a library that grows by phone sync and meaningless for one
  that was bulk-imported: in the reference library every one of its 42 562 photographs shares a
  single import year, so "recently added" returned a slice of import order — which is how a
  photograph from 2016 appeared among "the 200 newest".

Archived, hidden and locked assets never enter any pool: the eligibility filter keeps only Immich's
`timeline` visibility, which in the reference library excludes 425 assets the owner deliberately put
out of sight.

Per-asset **album attribution** must survive into the render plan: it feeds both the on-screen
source label and the album-weighted sampling below.

## Temporal clustering of bursts

Assets within a configurable time gap of each other form a **cluster**, and a cluster occupies a
single slideshow slot — one representative stands in for the burst.

**Two limits besides the gap, both learned from real data.** Chaining on the gap alone is unbounded:
during continuous shooting every frame sits within the gap of the previous one, so a whole session
becomes one cluster. A burst is therefore closed once it has run longer than `burst_max_span` **or**
collected `burst_max_photos` frames.

The count limit is the one that does the work. The album that exposed this holds **158 photos inside
8 minutes**, every one with its own timestamp — a party photographed continuously, not a camera
burst. It fits inside any sane span limit and still swallows an evening into a single slot. Adding
the span cap alone moved the reference library from 5 835 moments to 5 870; adding the count cap
took it to **6 941** (3.15 photos per moment), and bounded the densest source at the cap.

Time cannot tell "ten frames of one scene" from "ten minutes of a party". The criterion that could
is **visual similarity**, and the library's embeddings can supply it — clustering on time and then
splitting where the embedding distance jumps would be the honest version of this. The count cap is
the cheap approximation.

Two further details that were learned the hard way:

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

### The reference library confirms the premise

Per-album size and temporal spread, measured in a single 66 ms query (top of the distribution):

| assets | spread (days) | reads as |
| ---: | ---: | --- |
| 1 378 | 12 | a single trip — the largest album is an **event** |
| 914 | 3 685 | a ten-year **collection** |
| 668 | 2 165 | a collection |
| 643 | 12 | an event |
| 618 | 3 | an event |
| 565 | 8 | an event |
| 334 | 0 | a single day |

The two shapes are cleanly separable and the largest album in the library is an event — precisely the
case that floods a flat pool. The spread signal is therefore a real feature of the data, not a
theory: albums cluster at either "days" or "years", with little in between.

For scale: ~42 k images, 19 868 of them in at least one album across 323 albums, 16 228 portraits.
The whole pool with attribution assembles in 232 ms, so the sampler can afford to reconsider the
entire library rather than working from a cached shortlist.

## How it is implemented

The sampler works on **buckets**: every album is one, and each standalone pool (favourites, rated,
recent) is a virtual one, so "sample across pools" and "sample across albums" are the same
operation. A draw picks a bucket by weight, then a burst inside it uniformly, then a member of that
burst.

The weight of a bucket is

```
weight = moments ^ size_exponent          # moments, not assets — see below
       × (1 − event_damping) if spread ≤ event_spread_days
       × pool_weight[kind]
```

Three deliberate choices are buried in that line:

- **Weighting counts moments, not assets.** Clustering has already collapsed bursts, so a 200-frame
  afternoon that produced 20 distinct moments competes as a 20, not a 200. This makes clustering do
  double duty: it saves slots *and* it corrects the sampling weight, which is why the explicit event
  damping can be gentle rather than aggressive.
- **The exponent compresses what is left.** At `0.5`, a bucket ten times larger draws about three
  times as often instead of ten times. Proportional sampling (`1.0`) is exactly the failure mode
  this model exists to prevent; equal weighting (`0`) is the opposite failure, where a five-photo
  album interrupts as often as a decade-long collection.
- **The representative is drawn per slot**, never stored — so the same burst shows a different frame
  next time it comes up.

Repeat avoidance is rejection sampling against a window of recently used bursts, bounded to a dozen
attempts: on a small library every candidate may legitimately be recent, and the slideshow must
still produce a slot.

Measured on the reference library (~21.8 k assets in 326 buckets): burst clustering collapses them
into **5 835 distinct moments**, and with the defaults above no bucket exceeds **2.6 %** of the
draw — including the largest album in the library, a 1 378-photo trip, which lands at 1.5 % because
it reads as an event. A 24-slot draw produced 23 distinct sources spanning 2007 to 2026.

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

**Measured, and affordable.** 45 012 of 45 639 live assets carry a CLIP embedding (98.6 %), indexed
by vchord (`clip_index`, cosine). A nearest-neighbour query costs **432 ms cold and 7.5 ms warm**, so
diversity scoring per slot is free in practice.

The metric separates: for a probe asset, its nearest neighbours sit at cosine distance **0.047–0.067**
while the population median is **0.449** (p05 0.295, p95 0.566). More telling than the numbers — the
near neighbours were taken in 2020, 2021, 2022, 2023 and 2025. **Temporal clustering could never have
caught them**, because visual near-duplicates in a photo library are spread across years, not
seconds. That is the gap this axis fills, and it is the argument for scoring on visual distance in
addition to time rather than instead of it.

## History and dedup

The brain owns playback history, so:

- an asset shown recently is penalised rather than merely excluded, and the window is configurable;
- **history is shared across devices** — two TVs in one home should not show the same photo minutes
  apart;
- the TV reports what it actually displayed (a slot may be skipped by the user), so history reflects
  reality rather than intent.

## Who is in the photograph

Somebody photographed two thousand times and somebody photographed forty are not equally likely to
come up, and left alone the wall becomes a portrait of whoever holds the camera least. On the
reference library: 2341 faces for the most-photographed person against 370 for the twelfth.

Two knobs, the same pair the albums have — arithmetic underneath, a person overruling it on top:

- **`face_balance`** (0…1) is inverse frequency with an exponent. 0 leaves the draw alone; 1 makes
  appearances fully inverse to how common somebody is.
- **`face_weights`** is a multiplier per Immich person id, where **0 means never**. A ban being the
  bottom of a scale rather than a separate list means there is one mechanism to understand and one
  place to look — the console's Faces tab, or the action menu on the frame.

### Three decisions worth keeping

**The median participant sets the scale, and the top of it is a clamp.** Against the most-favoured,
one participant with a handful of photographs sets the scale for everybody: a single rare face, or a
library with two landscapes in it, compresses the entire cast into near-invisibility. So anybody at
or below the typical count is certain and only those above it are damped — which has to be a clamp,
because rejection sampling has no way to say "more often than always".

**The least damped person in a photograph decides.** The alternative — the most damped, or the
product of all of them — punishes a group photograph for containing somebody common, when a group
photograph is exactly how a rare face gets its airtime.

**"No one" is a participant, not an exception.** Photographs with nobody recognised in them are
counted and weighted like anybody else's, with a card of their own on the Faces tab and a multiplier
that can be turned to zero. On the reference pool they are 3815 of 5296 assets — 66 % — and a rule
that evens out the people while leaving the largest group of all untouched is not evening anything
out.

This took two attempts. The first left landscapes at certainty, which does not rebalance the people
at all: rejection sampling can only ever *reduce* a candidate's chances, so damping the common faces
simply emptied the wall of faces. Across 300 slots that took photographs-of-people from 73 to 31
while leaving the same eight faces in them — the wrong result twice over. The second pinned
landscapes to the average of the people, which holds the ratio exactly and is a defensible policy,
but answers a question nobody asked: the point was never people versus landscapes, it is that five
hundred sessions with one person should not mean that person owns the wall.

Measured across 300 slots with the current arithmetic:

| `face_balance` | slots with people | distinct people | top person's share |
| ---: | ---: | ---: | ---: |
| 0 | 68 | 10 | 23.3 % |
| 0.4 | 76 | 15 | 24.4 % |
| 0.8 | 71 | 16 | 20.7 % |

### Applied as rejection sampling, not as a bucket weight

A person appears across every album, and a bucket weight is about the album. Folding a per-asset
opinion into the bucket weights would quietly change how often each *source* comes up, which is a
different setting with a different owner. So it joins the history and similarity vetoes: drawn,
weighed, and put back with a reason — `AssetWeight` in the sampler's options.

Faces are counted **over the pool**, not the whole library. The number that matters is how often
somebody would come up on the wall, and a person filling an album nobody selected does not come up
at all. Which is why the count in the console (404 for the most common) is far below the library
figure (2341): most of those photographs are in albums that are not selected.

## Two kinds of veto

The sampler draws, weighs the candidate, and redraws when it is objectionable — twelve times, because
on a small library every candidate may legitimately be objectionable and the show must go on. What
happens when those twelve run out is the interesting part, and it was wrong.

It took the last candidate it had drawn, whatever it was. With 3610 of 5402 assets inside the history
window, nine draws in ten came back vetoed, twelve attempts ran out on **25 to 31 slots of 40**, and
what got forced through included photographs already in the same batch. Seed 3 had the same asset at
slots 28 and 35 — visible in the player, invisible in the console's card grid, which draws only the
first photograph of each slot.

So vetoes are now of two kinds:

| | | overruled when nothing better turns up |
| --- | --- | --- |
| **soft** | shown recently · looks like something shown recently · damped because that face comes up often | yes — showing something from last week is the mildest possible failure |
| **hard** | already in this batch · thrown out from the sofa · a banned face · that moment already used | never — the same photograph twice in one sitting is far more visible than a repeat from yesterday |

Twelve forbidden draws in a row end the batch rather than lying about it. And the exhaustion path
takes the *first merely discouraged* candidate rather than the last one drawn, which is a better
photograph by construction.
