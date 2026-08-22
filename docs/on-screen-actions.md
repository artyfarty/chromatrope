# Acting from the sofa

What a remote control can do beyond moving through photographs, and where each of those things is
kept. The widgets have [their own document](widgets.md); this is about the photograph itself.

## The pad, in one place

| Key | Slideshow | Widgets (after ↑) | Menu (after OK) | Filmstrip (after ↓) |
| --- | --- | --- | --- | --- |
| ↑ | hand the pad to the widgets | previous tile | previous item | close |
| ↓ | open the filmstrip | next tile | next item | close |
| ← → | previous / next photograph | that widget's `arrows` action | — (choose a face, in the selector) | along the source |
| OK | open the menu | on / off | choose | close |
| Back | leave the screensaver | done | close | close |

Every way out of the filmstrip closes it, including the key that opened it: it is a control somebody
opened to look at something, and there is nothing in it to confirm or cancel.

Every mode ends by itself after twelve seconds of nothing. Nobody presses Back on a photo frame.

## The menu

The centre key used to pause. Pausing is a thing a slideshow does; it is not a thing anybody picks up
a remote to ask for. What somebody sitting in front of a photograph actually wants is to say what
they think of it — so OK opens a short menu, and pausing is an item in it.

**Pressing the same verdict again takes it back.** A remote has no other way to undo, and a dislike
that cannot be undone is a dislike people are careful about pressing, which is the opposite of what
it is for.

### Like

Remembered, and nothing else for now. Somebody marking the photographs they are pleased to see is
building a signal worth having before there is anything to spend it on — and gathering it late means
gathering it from scratch.

### Never this face

Offered only when Immich has clustered somebody in the photograph — an unrecognised face is a
rectangle with nobody behind it, and there is nothing to ban.

Choosing which one needs a selector, because a photograph usually has more than one person in it and
"which of them" cannot be a list item. Each person is ringed **where they actually are in the
picture**, biggest first, because the person a photograph is *of* is the one to reach for and because
choosing should be looking rather than matching names to faces. On a pair of portraits the rings
span both halves.

It writes a zero into the same `face_weights` map the console's Faces tab edits — one place the
answer lives, and a ban from either end is the same zero. See
[selection-model.md](selection-model.md) for what the number does.

### Never again

The photograph leaves the pool **immediately**, on every screen: the brain reads the set on each
plan rather than filtering it into the library snapshot, and publishes a `selection` event so the
batches already in hand are re-drawn. A photograph thrown out here that comes round on the other
television twenty minutes later makes the verdict look like it did nothing.

The frame also moves on at once. Congratulating yourself while the offending picture is still on the
wall is a poor look.

## Where verdicts live, and why not in Immich

In the brain's own database, keyed by asset, one row per photograph rather than one per opinion — a
verdict is a current state, and pressing dislike twice is the same sentence said twice.

Not written back to Immich as a rating, a tag or an album. Immich's database is read-only to us,
always. And the two judgements are different: *"not on the wall, thank you"* is not *"delete this"*,
and conflating them would make the frame's dislike button quietly destructive.

The console's **Kept & binned** tab lists both, each linking through to Immich — because the useful
next step for a binned photograph is almost always something only Immich can do: archive it, delete
it, fix its date. That link needs to know where *a browser* reaches Immich, which is not necessarily
where the brain does: a sidecar talks to the database and the disk and may never have been told a URL
at all. So it is a field on that tab.

A verdict on an asset that has since left the pool still lists, marked as such. Somebody wanting to
find and clear one is exactly the person who cannot find it any other way.

## The filmstrip

Down opens a rail of the photographs either side of this one **within the source it came from** — the
album, or the pool that qualified it — in the order they happened. Left and right walk it.

It browses the source, not the plan. The plan is a curated sequence drawn from everywhere; this is
the afternoon the photograph came from, and a viewer who stops on one and wants the rest of that
afternoon is asking about the album. It is also the only place the burst frames that clustering
collapsed into a single slot can be seen at all.

### It is a control, not a view

The strip slides up from the bottom and the photograph carries on exactly as it was — same crop,
same pan, mid-stride. Opening and closing must not repaint it, which meant separating a slot's
*clock* from a slot's *drawing*: opening stops the clock, stepping renders only frames that are not
already on the wall, and closing hands the clock back without touching the canvas.

The one departure from how the rest of the interface behaves is that **the slideshow stops** while
it is open. Elsewhere it deliberately keeps running — a thermostat adjustment should not feel like
interrupting the photographs — but here the photograph on screen *is* what the pad is moving.

Photographs are shown filled and panned, as everywhere else. Browsing is not a different way of
looking at a photograph, it is looking at the photographs in a different order.

**Closing keeps what you stopped on.** That photograph becomes the slot the slideshow is showing: a
full dwell of its own, and then the slot that was coming anyway. It is spliced into the plan rather
than shown outside it, so the dwell timer, the prefetch and the action menu need no notion of a
photograph that is on screen without being in the plan — which is why each strip frame carries what
a slot carries: place, date, faces, and any verdict already recorded. It is reported as shown, too,
because history records what was displayed rather than what was planned.

Closing without having moved simply gives the original photograph its clock back.

The window is centred on the current photograph and clamped at the ends rather than wrapped: an album
has a first and a last picture, and pretending it is a ring would hide that.
