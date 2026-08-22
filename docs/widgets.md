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

**The drift mirrors per corner.** Burn-in protection moves the overlays, and the obvious
implementation — translate the whole layer — reads as a botched layout: at the moment the layer has
slid right, the clock is jammed against its edge while the caption sits far in from the other one,
and nobody looking at that thinks "burn-in protection".

So each corner mirrors the motion instead. All four move toward their own edges together and away
together, and the four margins are equal at every instant. The price is that the path is a diagonal
line rather than a loop: keeping every margin equal means both axes move by the same amount at the
same time, which is what a line is. It sweeps about 1.4 × the amplitude across the panel, which is
what burn-in actually cares about.

**The drift only ever moves inward.** The margin breathes between `edge_margin` and
`edge_margin + drift_amplitude` — 48 px to 72 px at the defaults — so `edge_margin` is the closest an
overlay ever comes to the edge, not its average position.

It straddled the margin at first, `edge_margin ± drift_amplitude`, which made the setting mean
something nobody would guess: with the defaults the clock came within 24 px of the edge while the
setting said 48. A margin that is sometimes half of what it says is not a margin. The sweep is the
same length either way — the same 24 px of travel, the same 1.4 × diagonally — so burn-in protection
is unchanged; only where that sweep sits has moved. The cost is that the overlays now sit half an
amplitude further in on average, which is what lowering `edge_margin` is for: it now means exactly
what it says, so it can be set to the gap that is actually wanted.

Measured on the reference Shield with the drift disabled, `edge_margin: 2.5` puts the caption's ink
50 px from the left and the clock's 53 px from the right, against an intended 48 px; the remainder is
glyph side-bearing. The viewport itself reports 960×540 CSS at dpr 2 — exactly the panel — so
nothing is being cropped and the stylesheet is the only thing deciding where the overlays sit.

With the drift running, screenshots of the same caption land at 51, 69 and 75 px: a floor of 51 —
48 plus that side-bearing — a ceiling of 75, and a spread of exactly the 24 px amplitude. In the
browser, seeking the animation to each end of its sweep gives 48/48 and 72/72 at all four corners,
horizontally and vertically alike. Before, the same measurement read 72/72 and **24/24**.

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

Whether a widget has a panel behind it at all is `widget_background`, from 0 to 1, and it applies to
**every** widget rather than only the tiles. It defaults to **nothing**: a photo frame's job is the
photograph, and a rectangle over it is something to reach for when a particular wall needs it rather
than the starting point. There is no correct answer — text alone reads beautifully over a dark sky
and disappears over a bright one, while a panel is legible everywhere and is one more thing between
the viewer and the picture — so it is a number somebody turns while watching the wall. At 0 the
panel, its border, its padding and its blur all go: a border around nothing is still a rectangle
drawn over the photograph. The focus ring brings its own backdrop regardless, because what the remote
is pointing at has to be unmistakable.

### The glow, and what is allowed to cut it

With no panel, the only thing keeping white text legible over an unknown photograph is a soft dark
glow behind it. It is written once as `--glow` (the blur) and `--glow-drop` (how far it is offset
below the text) rather than inline, because how far it reaches is a number other rules have to agree
with.

Inside a tile the glow is a fraction of the tile's width like everything else there. It used to be a
fixed 12 px, which meant a tile at half scale wore a smudge and one at double scale looked bare.

**A box that clips itself must clip outside the glow, not through it.** The name of a widget and the
name of a scene both truncate with an ellipsis, which means `overflow: hidden`, which clips the glow
along with the text — and a shadow ending in a straight line does not read as a shadow at all, it
reads as a grey rectangle somebody drew around the words. So each of those boxes carries a padding of
exactly the glow's reach and takes it straight back off in negative margin: same position, same size
to everything around it, a wider hole to paint through. Sideways the room is stingier than vertically,
because sideways it costs something — every pixel is a pixel the name cannot use before it is cut —
while nothing at all competes for the space above and below a single line.

Measured, at three scales: the clip used to fall **8 px inside** the glow on every name in every tile.
It now clears it everywhere except a name that is genuinely truncated, where the ink really is cut off
and the ellipsis that stands in for it has its own room.

The same arithmetic applies to the tile's own clip, which exists so a panelled tile stays inside its
rounded corners. The tile's padding is 6 % of its width against a glow reaching 3 %, so ordinary
content clears it — but a scene tile's bulb and name together wanted about four pixels more than a 2:1
tile has, and the overflow put the bulb's halo against that clip. The bulb yields now and the name
does not: the bulb is a symbol and is still the largest thing in the tile, whereas words at the wrong
size are unreadable.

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
| ← → | whatever that widget's `arrows` setting says — see below |
| OK | on / off |
| Back | done |

Two axes, no second mode to be in. The alternative — a *focus* mode to navigate and an *engage* mode
to adjust, so that left and right can do both jobs — is one more state for somebody holding a remote
to be lost in, for the sake of a navigation direction nobody needs across four corners.

A key map appears at the bottom of the screen while the mode is on, and it names what the arrows do
to the *focused* widget rather than saying "adjust" — now that the action is a setting, one word for
two tiles that behave differently would be a lie. A mode nobody can see the rules of is a mode people
press Back out of.

### What the arrows do is per widget

| Type | `arrows` | |
| --- | --- | --- |
| `climate` | `temperature` (default) | the setpoint, stepped by the entity's own `target_temp_step` |
| | `hvac_mode` | cycles `hvac_modes`, wrapping |
| | `preset` | cycles `preset_modes`, wrapping |
| `light` | `brightness` (default) | ±10 %, and 0 means off |
| | `scene` | steps through the scenes this light belongs to |
| either | `none` | nothing, and the tile shows no chevrons |

Per widget because the useful answer differs per device: a radiator wants its setpoint, a colour lamp
wants its scenes, and an air conditioner somebody drives by preset wants neither. One global choice
would be wrong on at least one tile in any real room. The tile's status line follows the setting — a
preset tile shows the preset — so what a press will do is visible before it is pressed.

### Scenes

Which scenes a light belongs to is free, from state: every `scene.*` entity carries an `entity_id`
attribute listing what it controls. What colour the light *takes* in each exists only in the scene
config — `GET /api/config/scene/config/<numeric id>`, one call per scene, cached hard — and only for
scenes Home Assistant manages itself. A scene defined in YAML without an `id`, or one belonging to an
integration, has no config endpoint; it activates fine and simply has no colour. Failures are cached
too: asking a 404 again every five minutes for the life of the process learns nothing.

The scene index is rebuilt every five minutes and immediately when a widget starts or stops asking
for one. Scene membership changes when somebody edits a scene, which is not something a photo frame
needs to notice within five seconds.

A scene tile reads as a **bulb in the colour this scene gives this light**, centred and large, with
the name underneath at whatever size fits. The colour gets the room because it is the label: a name
like "HueRed" says nothing the bulb does not, and the names that describe nothing are exactly the
ones a name cannot help with. A scene that switches the light off draws the bulb as an outline — a
dark shape over a dark photograph is no marker at all.

The name is measured and scaled, because there is no CSS for "as large as fits" and a scene name is
somebody else's text: two characters or forty. Text width is near enough linear in font size to take
the ratio, but not exactly — letter-spacing does not scale, hinting rounds, advances are quantised —
so it checks and repeats, and stops at 42 % of nominal, past which smaller is not more legible.

The cursor is seeded by **nearest colour, then brightness**, among the scenes that agree with the
light about being on at all. Not by exact colour: a scene's stored target and what a lamp reports
almost never agree to the byte, because bulbs round, gamuts clip and a colour temperature converts
twice on the way — an equality test finds the right scene approximately never, and the symptom is a
lit lamp whose tile opens on "everything off". Brightness settles the common tie of a "normal" and a
"dim" of the same warm white, weighted onto the same 0–255 scale as a colour channel so it can never
outvote a genuinely different hue.

Where two scenes set a light to the *same* colour at the *same* level, nothing can tell them apart
and the first wins. That is a property of the scenes, not a bug to fix: from that lamp's point of
view the two are the same scene.

**A scene applies as you step onto it**, rather than waiting for a confirming press: somebody doing
this is standing in the room looking at the lamp, and the lamp is the preview. Home Assistant does
not record which scene is "active" — two scenes can leave a light looking identical — so the frame
keeps its own cursor, seeded by matching the light's current colour against what each scene would
make it. Stepping right therefore starts from what you are looking at rather than from whatever
happens to be first in the list.

#### A choice outranks appearance for nine seconds

Matching by appearance is the right way to *seed* a cursor and the wrong way to keep one, because
there is a window after every press in which the lamp looks like no scene at all: the command is
still in the 450 ms debounce, then in flight, then the bulb is fading, and the brain's confirming
poll fires 700 ms after the call with an ordinary poll up to five seconds behind that. Match
appearance during that and it lands on some third scene.

Which is what it did. The symptom, from a sofa: press for scene three, watch the tile settle on
three, then watch the lamp arrive at four a moment later and the tile agree with it. Two faults, one
cause — the cursor was thrown away on the very first repaint after the press, so the tile named a
neighbour, and the *next* press stepped from that neighbour and activated the one after it.

So a scene somebody has just stepped onto is held for nine seconds regardless of what the lamp looks
like, and only then goes back to being kept while it still matches. Being generous costs a scene
changed from a phone mid-window showing up late; being mean costs the tile naming a scene nobody
pressed. A command that comes back as an error drops the hold at once — there is nothing left to
believe — and toggling the light off drops it too, or a tile held from an earlier press draws a lit
bulb over a lamp somebody has just switched off.

The optimistic overlay a press lays over the tile has to be a *whole* scene, brightness included.
Leaving one field at whatever the lamp currently reports makes the overlaid tile a picture of no
scene at all — and the next press reads the tile, not the lamp.

Activating a scene is the one command whose target is not the widget's own entity, so it is bounded
separately: only a scene the light is actually part of. Offering scenes on a widget must not become a
way to run any scene in the house.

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
