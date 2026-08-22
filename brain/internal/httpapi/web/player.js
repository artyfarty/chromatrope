// The player.
//
// Loaded by the console, where it is a preview overlay, and by /frame, where it is the whole page.
// The console adds nothing to it: everything below works with no settings UI present, which is what
// makes /frame a document a television can load without also loading an admin interface.
//
// Needs common.js, loaded before it. Knows nothing about console.js, and must not.
//
// window.CHROMA_KIOSK is set by /frame before this runs, and decides which of those two it is.

const frame = {
	on: false, paused: false, slots: [], i: -1, timer: null, layer: 0, settings: null,
	// Widget values as the brain last reported them, what the remote has just asked for and the
	// brain has not confirmed yet, and the outbound commands waiting for a hand to stop moving.
	widgets: { tiles: {} }, pending: {}, commands: {},
	// What has been said about photographs, so the menu can offer to take it back.
	verdicts: {},
	// The two things that can be modal over the photograph.
	menu: null, strip: null,
	// Where each light's scene cursor is sitting. Home Assistant does not record which scene is
	// active, so this is the frame's own memory of where somebody has stepped to: entity ->
	// { at, until }, where `until` is how long that memory outranks what the lamp looks like.
	scenes: {},
	interactive: false, focus: null, idle: null,
	// Until when to ignore a re-plan announcement, because this screen caused it.
	ignoreSelection: 0,
	renderer: null,
};

// Ticks the overlays without touching the photograph.
function frameTick() {
	clearInterval(frame.ticker);
	frame.ticker = setInterval(() => {
		if (frame.on && frame.current) frameChrome(frame.current);
	}, 10000);
}

// What the page believes it has to draw on. Reported with every batch a real screen asks for,
// because "the margin looks wrong on the television" has several possible causes — the stylesheet,
// the panel cropping its own edges, a viewport that is not the size of the screen — and they have
// different fixes. This makes the question arithmetic instead of an argument.
function viewportParams() {
	return `&vw=${window.innerWidth}&vh=${window.innerHeight}` +
	       `&dpr=${window.devicePixelRatio || 1}`;
}

async function frameStart() {
	// A real screen asks for slots to play and reports them; the console only previews, so its
	// browsing never lands in playback history.
	//
	// Which screen this is no longer travels in the URL: it is whichever screen the brain issued
	// this frame's token to, which is the only version of that answer nobody can simply assert.
	const path = kiosk ? `/api/next?n=40${viewportParams()}` : '/api/plan?n=40';

	let plan;
	try {
		plan = await api(path);
	} catch (err) {
		// Not paired yet, or thrown out. Either way there is one thing to do about it, and a
		// television is not somewhere anybody can type a token.
		if (kiosk && err.status === 401) return pairUp();
		// The brain lives on a server that gets rebooted. A frame holding forty photographs should
		// keep showing them and try again later, not put an error on the wall.
		if (frame.slots.length) {
			frame.i = -1;
			setTimeout(() => frameStart().catch(() => {}), 30000);
			frameNext(1);
			return;
		}
		throw err;
	}
	frame.slots = plan.slots;
	for (const slot of plan.slots) {
		if (slot.verdict) frame.verdicts[slot.asset_id] = slot.verdict;
	}
	// A screen that finds the brain now serves a different player reloads into it. Recorded on the
	// first plan and compared on every one after, so a deployment reaches a television by itself.
	if (!frame.renderer) frame.renderer = plan.renderer;
	else if (plan.renderer && plan.renderer !== frame.renderer) return reloadPlayer(plan.renderer);

	// Use the controls as they stand, so the preview reflects an unsaved experiment. A hook rather
	// than a call into the console: this file also runs where there is no console at all.
	const unsaved = window.frameOverrides ? window.frameOverrides() : null;
	frame.settings = { ...plan.frame, ...(unsaved || {}) };
	checkEngine(frame.settings);
	frame.i = -1;
	frame.on = true;
	frame.paused = false;

	$('frame').classList.add('on');
	$('frame').style.setProperty('--fade', parseDuration(frame.settings.transition_time) + 's');
	applyDrift(frame.settings);
	frameTick();
	await loadWidgetValues();
	// Also in the console preview: the point of previewing a thermostat tile is seeing the number
	// it will actually show, and seeing it change.
	if (!frame.events) listenForChanges();
	if (!kiosk) {
		document.body.style.overflow = 'hidden';
		if ($('frame').requestFullscreen) $('frame').requestFullscreen().catch(() => {});
	}
	frameNext(1);
}

// History records what was displayed, not what was planned.
//
// The brain used to write the whole batch down the moment it handed it over, which counted forty
// photographs whether or not anybody saw them — and a restart burned forty assets in a second, when
// forty is a whole evening's worth. Repeat-avoidance then had nothing left to draw from and the
// slideshow started repeating, which is exactly the thing history exists to prevent.
function reportShown(slot) {
	if (!kiosk || !slot) return;
	api('/api/shown', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ asset_id: slot.asset_id, source: slot.source }),
	}).catch(() => {});
	// A pair is two photographs on the wall, and both of them have been seen.
	if (slot.companion) {
		api('/api/shown', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ asset_id: slot.companion.asset_id, source: slot.source }),
		}).catch(() => {});
	}
}

// Which renderer should be drawing this frame at all.
//
// A page cannot replace itself with a native renderer, so it says so and the shell hosting it does
// the swap. A browser has no such shell and no such choice — there, the web player is the only
// renderer there is, and the bridge simply is not there to call.
function checkEngine(f) {
	if (!kiosk) return;
	host('setEngine', (f && f.engine) || 'web');
}

// The renderer changed under us. A television is not somewhere anybody goes to press reload, and
// until now a deployed player only reached one when the device was next power-cycled.
function reloadPlayer(version) {
	const url = new URL(location.href);
	// The version in the query is what defeats a cache with no opinion about our embedded files.
	url.searchParams.set('v', version);
	location.replace(url.toString());
}

// What this screen would like to be called. Only a suggestion: an administrator names it when they
// let it in, because the name is what shared playback history is keyed on and a screen that can
// choose its own can choose to be another one.
function suggestedName() {
	return new URLSearchParams(location.search).get('device') || '';
}

// ---- being let in --------------------------------------------------------
//
// A screen cannot let itself in and a television cannot be typed into, so it asks, shows a short
// code, and somebody who is already trusted matches that code in the console. The same shape every
// television app uses to sign into a streaming service, for the same reason.

async function pairUp() {
	clearTimeout(frame.timer);
	frame.on = false;

	let asked;
	try {
		asked = await api('/api/pair/start', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ name: suggestedName() }),
		});
	} catch {
		// The brain is on a server that gets rebooted. Nothing to do on a wall but wait.
		return void setTimeout(() => frameStart().catch(() => {}), 15000);
	}

	showPairingCode(asked.code);

	const until = Date.now() + asked.expires_in * 1000;
	const poll = async () => {
		if (Date.now() > until) return pairUp(); // the code went stale; ask for another
		let answer;
		try {
			answer = await api('/api/pair/poll', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ device_code: asked.device_code }),
			});
		} catch {
			return pairUp();
		}
		if (answer.status !== 'approved') {
			return void setTimeout(poll, asked.interval * 1000);
		}
		// The token arrived as a cookie, which is all a browser needs. The Android shell is told
		// as well, so that a screen which later switches to the native renderer is still the same
		// screen: the two keep credentials in different places, and without this, changing
		// renderer would mean pairing again and leaving an orphaned entry behind.
		host('setToken', answer.token);
		$('frame-pair').classList.remove('on');
		frameStart().catch(() => setTimeout(() => frameStart().catch(() => {}), 15000));
	};
	setTimeout(poll, asked.interval * 1000);
}

function showPairingCode(code) {
	$('frame').classList.add('on');
	$('frame-pair').innerHTML = `
		<div class="pair-card">
			<div class="pair-what">This screen is not paired yet</div>
			<div class="pair-code">${escapeHTML(code)}</div>
			<div class="pair-how">Open <b>chromatrope</b> in a browser, sign in as an Immich
				administrator, and approve this code under <b>Screens</b>.</div>
		</div>`;
	$('frame-pair').classList.add('on');
}

// Named, because the host application calls it: a television's directional pad arrives as key
// events to the app, not to the page, so the shell forwards them by name.
function framePause() {
	frame.paused = !frame.paused;
	$('frame').classList.toggle('paused', frame.paused);
	if (frame.paused) clearTimeout(frame.timer); else frameNext(1);
}

// Burn-in protection is a frame setting like any other, so the native client will read the same two
// numbers and describe the same path. The edge margin rides along because it lives on the same
// element: both describe where the overlays sit rather than what they say.
function applyDrift(f) {
	const chrome = $('frame-chrome');
	frameCorners();
	const on = f.overlay_drift !== false && (f.drift_amplitude || 0) > 0;
	chrome.style.setProperty('--drift', (f.drift_amplitude || 0) + 'px');
	// Half the period, because the path is now a there-and-back rather than a loop: one circuit of
	// the old diamond and one out-and-in of the new line should take the same wall-clock time.
	chrome.style.setProperty('--drift-period', ((parseDuration(f.drift_period) || 240) / 2) + 's');
	chrome.style.setProperty('--edge', f.edge_margin ?? 2.5);
	chrome.classList.toggle('drifting', on);
}

// Live updates. A change made in the console reaches every screen at once instead of waiting for
// the next batch, which at a forty-five-second dwell would be half an hour away.
function listenForChanges() {
	if (frame.events) frame.events.close();
	const source = new EventSource('/api/events');
	frame.events = source;

	source.addEventListener('frame', async () => {
		// Presentation only: apply it to the photograph already on screen.
		try {
			const f = await api('/api/frame');
			frame.settings = f;
			checkEngine(f);
			$('frame').style.setProperty('--fade', parseDuration(f.transition_time) + 's');
			applyDrift(f);
			if (frame.current) frameChrome(frame.current);
		} catch { /* the next batch will bring it */ }
	});

	source.addEventListener('selection', () => {
		// Which photographs are eligible has changed, so the batch in hand is stale — unless this
		// screen is the one that changed it and has already dealt with the consequences.
		if (Date.now() < (frame.ignoreSelection || 0)) return;
		frameStart().catch(() => {});
	});

	// The brain restarted, and the stream reconnected by itself. If it is now serving a different
	// player, this is the moment a television nobody is standing in front of finds out.
	source.addEventListener('hello', (e) => {
		let version;
		try {
			version = JSON.parse(e.data).renderer;
		} catch {
			return;
		}
		if (!frame.renderer) frame.renderer = version;
		else if (version && version !== frame.renderer) reloadPlayer(version);
	});

	// Entity values arrive with the event rather than as a nudge to go and ask: they change every
	// few seconds and every screen in the house wants the same few hundred bytes.
	source.addEventListener('widgets', (e) => {
		try {
			frame.widgets = JSON.parse(e.data);
		} catch {
			return;
		}
		if (frame.current) frameChrome(frame.current);
	});
}

function frameStop() {
	// On a television there is nothing to go back to, so leaving simply starts again.
	if (kiosk) {
		frameNext(1);
		return;
	}
	frame.on = false;
	clearTimeout(frame.timer);
	clearInterval(frame.ticker);
	$('frame').classList.remove('on');
	document.body.style.overflow = '';
	if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
}

function frameNext(step) {
	clearTimeout(frame.timer);
	// Reaching the end of a batch on a screen that runs for hours means asking for more, not
	// replaying the same forty photos.
	if (kiosk && step > 0 && frame.i + step >= frame.slots.length) {
		frameStart().catch(() => { frame.i = -1; });
		return;
	}
	frame.i = (frame.i + step + frame.slots.length) % frame.slots.length;
	const slot = frame.slots[frame.i];
	frameRender(slot);
	reportShown(slot);
	armDwell();
}

// Start this slot's turn without redrawing it. Separate from frameNext because the filmstrip needs
// exactly this: it is a control that appears along the bottom, not another view, so opening and
// closing it must leave the photograph alone — and a photograph left alone still needs a clock.
function armDwell() {
	clearTimeout(frame.timer);
	if (!frame.paused) {
		frame.timer = setTimeout(() => frameNext(1), parseDuration(frame.settings.dwell) * 1000);
	}
	// Keep the next photo warm so a fade never waits on the network.
	const upcoming = frame.slots[(frame.i + 1) % frame.slots.length];
	if (upcoming) new Image().src = upcoming.media.preview;
}

function frameRender(slot) {
	const f = frame.settings;
	const el = frame.layer ? $('layer-b') : $('layer-a');
	const other = frame.layer ? $('layer-a') : $('layer-b');
	frame.layer ^= 1;

	// One photograph or two. A slot is a row of panes either way, so nothing below has to know which
	// it is — a pair is not a special case of a slot, it is a slot with two panes in it.
	//
	// The two travel in opposite directions. Both drifting the same way reads as one wide picture
	// sliding past; against each other it reads as two, which is what it is.
	const panes = slot.companion
		? [{ photo: slot, direction: 1 }, { photo: slot.companion, direction: -1 }]
		: [{ photo: slot, direction: undefined }];
	const aspect = (window.innerWidth / panes.length) / window.innerHeight;
	const moves = panes.map((p) => planMotion(p.photo, { ...f, panDirection: p.direction }, aspect));

	el.innerHTML = `<div class="panes">${panes.map((p, i) => `
		<div class="pane">
			${f.backdrop === 'blur' && !moves[i].fills
				? `<div class="backdrop" style="background-image:url('${p.photo.media.preview}')"></div>` : ''}
			<img class="stand-in" src="${p.photo.media.thumbnail}" alt="">
			<img class="photo" src="${p.photo.media.preview}" alt="">
		</div>`).join('')}</div>`;

	el.querySelectorAll('.pane').forEach((pane, i) => {
		const move = moves[i];
		const img = pane.querySelector('.photo');
		const standIn = pane.querySelector('.stand-in');

		const reveal = () => {
			img.classList.add('ready');
			if (standIn) setTimeout(() => standIn.remove(), 500);
		};
		if (img.complete) reveal(); else img.addEventListener('load', reveal, { once: true });

		if (standIn) standIn.style.transform = move.from;
		img.style.transition = 'none';
		img.style.transform = move.from;
		// Force the starting transform to be committed before the animated one replaces it,
		// otherwise the browser collapses both into a single style change and nothing moves.
		void img.offsetWidth;
		img.style.transition = `transform ${move.seconds}s linear`;
		img.style.transform = move.to;
	});

	// The chrome is redrawn on a clock of its own: rebuilding it only when the photograph changes
	// left a clock that could be most of a minute wrong, which is worse than having no clock.
	frame.current = slot;

	el.classList.add('show');
	other.classList.remove('show');
	// Retire the outgoing layer once the fade is over. Left in place it is an invisible full-screen
	// texture the compositor still carries, and on a television that is a third of the frame budget
	// spent on a photograph nobody can see.
	clearTimeout(frame.retire);
	frame.retire = setTimeout(() => {
		if (!other.classList.contains('show')) other.innerHTML = '';
	}, parseDuration(f.transition_time) * 1000 + 100);

	frameChrome(slot);
}

// The motion is the product, not decoration: a portrait on a landscape screen can only be seen
// large by being revealed over time.
//
// The photo is laid out with object-fit: contain, so it starts fitted whole. Scaling by coverScale
// makes it exactly fill the screen, and everything beyond 1 is overflow to travel through. Panning
// therefore goes along whichever axis overflows — vertical for a portrait, horizontal for a 4:3 on
// a 16:9 screen — and its range is the overflow itself rather than an arbitrary percentage.
function planMotion(slot, f, aspect) {
	const seconds = parseDuration(f.dwell) + parseDuration(f.transition_time);
	const still = { from: 'none', to: 'none', seconds, fills: false };
	if (!slot.width || !slot.height) return still;

	const frameAspect = aspect || (window.innerWidth / window.innerHeight);
	const imgAspect = slot.width / slot.height;
	const coverScale = imgAspect > frameAspect ? imgAspect / frameAspect : frameAspect / imgAspect;

	let wantsFill = f.fit === 'fill' || (f.fit === 'auto' && coverScale <= (f.fill_max_scale || 3));
	// A little beyond cover, so that a photo whose shape already matches the screen still has
	// somewhere to drift. Without it, 16:9 content would sit perfectly still.
	const extra = f.motion === 'kenburns' ? (f.motion_amount || 0.08) : 0;
	let scale = wantsFill ? coverScale + extra : 1 + extra;

	// What the photograph's own pixels can support.
	//
	// Filling a 1080p television with a portrait taken on a 2012 telephone means showing 960 pixels
	// across 1920, and panning through that magnifies the softness rather than the picture. Above
	// the cap the photograph is shown in a narrower column — still panned, still moving, but at a
	// scale it can actually resolve; below a useful column width it is simply shown whole and held
	// still, because a pan across a strip down the middle of the screen is fidgeting, not motion.
	const cap = f.pan_max_upscale ?? 1.5;
	if (cap > 0) {
		const dpr = window.devicePixelRatio || 1;
		// How much this photograph is already being enlarged when merely fitted inside the screen.
		// Against the pane's own share of the screen, not the whole of it: half a screen needs half
		// the pixels, and a portrait that cannot fill a television may fill a column of one nicely.
		const paneW = window.innerHeight * frameAspect;
		const fitted = imgAspect > frameAspect
			? (paneW * dpr) / slot.width
			: (window.innerHeight * dpr) / slot.height;
		const room = cap / fitted;

		if (room < scale) {
			// Anything at or below 1 means even fitting it whole is already past the cap, and there
			// is nothing to be done about that but stop moving it about.
			if (room <= 1 || room / scale < (f.pan_min_width ?? 0.55)) {
				return { from: 'scale(1)', to: 'scale(1)', seconds, fills: false };
			}
			scale = room;
			// It no longer reaches the edges, so the backdrop has work to do again.
			wantsFill = false;
		}
	}

	if (f.motion !== 'kenburns' || scale <= 1.001) {
		return { from: `scale(${scale})`, to: `scale(${scale})`, seconds, fills: wantsFill };
	}

	// translate() percentages are relative to the element box, which is the whole screen, and the
	// leading translate is applied after the scale — so half the overflow each way traverses it.
	const travel = (scale - 1) * 50;
	const vertical = imgAspect < frameAspect;

	let a = -travel, b = travel;
	// No fixed direction; the same photo should vary. Unless a caller has an opinion — a pair of
	// portraits is asked to travel in opposite directions, which is the whole charm of showing two.
	const flip = f.panDirection === undefined ? Math.random() < 0.5 : f.panDirection < 0;
	if (flip) [a, b] = [b, a];

	// Face bias aims the move at the subject. The face position is a fraction of the photo, and the
	// visible window is 1/scale of it, so the offset that centres the face is its distance from the
	// middle, scaled into element percent.
	//
	// The window matters as much as the endpoint: a biased pan that still travels the whole photo
	// spends most of the slot away from the subject, which defeats the point of biasing.
	const bias = typeof f.face_bias === 'string' ? f.face_bias : (f.face_bias ? 'end' : 'off');
	if (bias !== 'off' && slot.faces && slot.faces.length) {
		const biggest = slot.faces.reduce((m, x) => (x.area > m.area ? x : m));
		const centre = vertical ? biggest.y + biggest.h / 2 : biggest.x + biggest.w / 2;
		const target = clamp((0.5 - centre) * scale * 100, -travel, travel);

		const span = travel * (f.face_bias_window ?? 0.55);
		const before = clamp(target - span, -travel, travel);
		const after = clamp(target + span, -travel, travel);
		// Whichever side has more room, so a face near an edge still gets a visible move.
		const other = Math.abs(before - target) >= Math.abs(after - target) ? before : after;

		[a, b] = bias === 'start' ? [target, other] : [other, target];
	}

	const axis = (v) => (vertical ? `translate(0, ${v}%)` : `translate(${v}%, 0)`);
	return {
		from: `${axis(a)} scale(${scale})`,
		to: `${axis(b)} scale(${scale})`,
		seconds,
		fills: wantsFill,
	};
}

function clamp(v, lo, hi) { return Math.min(Math.max(v, lo), hi); }

// Each corner carries the direction its own edges lie in, so the burn-in drift can move every
// corner towards its edges together and away together rather than sliding them all one way.
const CORNERS = [
	['top-left', 1, 1],
	['top-right', -1, 1],
	['bottom-left', 1, -1],
	['bottom-right', -1, -1],
];

// The corner elements persist; only their contents are replaced.
//
// They have to: the drift animation lives on them, and it is minutes long. Rebuilding them whenever
// a thermostat reports a new temperature would restart that animation every few seconds, and it
// would never leave the first pixel of its own path — which is the one thing burn-in protection
// must not do.
function frameCorners() {
	const chrome = $('frame-chrome');
	if (chrome.dataset.built) return;
	chrome.innerHTML = CORNERS.map(([name, sx, sy]) =>
		`<div class="corner ${name}" data-corner="${name}" style="--sx:${sx};--sy:${sy}"></div>`
	).join('');
	chrome.dataset.built = '1';
}

// The corners are drawn as columns. Order within a corner is the order the widgets were arranged
// in, and the corner itself stays put — bottom stacks grow upward, which the stylesheet does with
// column-reverse rather than by reversing the list here.
function frameChrome(slot) {
	const f = frame.settings;
	frameCorners();

	const bySlot = {};
	for (const [c] of CORNERS) bySlot[c] = [];
	for (const w of f.widgets || []) if (bySlot[w.slot]) bySlot[w.slot].push(w);

	const backdrop = f.widget_background ?? 0;
	$('frame-chrome').style.setProperty('--tile-bg', backdrop);
	$('frame-chrome').classList.toggle('panelled', backdrop > 0);
	for (const [c] of CORNERS) {
		const el = $('frame-chrome').querySelector(`[data-corner="${c}"]`);
		el.innerHTML = bySlot[c].map((w) => renderWidget(w, slot, f)).join('');
	}

	// Both of these read from the elements that were just written, so they come after the write
	// rather than being folded into it: the focus ring, because it lives on the frame rather than in
	// the markup, and the label fitting, because it needs a laid-out width to measure against.
	applyFocusRing();
	fitLabels();
}

// Scale is a multiplier on the widget's own sizes rather than a transform, so a bigger tile stays
// crisp instead of being a magnified small one.
function renderWidget(w, slot, f) {
	const scale = w.scale || 1;
	const box = (inner, extra = '') =>
		`<div class="widget" style="--w-scale:${scale}" ${extra}>${inner}</div>`;

	if (w.type === 'caption') {
		const place = [slot.city, slot.country].filter(Boolean).join(', ');
		// A pair from two different days is two photographs, not one with a date. Saying only the
		// first would quietly attribute the second to a day it has nothing to do with.
		const dates = [slot, slot.companion].filter(Boolean)
			.map((p) => formatDate(p.taken_at));
		const when = [...new Set(dates)].join(' / ');
		const sub = [f.show_date ? when : '', f.show_place ? place : '']
			.filter(Boolean).join(' · ');
		if (!f.show_source && !sub) return '';
		return box(`
			${f.show_source ? `<div class="src">${escapeHTML(slot.source)}</div>` : ''}
			${sub ? `<div class="sub">${escapeHTML(sub)}</div>` : ''}`, 'data-caption');
	}

	if (w.type === 'clock') {
		const value = new Date().toLocaleTimeString([],
			w.format === '12h' ? { hour: 'numeric', minute: '2-digit' }
			                   : { hour: '2-digit', minute: '2-digit', hour12: false });
		return box(`<div class="value">${escapeHTML(value)}</div>` +
			(w.label ? `<div class="label">${escapeHTML(w.label)}</div>` : ''));
	}

	if (w.type === 'date') {
		const value = new Date().toLocaleDateString([],
			w.format === 'long' ? { weekday: 'long', day: 'numeric', month: 'long' }
			                    : { weekday: 'short', day: 'numeric', month: 'short' });
		return box(`<div class="value date">${escapeHTML(value)}</div>` +
			(w.label ? `<div class="label">${escapeHTML(w.label)}</div>` : ''));
	}

	if (w.type === 'climate' || w.type === 'light') return renderTile(w, f);

	if (w.type === 'entity') {
		// Values are aggregated by the brain, so no screen ever holds a Home Assistant token.
		const t = widgetValue(w);
		if (!t || !t.available) return box(`<div class="value pending">—</div>` +
			`<div class="label">${escapeHTML(w.label || w.entity || 'entity')}</div>`);
		return box(`<div class="value">${escapeHTML(t.value + (t.unit ? ' ' + t.unit : ''))}</div>` +
			`<div class="label">${escapeHTML(w.label || t.name)}</div>`);
	}

	if (w.type === 'panel') {
		return box(`<img class="panel" src="/widget/panel/${encodeURIComponent(w.panel)}" alt="">` +
			(w.label ? `<div class="label">${escapeHTML(w.label)}</div>` : ''));
	}

	return '';
}

// What the marker means. Taken from the same value system as the Stream Deck tiles: what the unit
// is *doing* is the interesting fact, and "on but satisfied" is not the same as "off".
const STATUS_MARK = {
	heating: '#ff6a1f', preheating: '#ff9a4d', defrosting: '#7ee8fa',
	cooling: '#2f9bff', drying: '#f5c518', fan: '#4fd18b',
	idle: '#6b7280', off: '#3a3f4a', on: '#ffcf7a', unavailable: '#4a4a52',
};

const STATUS_WORD = {
	heating: 'heating', preheating: 'warming up', defrosting: 'defrosting',
	cooling: 'cooling', drying: 'drying', fan: 'fan', idle: 'idle', off: 'off',
	on: 'on', unavailable: 'offline',
};

// A tile: name, the number that matters, the number it is aiming at, and whether it is doing
// anything. Two units wide and one tall, so a column of them reads as a column.
function renderTile(w, f) {
	const t = widgetValue(w);
	const attrs = `data-widget="${escapeHTML(w.id)}" data-entity="${escapeHTML(w.entity || '')}"` +
		(t && t.available ? ` data-control="${escapeHTML(t.domain)}"` : '');

	// Chevrons only where the arrows do something. A hint at a control that is switched off is
	// worse than no hint.
	const shell = (inner, cls, mark, adjustable = false) =>
		`<div class="widget tile ${cls}" style="--w-scale:${w.scale || 1};--mark:${mark}"
		      ${attrs}>${inner}
			${adjustable ? '<span class="chev l">‹</span><span class="chev r">›</span>' : ''}
		</div>`;

	const name = escapeHTML(w.label || (t && t.name) || w.entity || 'unassigned');

	if (!t || !t.available) {
		const why = !w.entity ? 'no entity'
			: frame.widgets.configured === false ? 'no home assistant'
			: t ? STATUS_WORD[t.status] || 'offline'
			: 'waiting';
		return shell(`
			<div class="head"><span class="dot"></span><span class="name">${name}</span>
				<span class="state">${escapeHTML(why)}</span></div>
			<div class="nums"><span class="now">—</span></div>`, 'stale', STATUS_MARK.unavailable);
	}

	const pending = frame.pending[w.entity] && Date.now() < frame.pending[w.entity].until;
	const active = t.active ? ' active' : '';
	const arrows = arrowAction(w);

	if (t.domain === 'climate') {
		// The status line says whatever the arrows are about to change, so what a press will do is
		// visible before it is pressed. Otherwise the preset only reveals itself by moving.
		const word = arrows === 'preset' && t.preset ? t.preset
			: arrows === 'hvac_mode' && t.mode ? t.mode.replace(/_/g, ' ')
			: STATUS_WORD[t.status] || t.status || '';
		const now = t.current === undefined || t.current === null ? '—' : oneDecimal(t.current);
		const set = t.target === undefined || t.target === null ? ''
			: `<span class="set${pending && arrows === 'temperature' ? ' pending' : ''}">` +
			  `<span class="arrow">→</span>${oneDecimal(t.target)}°</span>`;
		return shell(`
			<div class="head"><span class="dot"></span><span class="name">${name}</span>
				<span class="state">${escapeHTML(word)}</span></div>
			<div class="nums">
				<span class="now">${now}<span class="unit">°</span></span>${set}
			</div>`, 'climate' + active, STATUS_MARK[t.status] || STATUS_MARK.idle, arrows !== 'none');
	}

	// A light. What the big line says follows the arrows: a brightness tile is about a percentage,
	// a scene tile is about which scene — a number nobody chose is not the useful readout there.
	const mark = t.on && t.colour ? t.colour : (t.on ? STATUS_MARK.on : STATUS_MARK.off);
	let value;
	let word = STATUS_WORD[t.status] || t.status || '';
	const sceneMode = arrows === 'scene' && !!(t.scenes && t.scenes.length);
	if (sceneMode) {
		const at = sceneCursor(t);
		const scene = t.scenes[at];
		// The colour is the label, and it gets the room: a lit bulb in the colour this scene makes
		// this light, with the name underneath in whatever size it takes to fit. A scene called
		// "HueRed" tells nobody anything the bulb does not, and the ones whose names describe
		// nothing are exactly the ones a name cannot help with.
		value = `<div class="scene-body${pending ? ' pending' : ''}">
				${bulb(scene)}
				<span class="scene-name" data-fit>${escapeHTML(scene.name)}</span>
			</div>`;
		word = `${at + 1}/${t.scenes.length}`;
	} else if (t.brightness === undefined || t.brightness === null) {
		value = `<span class="now">${t.on ? 'on' : 'off'}</span>`;
	} else {
		value = `<span class="now${pending ? ' pending' : ''}">${t.brightness}` +
		        `<span class="unit">%</span></span>`;
	}
	return shell(`
		<div class="head"><span class="dot"></span><span class="name">${name}</span>
			<span class="state">${escapeHTML(word)}</span></div>
		<div class="nums">${value}</div>`,
		'light' + active + (sceneMode ? ' scenes' : ''), mark, arrows !== 'none');
}

// A bulb in the colour the scene gives this light. One that switches it off is drawn as an outline
// rather than filled dark: a black shape over a dark photograph is no marker at all.
function bulb(scene) {
	const shape = '<path d="M9 22h6v-1.5H9V22zm3-20a7.5 7.5 0 0 0-4.2 13.7V18.5h8.4v-2.8A7.5 7.5 0 0 0 12 2z"/>';
	return scene.turns_on
		? `<svg class="bulb" viewBox="0 0 24 24" style="--c:${scene.colour || '#ffcf7a'}">${shape}</svg>`
		: `<svg class="bulb off" viewBox="0 0 24 24">${shape}</svg>`;
}

// Make a label fit the width it has.
//
// There is no CSS for "as large as fits", and a scene name is somebody else's text: it can be two
// characters or forty, and a fixed size that suits one makes the other unreadable or clipped. Text
// width is very nearly linear in font size, so one measurement gives the ratio and there is no need
// to search. Below a floor it stops shrinking and ellipsis takes over — past a point, smaller is not
// more legible, it is just smaller.
function fitLabels() {
	for (const el of $('frame-chrome').querySelectorAll('[data-fit]')) {
		el.style.fontSize = '';
		const room = el.parentElement.clientWidth;
		if (!room) continue;

		const base = parseFloat(getComputedStyle(el).fontSize);
		const floor = base * 0.42;
		let size = base;

		// Near enough linear, but not exactly: letter-spacing does not scale, hinting rounds, and a
		// proportional font's advance widths are quantised. So take the ratio and then check, rather
		// than taking the ratio and hoping — two or three passes settle it, and the loop ends either
		// way at the floor, past which smaller is not more legible, it is just smaller.
		for (let pass = 0; pass < 4; pass++) {
			const wide = el.scrollWidth;
			if (!wide || wide <= room || size <= floor) break;
			size = Math.max(size * (room / wide) - 0.5, floor);
			el.style.fontSize = size + 'px';
		}
	}
}

function oneDecimal(v) {
	return Number.isInteger(v) ? String(v) : v.toFixed(1);
}

// ---- widget values -------------------------------------------------------
//
// The brain polls Home Assistant and pushes what it finds, so a screen holds no token and every
// screen in the house sees the same number at the same time.

// What the frame is showing for an entity: the brain's last word, with whatever the remote has just
// asked for laid over the top. Without that overlay a press would appear to do nothing until the
// next poll came back, which on a remote reads as a broken button and earns a second press.
function widgetValue(w) {
	if (!w.entity) return null;
	const base = (frame.widgets.tiles || {})[w.entity];
	if (!base) return null;

	const pending = frame.pending[w.entity];
	if (!pending || Date.now() >= pending.until) return base;
	return { ...base, ...pending.patch };
}

// The optimistic value expires on a clock rather than when the brain agrees: if the command failed,
// the tile snaps back to the truth a few seconds later, which is honest. Waiting for agreement
// would leave a wrong number on the wall forever when it never comes.
const OPTIMISM_MS = 5000;

function optimistic(entity, patch) {
	const held = frame.pending[entity];
	frame.pending[entity] = {
		patch: { ...(held ? held.patch : {}), ...patch },
		until: Date.now() + OPTIMISM_MS,
	};
	if (frame.current) frameChrome(frame.current);
}

// Holding a direction on a remote produces a stream of presses. Sending one service call per press
// would have the display fighting each echo on the way back, so the presses accumulate locally and
// one call goes out when they stop.
function queueCommand(entity, command, delay = 450, onFail = null) {
	clearTimeout((frame.commands[entity] || {}).timer);
	frame.commands[entity] = {
		timer: setTimeout(async () => {
			try {
				await api('/api/widgets/command', {
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify(command),
				});
			} catch (err) {
				// Nothing to show on a photo frame; the optimistic value expiring is the message.
				console.warn('widget command failed', err);
				if (onFail) onFail(err);
			}
		}, delay),
	};
}

async function loadWidgetValues() {
	try {
		frame.widgets = await api('/api/widgets');
	} catch {
		frame.widgets = frame.widgets || { tiles: {} };
	}
}

// ---- the interactive mode ------------------------------------------------
//
// Up on the remote hands the pad to the widgets; Back, or a while of nothing, hands it back to the
// slideshow. The slideshow itself never stops — pausing it would make adjusting a thermostat feel
// like interrupting the photographs, and it is a photo frame first.

const FOCUS_IDLE_MS = 12000;

function controllable() {
	return [...$('frame-chrome').querySelectorAll('[data-control]')];
}

function widgetByID(id) {
	return (frame.settings.widgets || []).find((w) => w.id === id);
}

// The single entry point for a directional pad, whether it arrives from a keyboard or from the
// Android shell forwarding a remote. Returns whether the press was used, which is how the host
// knows if Back means "leave the widgets" or "leave the screensaver".
function frameKey(name) {
	if (!frame.on) return false;

	// The menu and the filmstrip are modal over the photograph and take the pad first.
	if (frame.menu) return menuKey(name);
	if (frame.strip) return stripKey(name);

	if (!frame.interactive) {
		switch (name) {
			case 'up': return enterFocus();
			case 'down': openStrip(); return true;
			case 'right': frameNext(1); return true;
			case 'left': frameNext(-1); return true;
			case 'ok': openMenu(); return true;
			default: return false;
		}
	}

	nudgeIdle();
	switch (name) {
		case 'up': moveFocus(-1); return true;
		case 'down': moveFocus(1); return true;
		case 'left': adjustFocused(-1); return true;
		case 'right': adjustFocused(1); return true;
		case 'ok': toggleFocused(); return true;
		case 'back': leaveFocus(); return true;
	}
	return true;
}

function enterFocus() {
	const items = controllable();
	if (!items.length) return false; // nothing to drive: let the press mean what it usually means

	frame.interactive = true;
	frame.focus = items[0].dataset.widget;
	$('frame').classList.add('interactive');
	applyFocusRing();
	nudgeIdle();
	host('setInteractive', true);
	return true;
}

function leaveFocus() {
	if (!frame.interactive) return;
	frame.interactive = false;
	frame.focus = null;
	clearTimeout(frame.idle);
	$('frame').classList.remove('interactive');
	applyFocusRing();
	host('setInteractive', false);
}

// Walking away is how these modes end most of the time: nobody presses Back on a photo frame.
function nudgeIdle(onIdle = leaveFocus) {
	clearTimeout(frame.idle);
	frame.idle = setTimeout(onIdle, FOCUS_IDLE_MS);
}

function moveFocus(step) {
	const items = controllable();
	if (!items.length) return leaveFocus();
	const at = items.findIndex((el) => el.dataset.widget === frame.focus);
	const next = items[((at < 0 ? 0 : at + step) + items.length) % items.length];
	frame.focus = next.dataset.widget;
	applyFocusRing();
}

function applyFocusRing() {
	const items = controllable();
	if (frame.interactive && !items.some((el) => el.dataset.widget === frame.focus)) {
		// The widget that had the focus is gone — the settings changed, or it went unavailable.
		frame.focus = items.length ? items[0].dataset.widget : null;
		if (!frame.focus) leaveFocus();
	}
	for (const el of items) {
		el.classList.toggle('focused', frame.interactive && el.dataset.widget === frame.focus);
	}

	// The key map names what the arrows do to *this* widget. Now that the action is a per-widget
	// setting, a fixed "adjust" would be telling somebody the same thing about two tiles that
	// behave differently.
	const hint = $('frame-keys');
	if (hint && frame.interactive) {
		const w = widgetByID(frame.focus);
		const does = { temperature: 'temperature', hvac_mode: 'mode', preset: 'preset',
		               brightness: 'brightness', scene: 'scene' }[w ? arrowAction(w) : 'none'];
		hint.querySelector('[data-arrows]').textContent = does || '—';
		hint.classList.toggle('inert', !does);
	}
}

function focused() {
	if (!frame.interactive || !frame.focus) return null;
	const w = widgetByID(frame.focus);
	if (!w) return null;
	const t = widgetValue(w);
	return t && t.available ? { w, t } : null;
}

// Left and right move the value the tile is about. Which value that is, is a per-widget setting:
// a radiator wants its setpoint, a colour lamp wants its scenes, and an air conditioner somebody
// drives by preset wants neither. Up and down move between tiles regardless — two axes, and no
// second mode to be in.
function arrowAction(w) {
	const allowed = { climate: ['temperature', 'hvac_mode', 'preset', 'none'],
	                  light: ['brightness', 'scene', 'none'] }[w.type];
	if (!allowed) return 'none';
	return allowed.includes(w.arrows) ? w.arrows : allowed[0];
}

function adjustFocused(direction) {
	const target = focused();
	if (!target) return;
	const { w, t } = target;

	switch (arrowAction(w)) {
		case 'temperature': {
			const step = t.step || 0.5;
			const from = t.target ?? t.current ?? 20;
			const min = t.min_temp ?? 5;
			const max = t.max_temp ?? 35;
			// Snap to the entity's own step, which also keeps 25.700000000000003 off the wall.
			const next = clamp(Math.round((from + direction * step) / step) * step, min, max);
			if (next === t.target) return;
			optimistic(w.entity, { target: next });
			queueCommand(w.entity, { entity: w.entity, action: 'set_temperature', value: next });
			return;
		}
		case 'hvac_mode':
			return cycle(w, t, t.hvac_modes, t.mode, direction, (mode) => {
				optimistic(w.entity, { mode, status: mode === 'off' ? 'off' : 'idle', active: false });
				return { entity: w.entity, action: 'set_hvac_mode', mode };
			});
		case 'preset':
			return cycle(w, t, t.preset_modes, t.preset, direction, (mode) => {
				optimistic(w.entity, { preset: mode });
				return { entity: w.entity, action: 'set_preset_mode', mode };
			});
		case 'brightness': {
			if (t.brightness === undefined || t.brightness === null) return;
			const next = clamp(t.brightness + direction * 10, 0, 100);
			if (next === t.brightness) return;
			optimistic(w.entity, { brightness: next, on: next > 0, active: next > 0 });
			queueCommand(w.entity, { entity: w.entity, action: 'set_brightness', value: next });
			return;
		}
		case 'scene':
			return stepScene(w, t, direction);
	}
}

// Stepping through a named list, wrapping at the ends.
function cycle(w, t, options, current, direction, apply) {
	if (!options || options.length < 2) return;
	const at = options.indexOf(current);
	const next = options[((at < 0 ? 0 : at + direction) + options.length) % options.length];
	if (next === current) return;
	queueCommand(w.entity, apply(next));
}

// Scenes have no "which one is on" — Home Assistant does not record it, and two scenes can leave a
// light looking identical. So the frame works out where it is: step right from what you are looking
// at, not from whatever happened to be first in the list.
//
// By nearest colour rather than by an exact match, because a scene's stored target and what the lamp
// is actually reporting almost never agree to the byte: bulbs round, gamuts clip, and a colour
// temperature is converted twice on the way. An equality test finds the right scene approximately
// never, which is how a tile ends up opening on "everything off" while the lamp is plainly lit.
function sceneCursor(t) {
	const held = frame.scenes[t.entity];
	if (held && held.at < t.scenes.length) {
		// Somebody has just stepped here and the room has not finished agreeing yet. For a second or
		// two after a press the lamp looks like neither the scene it is leaving nor the one it is
		// going to — the command is still in the debounce, or in flight, or the bulb is mid-fade —
		// and matching appearance during that window lands on some third scene. So while the window
		// is open the choice is the answer, full stop.
		//
		// This is what the tile hopping about was: the press queued scene three, the very next
		// repaint matched the half-changed lamp to scene four, and everything after that — the name
		// on the wall, where the next press stepped from, which scene it then activated — was
		// computed from a scene nobody had chosen.
		if (Date.now() < held.until) return held.at;
		// Settled. Keep it only while the light still looks like it: somebody activating a scene
		// from their phone, or a schedule doing it at dusk, has to move the tile too. A frame
		// confidently naming a scene that was replaced ten minutes ago is worse than one that shows
		// nothing, because it looks authoritative.
		if (looksLike(t.scenes[held.at], t)) return held.at;
	}
	delete frame.scenes[t.entity];

	// The scene that was run most recently and still fits what the lamp is doing. This is the only
	// thing that can separate two scenes which leave a light looking identical — colour and
	// brightness cannot, by definition — and Home Assistant gives it away for free in the scene
	// entity's own state.
	let latest = -1;
	let latestAt = '';
	t.scenes.forEach((s, i) => {
		if (!s.activated_at || !looksLike(s, t)) return;
		if (s.activated_at > latestAt) {
			latestAt = s.activated_at;
			latest = i;
		}
	});
	if (latest >= 0) return latest;

	const lit = !!t.on;
	const want = lit ? rgbOf(t.colour) : null;
	let best = -1;
	let bestDistance = Infinity;

	t.scenes.forEach((s, i) => {
		// A scene that turns the light off cannot be what a lit lamp is showing, and vice versa.
		if (!!s.turns_on !== lit) return;
		if (!lit) {
			if (best < 0) best = i;
			return;
		}
		const c = rgbOf(s.colour);
		if (!c || !want) return;
		let d = (c[0] - want[0]) ** 2 + (c[1] - want[1]) ** 2 + (c[2] - want[2]) ** 2;
		// Two scenes routinely give a light the same colour at different levels — a "normal" and a
		// "dim" of the same warm white — and then brightness is the only thing that can tell them
		// apart. Weighted to the same 0–255 scale as a channel, so it breaks a colour tie without
		// ever outvoting a genuinely different hue.
		if (s.brightness != null && t.brightness != null) {
			d += ((s.brightness - t.brightness) * 2.55) ** 2;
		}
		if (d < bestDistance) {
			bestDistance = d;
			best = i;
		}
	});
	// A poor match is still the closest thing to the truth available; only fall back to the start of
	// the list when nothing was comparable at all.
	return best >= 0 ? best : 0;
}

// Whether the light could plausibly be showing this scene right now. Generous on colour, because a
// bulb never reports back exactly what it was asked for, and generous on brightness for the same
// reason — the question is "is this still the scene", not "is this an exact reproduction".
function looksLike(scene, t) {
	if (!!scene.turns_on !== !!t.on) return false;
	if (!t.on) return true;

	const a = rgbOf(scene.colour);
	const b = rgbOf(t.colour);
	if (a && b) {
		const d = (a[0] - b[0]) ** 2 + (a[1] - b[1]) ** 2 + (a[2] - b[2]) ** 2;
		if (d > 40 * 40) return false;
	}
	if (scene.brightness != null && t.brightness != null &&
	    Math.abs(scene.brightness - t.brightness) > 8) return false;
	return true;
}

function rgbOf(hex) {
	const m = /^#?([0-9a-f]{6})$/i.exec(hex || '');
	if (!m) return null;
	const n = parseInt(m[1], 16);
	return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

// How long a scene somebody has just chosen outranks what the lamp looks like.
//
// It has to outlast the whole round trip, because every part of it is a moment when the lamp does
// not look like either scene: the press debounce (450 ms), the service call, the confirming poll the
// brain fires 700 ms later, the bulb's own fade, and — if that poll caught the fade halfway — the
// next ordinary poll up to five seconds after it. Nine seconds covers that with room to spare, and
// the cost of being generous is only that a scene changed from a phone during the window shows up
// late. The cost of being mean is the tile naming a scene nobody pressed.
const SCENE_HOLD_MS = 9000;

// The scene applies as you step onto it rather than waiting for a confirming press. Somebody doing
// this is standing in the room looking at the lamp; the light itself is the preview.
function stepScene(w, t, direction) {
	if (!t.scenes || !t.scenes.length) return;
	const at = (sceneCursor(t) + direction + t.scenes.length) % t.scenes.length;
	frame.scenes[w.entity] = { at, until: Date.now() + SCENE_HOLD_MS };

	const scene = t.scenes[at];
	// A whole scene, not half of one. Leaving the brightness at whatever the lamp currently reports
	// makes the overlaid tile a picture of no scene at all, and the next press — which reads the
	// tile, not the lamp — then steps from wherever that half-and-half happened to match.
	optimistic(w.entity, {
		colour: scene.colour || t.colour,
		brightness: scene.brightness != null ? scene.brightness : t.brightness,
		on: scene.turns_on,
		active: scene.turns_on,
		status: scene.turns_on ? 'on' : 'off',
		scene: scene.name,
	});
	queueCommand(w.entity, { entity: w.entity, action: 'activate_scene', mode: scene.entity }, 450,
		// A command that never happened should not go on being believed for the rest of the window
		// — unless somebody has stepped on since, in which case this failure is about a scene the
		// tile has already left and forgetting the newer choice would be the same bug again.
		() => {
			if ((frame.scenes[w.entity] || {}).at === at) delete frame.scenes[w.entity];
		});
}

function toggleFocused() {
	const target = focused();
	if (!target) return;
	const { w, t } = target;

	if (t.domain === 'climate') {
		const goingOff = t.mode !== 'off';
		optimistic(w.entity, {
			mode: goingOff ? 'off' : 'heat',
			status: goingOff ? 'off' : 'idle',
			active: false,
		});
	} else {
		const on = !t.on;
		optimistic(w.entity, { on, active: on, status: on ? 'on' : 'off' });
		// Switching the lamp is not stepping through its scenes, so the frame stops asserting which
		// scene it is in. Otherwise a tile held from an earlier press draws a lit bulb over a lamp
		// somebody has just turned off.
		delete frame.scenes[w.entity];
	}
	// A toggle is one press with one meaning, so it goes out at once rather than being debounced
	// like a value somebody is dialling in.
	queueCommand(w.entity, { entity: w.entity, action: 'toggle' }, 0);
}

// ---- what to do about this photograph ------------------------------------
//
// The centre key used to pause. Pausing is a thing a slideshow does; it is not a thing anybody
// reaches for a remote to ask for. What people actually want, sitting in front of a photograph they
// have an opinion about, is to say the opinion — so the centre key opens a short menu instead, and
// pausing lives in it.

const MENU = [
	{ id: 'like', label: 'Like', glyph: '♥',
	  hint: 'remembered; nothing else, for now' },
	{ id: 'dislike', label: 'Never again', glyph: '⊘',
	  hint: 'off every frame in the house, immediately' },
	{ id: 'faces', label: 'Never this face', glyph: '☻',
	  hint: 'pick somebody in the photograph', needsFaces: true },
	{ id: 'pause', label: 'Pause', glyph: '❙❙', hint: 'hold this photograph' },
];

// Everybody Immich recognised in what is on screen, both halves of a pair. Unclustered faces are
// left out: there is nobody to ban, only a rectangle.
function peopleOnScreen() {
	const slot = frame.current;
	if (!slot) return [];
	const seen = new Set();
	const out = [];
	for (const [pane, photo] of [[0, slot], [1, slot.companion]]) {
		for (const f of (photo && photo.faces) || []) {
			if (!f.person || seen.has(f.person)) continue;
			seen.add(f.person);
			out.push({ ...f, pane, panes: slot.companion ? 2 : 1 });
		}
	}
	// Biggest first, because the person a photograph is *of* is the one to reach for.
	return out.sort((a, b) => b.area - a.area);
}

function openMenu() {
	if (!frame.current) return;
	frame.menu = { at: 0, items: MENU.filter((m) => !m.needsFaces || peopleOnScreen().length) };
	renderMenu();
	host('setInteractive', true);
	nudgeIdle(exitOverlays);
}

function closeMenu() {
	frame.menu = null;
	$('frame-menu').classList.remove('on');
	$('frame-faces').classList.remove('on');
	clearTimeout(frame.idle);
	if (!frame.interactive) host('setInteractive', false);
}

function menuKey(name) {
	nudgeIdle(exitOverlays);
	// Picking a face is a second level, because a photograph usually has more than one person in it
	// and "which of them" cannot be a list item.
	if (frame.menu.faces) return faceKey(name);

	const n = frame.menu.items.length;
	switch (name) {
		case 'up': frame.menu.at = (frame.menu.at + n - 1) % n; break;
		case 'down': frame.menu.at = (frame.menu.at + 1) % n; break;
		case 'back': closeMenu(); return true;
		case 'ok': return chooseMenu();
		default: return true;
	}
	renderMenu();
	return true;
}

// The face selector. Left and right walk the people in the photograph, each highlighted where they
// actually are in it — a list of names would make somebody match names to faces themselves, which
// is the work the picture is already doing.
function faceKey(name) {
	const faces = frame.menu.faces;
	switch (name) {
		case 'left': frame.menu.face = (frame.menu.face + faces.length - 1) % faces.length; break;
		case 'right': frame.menu.face = (frame.menu.face + 1) % faces.length; break;
		case 'up': case 'down': break;
		case 'back':
			frame.menu.faces = null;
			renderMenu();
			return true;
		case 'ok': return chooseFace();
	}
	renderFaces();
	return true;
}

function chooseFace() {
	const who = frame.menu.faces[frame.menu.face];
	api('/api/people/weight', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ person: who.person, weight: 0 }),
	}).catch((err) => console.warn('face weight failed', err));

	closeMenu();
	// Deliberately not advancing: everything with them in it is on its way out, which is most of
	// the reason to have pressed this, so the batch in hand is stale rather than merely one short.
	// The re-plan the brain is about to announce is the move — making one here as well would show a
	// photograph from the old batch on the way past, and it might well be another of them.
	return true;
}

function chooseMenu() {
	const item = frame.menu.items[frame.menu.at];
	if (item.id === 'faces') {
		frame.menu.faces = peopleOnScreen();
		frame.menu.face = 0;
		renderFaces();
		return true;
	}
	if (item.id === 'pause') {
		closeMenu();
		framePause();
		return true;
	}

	const slot = frame.current;
	// Pressing the same verdict again takes it back. A remote has no other way to undo, and a
	// dislike that cannot be undone is a dislike people are careful about pressing.
	const already = frame.verdicts[slot.asset_id] === item.id;
	const verdict = already ? 'none' : item.id;
	frame.verdicts[slot.asset_id] = already ? null : item.id;

	api('/api/verdict', {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ asset_id: slot.asset_id, verdict }),
	}).catch((err) => console.warn('verdict failed', err));

	closeMenu();
	// A photograph just thrown out should not still be on the wall while the frame congratulates
	// itself. Move on; a like has no reason to disturb anything.
	//
	// The brain also tells every screen to re-plan, and this screen has to ignore its own echo:
	// obeying it would move twice — once to the next photograph, and again to the first of the new
	// batch a moment later, which is the flicker of a picture nobody chose. The rest of this batch
	// is unaffected by one photograph leaving the pool, so there is nothing to re-plan for.
	if (verdict === 'dislike') {
		frame.ignoreSelection = Date.now() + 5000;
		frameNext(1);
	}
	return true;
}

function renderMenu() {
	const el = $('frame-menu');
	$('frame-faces').classList.remove('on');
	const held = frame.verdicts[frame.current.asset_id];
	el.innerHTML = frame.menu.items.map((item, i) => `
		<div class="item ${i === frame.menu.at ? 'on' : ''} ${held === item.id ? 'held' : ''}">
			<span class="glyph">${item.glyph}</span>
			<span class="what"><b>${escapeHTML(held === item.id ? 'Undo ' + item.label.toLowerCase()
			                                                    : item.label)}</b>
				<i>${escapeHTML(item.hint)}</i></span>
		</div>`).join('');
	el.classList.add('on');
}

// The selector draws each person where they are in the photograph rather than in a list, so
// choosing is looking rather than matching names to faces.
function renderFaces() {
	const faces = frame.menu.faces;
	$('frame-menu').classList.remove('on');

	const el = $('frame-faces');
	el.innerHTML = faces.map((f, i) => {
		// The box is a fraction of its own photograph, which on a pair occupies half the screen.
		const width = 100 / f.panes;
		const left = f.pane * width + f.x * width;
		return `<div class="ring ${i === frame.menu.face ? 'on' : ''}"
			style="left:${left}%;top:${f.y * 100}%;width:${f.w * width}%;height:${f.h * 100}%">
			<span class="who">${escapeHTML(f.name || 'unnamed')}</span>
		</div>`;
	}).join('') +
		`<div class="face-hint"><b>←→</b> choose · <b>OK</b> never show
			${escapeHTML(faces[frame.menu.face].name || 'this face')} · <b>Back</b> return</div>`;
	el.classList.add('on');
}

// ---- the filmstrip -------------------------------------------------------
//
// What else was there. The slideshow is a curated sequence drawn from everywhere; this is the album
// the photograph came from, in the order it happened — including every burst frame the clustering
// collapsed into one slot, which is the only place they can be seen at all.
//
// It browses the source, not the plan: the arrows move along the afternoon rather than to whatever
// the sampler picked next.

async function openStrip() {
	const slot = frame.current;
	if (!slot || !slot.source_key) return false;

	let data;
	try {
		data = await api(`/api/strip?source=${encodeURIComponent(slot.source_key)}` +
		                 `&asset_id=${encodeURIComponent(slot.asset_id)}&n=40`);
	} catch {
		return false;
	}
	if (!data.frames.length) return false;

	// The slideshow holds still while somebody is reading along a shelf. Elsewhere it deliberately
	// keeps running — but here the photograph on screen *is* what the pad is moving, and having it
	// change underneath would make the strip impossible to use.
	// The slideshow's clock stops — the pad is now moving what is on screen — but the photograph
	// itself is untouched. It was already being shown; a strip sliding up from the bottom is no
	// reason to start it again.
	clearTimeout(frame.timer);
	frame.strip = { frames: data.frames, at: data.at, from: frame.i };
	$('frame').classList.add('browsing');
	buildStrip();
	renderStrip(false);
	host('setInteractive', true);
	nudgeIdle(exitOverlays);
	return true;
}

function closeStrip() {
	if (!frame.strip) return;

	const from = frame.strip.from;
	const chosen = frame.strip.frames[frame.strip.at];
	frame.strip = null;
	clearTimeout(frame.stripRender);
	$('frame-strip').classList.remove('on');
	$('frame').classList.remove('browsing');
	clearTimeout(frame.idle);
	if (!frame.interactive) host('setInteractive', false);

	// The photograph somebody stopped on gets a turn of its own, as though the slideshow had chosen
	// it — a full dwell, its own caption, and the next slot after it is the one that was coming
	// anyway. Ending a deliberate act by snapping back to what was on screen before would throw
	// away the only thing the viewer actually did.
	//
	// It is spliced into the plan rather than shown outside it, so everything downstream — the
	// dwell timer, the prefetch of the next photograph, what the menu acts on — needs no notion of
	// a frame that is on screen without being in the plan.
	const moved = chosen && frame.slots[from] && chosen.asset_id !== frame.slots[from].asset_id;
	if (moved) {
		frame.slots.splice(from + 1, 0, { ...chosen, pool: frame.slots[from].pool, why: {} });
		if (chosen.verdict) frame.verdicts[chosen.asset_id] = chosen.verdict;
		// It was displayed, and history records what was displayed.
		reportShown(chosen);
	}

	// Whatever is on the wall stays on the wall. Having moved, that photograph is now the slot the
	// slideshow is showing and its turn starts here; having not, the original simply gets its clock
	// back. Either way nothing is redrawn — the strip was a control, and controls do not repaint the
	// thing they control on their way out.
	frame.i = moved ? from + 1 : from;
	armDwell();
}

function stripKey(name) {
	nudgeIdle(exitOverlays);
	const strip = frame.strip;
	switch (name) {
		case 'left': strip.at = Math.max(0, strip.at - 1); break;
		case 'right': strip.at = Math.min(strip.frames.length - 1, strip.at + 1); break;
		// Every way out somebody might reach for: the key that opened it, the one above it, the one
		// that means yes and the one that means no.
		case 'up': case 'down': case 'ok': case 'back': closeStrip(); return true;
		default: return true;
	}
	renderStrip();
	return true;
}

// Built once, when the strip opens.
//
// Rebuilding it on every press was the obvious thing and it was wrong twice over: replacing the
// markup resets the rail's scroll position to zero, so each smooth scroll then animated all the way
// back from the first thumbnail — one step of the pad looked like ten — and every thumbnail was
// re-fetched on every keypress into the bargain.
function buildStrip() {
	const strip = frame.strip;
	// Each cell is given its shape up front. Without it the width is `auto` and therefore zero until
	// that thumbnail has loaded, so the first centring measures a rail that is still collapsing —
	// aims short, and then jumps once the images arrive. The plan already knows every photograph's
	// dimensions; there is no reason to wait for the bytes to find out.
	$('frame-strip').innerHTML =
		`<div class="rail">${strip.frames.map((f) =>
			`<img class="cell" loading="lazy" decoding="async"
			      style="aspect-ratio:${f.width || 3}/${f.height || 2}"
			      src="${f.media.thumbnail}" alt="">`).join('')}</div>
		 <div class="strip-meta"></div>`;
	$('frame-strip').classList.add('on');
}

function renderStrip(animate = true) {
	const strip = frame.strip;
	const el = $('frame-strip');

	const at = strip.frames[strip.at];

	// Shown exactly as the slideshow would show it — filled, panned, biased at its faces. Browsing
	// is not a different way of looking at a photograph, it is looking at the photographs in a
	// different order; a frame that looked one way here and another way a moment later would be the
	// interface disagreeing with itself.
	//
	// The rail answers the key immediately and the photograph catches up when the hand stops. Each
	// big frame is a preview-sized image fetched, decoded and cross-faded across two full-screen
	// layers; holding the arrow otherwise starts one per press and the television spends the whole
	// sweep compositing pictures nobody looked at.
	clearTimeout(frame.stripRender);
	// Only when it is not already the photograph on the wall. Re-rendering what is already there
	// would restart its pan for no reason anybody asked for — which is precisely what opening and
	// closing the strip must not do.
	if (frame.current && at.asset_id === frame.current.asset_id) {
		return updateRail(el, strip, at, animate);
	}
	const show = () => frameRender(at);
	if (animate) frame.stripRender = setTimeout(show, 180);
	else show();

	updateRail(el, strip, at, animate);
}

function updateRail(el, strip, at, animate) {
	const cells = el.querySelectorAll('.cell');
	cells.forEach((cell, i) => cell.classList.toggle('on', i === strip.at));

	el.querySelector('.strip-meta').textContent =
		`${at.source} · ${strip.at + 1} of ${strip.frames.length} · ` +
		String(at.taken_at || '').slice(0, 10);

	// Centre the selection by scrolling the rail itself. scrollIntoView would do it, but on a nested
	// scroller it is also entitled to move the page, and a full-screen player has nowhere to go.
	const rail = el.querySelector('.rail');
	const cell = cells[strip.at];
	if (rail && cell) {
		rail.scrollTo({
			left: cell.offsetLeft - rail.clientWidth / 2 + cell.clientWidth / 2,
			// Opening is not a movement anybody made, so it arrives already centred rather than
			// sliding there from the start of the album.
			behavior: animate ? 'smooth' : 'auto',
		});
	}
}

// Both overlays share one idle timer, and leaving means leaving whichever is open.
function exitOverlays() {
	if (frame.menu) closeMenu();
	if (frame.strip) closeStrip();
	leaveFocus();
}

// The Android shell, when there is one. It needs to know whether the page is using the pad, so that
// Back can mean "leave the widgets" here and "leave the screensaver" everywhere else.
function host(method, ...args) {
	try {
		const bridge = window.ChromatropeHost;
		if (bridge && typeof bridge[method] === 'function') bridge[method](...args);
	} catch { /* running in a plain browser */ }
}

function formatDate(iso) {
	return new Date(iso).toLocaleDateString([], { year: 'numeric', month: 'long', day: 'numeric' });
}

// A keyboard is a remote with more buttons. Mapping it onto the same five names means the
// interaction can be developed and argued about in a browser rather than only on a television.
const KEY_NAMES = {
	ArrowUp: 'up', ArrowDown: 'down', ArrowLeft: 'left', ArrowRight: 'right',
	Enter: 'ok', ' ': 'ok', Escape: 'back', Backspace: 'back',
};

document.addEventListener('keydown', (e) => {
	if (!frame.on) {
		if (e.key === 'f' && e.target.tagName !== 'INPUT') frameStart().catch(() => {});
		return;
	}
	const name = KEY_NAMES[e.key];
	if (!name) return;
	e.preventDefault();
	if (frameKey(name)) return;
	// Unused, which for Back means leaving — the console has something to go back to.
	if (name === 'back') frameStop();
});

// Kiosk: the player alone. Set by the document rather than sniffed from the URL — the page a
// television loads and the page a person tunes settings on are two different documents now, and
// which one is running should not be a deduction.
const kiosk = window.CHROMA_KIOSK === true;

// The console reaches in here to preview settings it has not saved yet. A hook rather than a call
// into the console's own code, so the player has nothing to import and /frame has nothing missing.
window.frameOverrides = null;

if (kiosk) {
	frameStart().catch(() => {
		// Nothing on a television can be done about this. Try again rather than paint an error on
		// a wall: the brain is on a server that gets rebooted.
		setTimeout(() => frameStart().catch(() => {}), 15000);
	});
}
