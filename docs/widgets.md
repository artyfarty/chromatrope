# Widgets

What appears over the photograph, where the values come from, and how a remote control acts on them.

## The layout: corners hold columns

A widget names a corner, and a corner holds as many widgets as somebody puts there, stacked in the
order they were arranged. This was one-per-corner at first and that was simply wrong: three radiators
are three tiles, and making a person choose which one a corner may show is a shortage rather than a
layout decision.

Stacks grow *away* from their corner — downward from the top two, upward from the bottom two — so the
first widget in a corner stays nearest the corner either way. A stack tall enough to overflow wraps
into a second column inside the same quarter of the screen rather than walking off the picture.

### The edge margin is one number in one unit

Corner offsets of `3.5vw` and `3.5vh` look like the same margin written twice and are not: on a 16:9
screen that is 67 px at the sides against 38 px at the top. Nobody notices in a browser window;
across a room, on a television, the clock reads as jammed against the top edge while the caption sits
comfortably in from the side.

So the whole overlay layer is inset once, by `edge_margin` per cent of the screen **width**, on all
four sides. It is a setting because it is also the escape hatch for a screen that crops its own
edges: dial it until the clock sits where it should.

It is a *frame* setting, so it is shared by every screen. A second television with different
behaviour at the edges would be the point at which this has to become per-device.

**The drift eats into it.** Burn-in protection moves the whole overlay layer by up to
`drift_amplitude` in each direction, so the margin a viewer actually sees swings between
`edge_margin ± drift_amplitude`. At the defaults that is 48 px ± 24 px on a 1080p screen: half the
margin, and enough that a photograph caught at one end of the path looks like a layout mistake. If
the corners look uneven over time rather than at a glance, this is why — raise the margin or lower
the amplitude.

Measured on the reference Shield with the drift disabled, `edge_margin: 2.5` puts the caption's ink
50 px from the left and the clock's 53 px from the right, against an intended 48 px; the remainder is
glyph side-bearing. The viewport itself reports 960×540 CSS at dpr 2 — exactly the panel — so
nothing is being cropped and the stylesheet is the only thing deciding where the overlays sit.

## Widget types

| Type | Shows | Interactive |
| --- | --- | --- |
| `caption` | where the photograph came from, when and where it was taken | no |
| `clock`, `date` | the obvious, in 12- or 24-hour and short or long form | no |
| `climate` | a thermostat tile: name, current temperature, setpoint, what it is doing | yes |
| `light` | a light tile: name, brightness, on or off, tinted by its own colour | yes |
| `entity` | any other Home Assistant entity, as a plain value and label | no |
| `panel` | a Grafana panel image (not yet implemented) | no |

`climate` and `light` are **tiles**: a fixed 2:1 rectangle whose contents are all fractions of its own
width, so `scale` moves the whole thing rather than magnifying a small one.

Whether a tile has a backdrop at all is `tile_background`, from 0 to 1. There is no correct answer —
text alone reads beautifully over a dark sky and disappears over a bright one, while a panel is
legible everywhere and is one more thing between the viewer and the picture — so it is a number
somebody turns while watching the wall. At 0 the panel, its border and its blur all go: a border
around nothing is still a rectangle drawn over the photograph.

## The value system

Taken from the Stream Deck plugin that came before this, because the question is the same one: what
is worth knowing about a thermostat from across a room.

**What the unit is doing is the interesting fact.** `hvac_action` — heating, cooling, idle, off —
drives the marker, not `hvac_mode`. A radiator that has reached its setpoint and a radiator that is
switched off look identical on a wall, and must not look identical here. The dot pulses only while
something is actually running.

**Plenty of integrations never report `hvac_action`.** When it is missing it is derived from the
mode: an `off` unit must not look like it is heating, and a `heat` unit that simply does not report
actions must not look dead. The derivation is a lie in the "right now" sense and a useful one.

**Numbers are snapped to the entity's own step.** `target_temp_step` decides what a press moves the
setpoint by, and quantising also keeps `25.700000000000003` off the wall.

**Unavailable says so.** A stale number presented as current is worse than an em dash.

## Reading: polling, not the websocket bus

The brain polls the REST API for the entities that are currently on a frame — six, not six hundred —
every `poll_interval` (5 s by default).

The websocket bus would be the obvious choice and is the wrong one at this size. Its advantages are
theoretical here while its costs are not: an auth handshake, an application-level ping because a
dead socket reports itself as open, and subscription state to rebuild on every reconnect. Polling has
one failure mode, it is "the value is a few seconds old", and it is visible on screen rather than
silent.

The point at which that stops being true: sub-second feedback, or a watched set past a few dozen
entities.

Screens are pushed the values over the existing event stream rather than polling the brain in turn —
see [brain-api.md](brain-api.md).

## Acting: the interactive mode

**Up on the remote hands the pad to the widgets. Back, or twelve seconds of nothing, hands it back.**
The slideshow never stops: pausing it would make adjusting a thermostat feel like interrupting the
photographs, and this is a photo frame first.

While the widgets have the pad:

| Key | Does |
| --- | --- |
| ↑ ↓ | move between tiles, in reading order across the corners |
| ← → | move the value the tile is about — setpoint, brightness |
| OK | on / off |
| Back | done |

Two axes, no second mode to be in. The alternative — a *focus* mode to navigate and an *engage* mode
to adjust, so that left and right can do both jobs — is one more state for somebody holding a remote
to be lost in, for the sake of a navigation direction nobody needs across four corners.

A key map appears at the bottom of the screen while the mode is on. A mode nobody can see the rules
of is a mode people press Back out of.

### Optimism, and why it expires

A press updates the tile immediately and sends nothing. Presses accumulate; one service call goes out
450 ms after the hand stops moving. Holding a direction otherwise fires a call per press and the
display spends the next few seconds fighting each echo on the way back.

The optimistic value expires on a clock — five seconds — rather than when the brain agrees. If the
command failed, the tile snaps back to the truth, which is honest; waiting for an agreement that
never comes would leave a wrong number on the wall indefinitely.

### What the shell has to know

Back means two different things: *stop adjusting the thermostat* while the page has the pad, and
*wake the television up* otherwise. Only the page knows which, and `evaluateJavascript` answers
asynchronously while `dispatchKeyEvent` must decide now — so the page tells the shell when the mode
changes, over a one-method JavaScript bridge, and the shell remembers. Everything else the shell
forwards blindly to a single entry point in the page.

## Credentials

The token lives on the brain and nowhere else. That is the whole reason a television in a living room
can be treated as untrusted — and it is also what makes "the frame can turn the heating off" a
sentence about the brain rather than about the television.

It can be set in `config.yaml` or typed into the console, and what is typed wins. By the project's
own rule credentials come from the config file, and the exception is about who does the work: the
person deciding which thermostat appears in which corner is the person who has to point the brain at
Home Assistant, and sending them to a shell on the NAS is a worse answer than keeping the two
together. The console never receives the token back — it can only replace it.

### The command allowlist

The brain acts only on entities that some widget currently shows. Its HTTP surface is
unauthenticated because it serves a television on a home network, so the set of things it can be made
to do has to be bounded by something, and "what somebody deliberately put on a frame" is a bound a
person can see. Adding a widget is what grants the permission; removing it is what takes it away.
