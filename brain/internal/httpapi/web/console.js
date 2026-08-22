// The console: everything the admin UI does.
//
// Loads after common.js and player.js and depends on both — the preview tab is the real player
// running the real plan, which is what makes tuning in a browser mean anything about a television.
// The dependency is one-way: player.js has never heard of this file.

// Must match the .card .frame aspect-ratio in the stylesheet.
const CARD_ASPECT = 4 / 3;

// Map a rectangle given in fractions of the whole image onto an element showing a centre crop of it
// (object-fit: cover). Returns null when the image aspect is unknown.
function coverRect(f, imageAspect, frameAspect) {
	if (!isFinite(imageAspect) || imageAspect <= 0) return null;
	let { x, y, w, h } = f;
	if (imageAspect > frameAspect) {
		// Wider than the frame: sides are cropped.
		const visible = frameAspect / imageAspect;
		const off = (1 - visible) / 2;
		x = (x - off) / visible;
		w = w / visible;
	} else {
		// Taller than the frame: top and bottom are cropped — the portrait case.
		const visible = imageAspect / frameAspect;
		const off = (1 - visible) / 2;
		y = (y - off) / visible;
		h = h / visible;
	}
	return { x, y, w, h };
}
const state = { settings: null, tab: 'plan', mediaOK: false, busy: false };

const KNOBS = [
	{ id: 'burst_gap',         kind: 'seconds' },
	{ id: 'burst_max_span',    kind: 'seconds' },
	{ id: 'burst_max_photos',  kind: 'int' },
	{ id: 'size_exponent',     kind: 'float'   },
	{ id: 'event_damping',     kind: 'float'   },
	{ id: 'event_spread_days', kind: 'int', unit: ' d' },
	{ id: 'history_window',    kind: 'hours'   },
	{ id: 'max_distance',      kind: 'float', path: ['diversity', 'max_distance'] },
	{ id: 'face_balance',      kind: 'float', label: (v) => (v === 0 ? 'off' : v.toFixed(2)) },
	{ id: 'min_rating',        kind: 'int', path: ['sources', 'min_rating'],
	  label: (v) => v + '★' },
	{ id: 'recent',            kind: 'int', path: ['sources', 'recent'],
	  label: (v) => (v === 0 ? 'off' : v) },
];


function notice(msg, isError) {
	$('notices').innerHTML = msg
		? `<div class="notice${isError ? ' err' : ''}">${escapeHTML(msg)}</div>` : '';
}


// Durations travel as Go duration strings ("2m", "72h0m0s"), so the sliders work in plain seconds
// and hours and convert at the edges rather than parsing anything clever.

function humanSeconds(sec) {
	if (sec === 0) return 'off';
	if (sec < 60) return sec + 's';
	if (sec < 3600) return (sec / 60) + 'm';
	return (sec / 3600) + 'h';
}

function knobValue(k) {
	const el = $(k.id);
	const raw = parseFloat(el.value);
	if (k.kind === 'seconds') return { store: raw + 's', label: humanSeconds(raw) };
	if (k.kind === 'hours') return { store: raw + 'h', label: raw === 0 ? 'off' : raw + 'h' };
	if (k.kind === 'int') {
		const n = Math.round(raw);
		return { store: n, label: k.label ? k.label(n) : n + (k.unit || '') };
	}
	return { store: raw, label: k.label ? k.label(raw) : raw.toFixed(2) };
}

function readSettings() {
	const s = structuredClone(state.settings);
	for (const k of KNOBS) {
		const { store } = knobValue(k);
		if (k.path) s[k.path[0]][k.path[1]] = store;
		else s[k.id] = store;
	}
	s.exempt_album_pattern = $('exempt_album_pattern').value;
	s.diversity.enabled = $('diversity_enabled').checked;
	s.sources.use_albums = $('use_albums').checked;
	s.sources.favorites = $('favorites').checked;
	s.sources.rated = $('rated').checked;
	s.sources.recent_by = $('recent_by').value;
	s.sources.exclude_duplicates = $('exclude_duplicates').checked;
	s.sources.exclude_screenshots = $('exclude_screenshots').checked;
	// An empty list means "every album", which is also what the picker shows when nothing has been
	// deselected — so only send ids once a choice has actually been made.
	if (state.albumSelection) {
		s.sources.album_ids = state.albumSelection.all ? [] : [...state.albumSelection.ids];
	}
	if (state.albumWeights) s.album_weights = state.albumWeights;
	if (state.faceWeights) s.face_weights = state.faceWeights;
	return s;
}

function writeSettings(s) {
	state.settings = s;
	for (const k of KNOBS) {
		const value = k.path ? s[k.path[0]][k.path[1]] : s[k.id];
		const el = $(k.id);
		if (k.kind === 'seconds') el.value = parseDuration(value);
		else if (k.kind === 'hours') el.value = parseDuration(value) / 3600;
		else el.value = value;
		syncLabel(k);
	}
	$('exempt_album_pattern').value = s.exempt_album_pattern || '';
	$('diversity_enabled').checked = s.diversity.enabled !== false;
	$('use_albums').checked = s.sources.use_albums !== false;
	$('favorites').checked = !!s.sources.favorites;
	$('rated').checked = !!s.sources.rated;
	$('recent_by').value = s.sources.recent_by || 'taken';
	$('exclude_duplicates').checked = s.sources.exclude_duplicates !== false;
	$('exclude_screenshots').checked = s.sources.exclude_screenshots !== false;
	const chosen = (s.sources.album_ids || []).length;
	$('albums-summary').textContent = chosen ? `${chosen} albums chosen` : 'every album';
}

function syncLabel(k) {
	const el = $(k.id + '-v');
	if (el) el.textContent = knobValue(k).label;
}

const FRAME_KNOBS = [
	{ id: 'dwell', kind: 'seconds' },
	{ id: 'motion_amount', kind: 'float' },
	{ id: 'face_bias_window', kind: 'float' },
	{ id: 'drift_amplitude', kind: 'int', unit: ' px' },
	{ id: 'widget_background', kind: 'float', label: (v) => (v === 0 ? 'none' : v.toFixed(2)) },
	{ id: 'edge_margin', kind: 'float', label: (v) => v.toFixed(2) + '%' },
	{ id: 'pan_max_upscale', kind: 'float', label: (v) => (v === 0 ? 'no limit' : v.toFixed(1) + '×') },
	{ id: 'pan_min_width', kind: 'float', label: (v) => Math.round(v * 100) + '%' },
	{ id: 'pair_min_distance', kind: 'float',
	  label: (v) => (v === 0 ? 'off' : v.toFixed(2)) },
	{ id: 'pair_portraits', kind: 'float',
	  label: (v) => (v === 0 ? 'never' : v === 1 ? 'always' : Math.round(v * 100) + '%') },
];

// What each renderer does not draw.
//
// The brain decides this — config.EngineOmits — and a test compares the two lists, because a console
// that quietly disagrees with the brain about what a screen will show is worse than one that says
// nothing at all. Mirrored here rather than fetched because it is four words that change when the
// native renderer grows, not per-request data.
const ENGINE_OMITS = { web: [], native: ['climate', 'light', 'entity', 'panel'] };

// Read from the control rather than from the saved frame: the overlay tab has to warn about the
// renderer somebody has just chosen, not the one that was last written down.
function engineOmits() {
	const el = $('engine');
	return ENGINE_OMITS[el ? el.value : 'web'] || [];
}

function writeFrame(f) {
	state.frame = f;
	$('engine').value = f.engine || 'web';
	syncEngineHint();
	$('dwell').value = parseDuration(f.dwell);
	$('motion_amount').value = f.motion_amount;
	$('fit').value = f.fit || 'auto';
	$('face_bias').value = typeof f.face_bias === 'string' ? f.face_bias : (f.face_bias ? 'end' : 'off');
	$('face_bias_window').value = f.face_bias_window ?? 0.55;
	$('overlay_drift').checked = f.overlay_drift !== false;
	$('drift_amplitude').value = f.drift_amplitude ?? 24;
	$('widget_background').value = f.widget_background ?? 0;
	$('edge_margin').value = f.edge_margin ?? 2.5;
	$('pan_max_upscale').value = f.pan_max_upscale ?? 1.5;
	$('pan_min_width').value = f.pan_min_width ?? 0.55;
	$('pair_portraits').value = f.pair_portraits ?? 0.5;
	$('pair_mode').value = f.pair_mode || 'needed';
	$('pair_from_burst').checked = f.pair_from_burst !== false;
	$('pair_min_distance').value = f.pair_min_distance ?? 0.15;
	$('pair_reach').value = f.pair_reach || 'near';
	FRAME_KNOBS.forEach(syncLabel);
}

// Only a television has a choice to make here, so the hint says so rather than leaving somebody in
// a browser wondering why nothing happened when they changed it.
function syncEngineHint() {
	const engine = $('engine').value;
	const omitted = ENGINE_OMITS[engine] || [];
	$('engine-hint').innerHTML = engine === 'web'
		? 'The player embedded in this brain, and the whole of it. Deploying the brain deploys it. '
		+ 'Leave this alone unless a particular screen cannot keep up.'
		: '<b>A fallback, for screens a WebView is too heavy for.</b> The television client draws '
		+ 'the photographs itself, and draws less: no ' + omitted.join(', ') + ' widgets and no '
		+ 'filmstrip.'
		+ '<br>A browser ignores this and always uses the web player; a device can pin itself with '
		+ '<code>-e engine web</code>.';
	// Placing a widget the current renderer will not draw is worth knowing while placing it.
	if (state.tab === 'overlay') showOverlay().catch(() => {});
}

function readFrame() {
	const f = structuredClone(state.frame);
	f.engine = $('engine').value;
	f.dwell = Math.round(parseFloat($('dwell').value)) + 's';
	f.motion_amount = parseFloat($('motion_amount').value);
	f.fit = $('fit').value;
	f.face_bias = $('face_bias').value;
	f.face_bias_window = parseFloat($('face_bias_window').value);
	f.overlay_drift = $('overlay_drift').checked;
	// The overlay tab edits state.frame directly, so its widgets and caption flags are already
	// here — read them back rather than from controls that may not be on screen.
	f.widgets = state.frame.widgets;
	f.show_source = state.frame.show_source;
	f.show_date = state.frame.show_date;
	f.show_place = state.frame.show_place;
	f.drift_amplitude = parseFloat($('drift_amplitude').value);
	f.widget_background = parseFloat($('widget_background').value);
	f.edge_margin = parseFloat($('edge_margin').value);
	f.pan_max_upscale = parseFloat($('pan_max_upscale').value);
	f.pan_min_width = parseFloat($('pan_min_width').value);
	f.pair_portraits = parseFloat($('pair_portraits').value);
	f.pair_mode = $('pair_mode').value;
	f.pair_from_burst = $('pair_from_burst').checked;
	f.pair_min_distance = parseFloat($('pair_min_distance').value);
	f.pair_reach = $('pair_reach').value;
	return f;
}

async function loadStatus() {
	const s = await api('/api/status');
	state.status = s;
	state.mediaOK = s.media.disk || s.media.api;
	const who = s.all_users ? 'everyone' : (s.viewers.join(', ') || 'nobody');
	$('status').innerHTML = `
		<span>showing <b>${escapeHTML(who)}</b></span>
		<span><b>${s.pool_assets.toLocaleString()}</b> photos in <b>${s.albums}</b> albums</span>
		<span><b>${s.portraits.toLocaleString()}</b> portraits</span>
		<span>history: <b>${s.history.plays.toLocaleString()}</b> plays on <b>${s.history.devices}</b> devices</span>
		${(s.screens || []).map((sc) =>
			`<span title="what the page believes it has to draw on">${escapeHTML(sc.device)}:
			<b>${sc.width}×${sc.height}</b> css ·
			<b>${sc.physical_width}×${sc.physical_height}</b> px</span>`).join('')}`;
	if (!state.mediaOK) {
		notice('No media transport: previews fall back to placeholders. Mount Immich\'s volume ' +
		       'and set immich.media_root (sidecar), or configure immich.api.* to fetch over HTTP.');
	}
}

async function showPlan() {
	const plan = await api('/api/plan?n=24');
	const d = plan.diagnostics;
	const t = d.timings_ms;

	state.plan = plan;
	const cards = plan.slots.map((slot, i) => {
		const shape = slot.portrait ? 'portrait' : (slot.width ? 'landscape' : 'unknown shape');
		const place = [slot.city, slot.country].filter(Boolean).join(', ');
		const img = state.mediaOK
			? `<img loading="lazy" src="${slot.media.thumbnail}" alt="">`
			: `<div class="missing">no media<br>${escapeHTML(slot.asset_id.slice(0, 8))}</div>`;
		// Face rectangles are drawn over the crop to make the coordinate-frame normalisation
		// visible: if boxes ever drift to the top-left, the wrong frame is being divided by.
		//
		// They are fractions of the whole photo, but the thumbnail is object-fit: cover — so the
		// element shows a centre crop of it. Mapping fractions straight onto the element would put
		// every box in the wrong place, worst of all on portraits, where cover discards most of the
		// height. So undo the crop analytically; the photo's own aspect is already in the plan, no
		// waiting for the image to load.
		const faces = (slot.faces || []).map((f) => {
			const r = coverRect(f, slot.width / slot.height, CARD_ASPECT);
			if (!r) return '';
			return `<div class="face" style="left:${r.x * 100}%;top:${r.y * 100}%;` +
			       `width:${r.w * 100}%;height:${r.h * 100}%"></div>`;
		}).join('');
		// What filling a television would cost this photograph. Shown only when it is being
		// enlarged at all, because the answer for most of the library is "it is being reduced".
		const up = fillUpscale(slot);
		const capped = up !== null && up > (state.frame ? state.frame.pan_max_upscale ?? 1.5 : 1.5);
		return `<div class="card" data-plan-slot="${i}">
			<div class="frame">${img}${faces}
				${slot.burst > 1 ? `<div class="badge">1 of ${slot.burst}</div>` : ''}
				${slot.companion ? '<div class="badge right" style="right:6px;top:28px">pair</div>' : ''}
				${slot.pool !== 'album' ? `<div class="badge right">${escapeHTML(slot.pool)}</div>` : ''}
				${up !== null && up > 1 ? `<div class="badge soft${capped ? ' over' : ''}"
					title="enlargement needed to fill the screen">${up.toFixed(1)}×</div>` : ''}
			</div>
			<div class="meta">
				<div class="src" title="${escapeHTML(slot.source)}">${escapeHTML(slot.source)}</div>
				<div class="sub">
					<span>${slot.taken_at.slice(0, 10)}</span>
					<span>${escapeHTML(place || shape)}</span>
				</div>
			</div>
		</div>`;
	}).join('');

	$('panel').innerHTML = `
		<div class="diag">
			<span><b>${d.distinct_sources}</b> sources in ${plan.slots.length} slots</span>
			<span><b>${d.moments.toLocaleString()}</b> moments from ${d.pool_assets.toLocaleString()} photos</span>
			<span>vetoed <b>${d.excluded_recent}</b> of ${d.pool_assets.toLocaleString()} as recently
			      shown, <b>${d.excluded_similar}</b> as look-alikes</span>
			<span>dropped <b>${d.dropped_duplicates}</b> duplicates, <b>${d.dropped_screenshots}</b> screenshots</span>
			<span><b>${d.paired || 0}</b> paired${d.paired_for_fit
				? `, <b>${d.paired_for_fit}</b> because one would not have filled the screen` : ''}</span>
			<span>${t.total} ms (library ${t.library}, similarity ${t.similarity}, draw ${t.draw})</span>
		</div>
		<div class="grid">${cards}</div>
		<div id="why"></div>`;
}

// How much a screen would have to enlarge this photograph to fill itself. Measured against a real
// screen when one has reported its size, because the console is usually a laptop and the answer that
// matters is the television's.
function fillUpscale(slot) {
	if (!slot.width || !slot.height) return null;
	const screen = (state.status && state.status.screens && state.status.screens[0]) || null;
	const w = screen ? screen.physical_width : 1920;
	const h = screen ? screen.physical_height : 1080;

	const imgAspect = slot.width / slot.height;
	const frameAspect = w / h;
	const cover = imgAspect > frameAspect ? imgAspect / frameAspect : frameAspect / imgAspect;
	const fitted = imgAspect > frameAspect ? w / slot.width : h / slot.height;
	return fitted * cover;
}

// Why a slot happened. The share says how often that source comes up at all; the passed list is
// what the sampler drew and put back on the way here — which is usually the actual answer to
// "why this one again".
function explain(index) {
	const slot = state.plan.slots[index];
	const w = slot.why || {};
	const passed = (w.passed || []).map((p) =>
		`<li>passed over <b>${escapeHTML(p.source)}</b> — ${escapeHTML(p.reason)}</li>`).join('');

	$('why').innerHTML = `
		<div class="notice">
			<b>${escapeHTML(slot.source)}</b> — ${(w.source_share * 100).toFixed(2)}% of the draw
			${w.burst > 1 ? `, standing in for ${w.burst} frames of that moment` : ''}
			${w.forced ? ', <b>forced</b>: nothing acceptable was left after twelve tries' : ''}
			${passed ? `<ul style="margin:6px 0 0 18px">${passed}</ul>`
			         : '<div class="hint">drawn first time, nothing was turned down</div>'}
			<div class="hint">${slot.width}×${slot.height} · ${slot.taken_at.slice(0, 10)}
			${slot.faces ? ` · ${slot.faces.length} face(s)` : ''} · ${escapeHTML(slot.asset_id)}</div>
		</div>`;
	$('why').scrollIntoView({ behavior: 'smooth', block: 'nearest' });
}

// The album picker. Selection lives in state until saved, so a click does not cost a re-plan of a
// twenty-thousand-photo library.
async function showAlbums() {
	// Immich orders albums by their newest photo, and the brain returns them that way. A picker
	// that sorted differently would make people hunt for an album they had just been looking at.
	const albums = await api('/api/albums');
	if (!state.albumSelection) {
		const chosen = (state.settings.sources.album_ids || []);
		state.albumSelection = {
			all: chosen.length === 0,
			ids: new Set(chosen.length ? chosen : albums.map((a) => a.id)),
		};
	}
	const sel = state.albumSelection;

	// Manual multipliers live alongside the selection until Save, like the ticks do.
	if (!state.albumWeights) state.albumWeights = { ...(state.settings.album_weights || {}) };
	const cards = albums.map((a) => {
		const on = sel.ids.has(a.id);
		const boost = state.albumWeights[a.id] ?? 1;
		const cover = a.cover
			? `<img loading="lazy" src="${a.cover}" alt="">`
			: '';
		return `<label class="album ${on ? 'on' : ''}" data-album-card="${a.id}">
			<input type="checkbox" data-album="${a.id}" ${on ? 'checked' : ''}>
			<span class="tick"></span>
			<div class="cover">${cover}</div>
			<div class="who">
				<div class="n" title="${escapeHTML(a.name)}">${escapeHTML(a.name)}</div>
				<div class="s">
					<span>${a.assets.toLocaleString()} photos</span>
					<span>${a.latest ? a.latest.slice(0, 7) : ''}</span>
				</div>
			</div>
			<div class="boost" title="Airtime multiplier: 1 leaves the computed weight alone, 0 never shows it">
				<span>airtime ×</span>
				<input class="boost-input ${boost !== 1 ? 'tuned' : ''}" type="number"
				       min="0" max="10" step="0.1" data-boost="${a.id}" value="${boost}">
			</div>
		</label>`;
	}).join('');

	$('panel').innerHTML = `
		<div class="diag">
			<span id="album-count"><b>${sel.ids.size}</b> of ${albums.length} albums</span>
			<span><button class="ghost" id="album-all">Select all</button>
			      <button class="ghost" id="album-none">Select none</button></span>
			<span><input type="text" id="album-filter" placeholder="filter by name" style="width:200px"></span>
			<span>newest first · changes apply on Save</span>
		</div>
		<div class="albums" id="album-grid">${cards}</div>`;

	const refreshCount = () => {
		sel.all = sel.ids.size === albums.length;
		$('album-count').innerHTML = `<b>${sel.ids.size}</b> of ${albums.length} albums`;
	};
	const setAll = (want) => {
		albums.forEach((a) => (want ? sel.ids.add(a.id) : sel.ids.delete(a.id)));
		document.querySelectorAll('[data-album]').forEach((c) => { c.checked = want; });
		document.querySelectorAll('[data-album-card]').forEach((c) => c.classList.toggle('on', want));
		refreshCount();
	};

	$('album-grid').addEventListener('change', (e) => {
		const id = e.target.dataset.album;
		if (!id) return;
		e.target.checked ? sel.ids.add(id) : sel.ids.delete(id);
		e.target.closest('[data-album-card]').classList.toggle('on', e.target.checked);
		refreshCount();
	});
	// An input inside the card's <label> would otherwise toggle the album on every click.
	$('album-grid').addEventListener('click', (e) => {
		if (e.target.dataset.boost) e.preventDefault();
	});
	$('album-all').addEventListener('click', () => setAll(true));
	$('album-none').addEventListener('click', () => setAll(false));
	$('album-filter').addEventListener('input', (e) => {
		const q = e.target.value.toLowerCase();
		document.querySelectorAll('[data-album-card]').forEach((card) => {
			const name = card.querySelector('.n').textContent.toLowerCase();
			card.style.display = name.includes(q) ? '' : 'none';
		});
	});
}

// The overlay layout, arranged as the screen is: four corners, each holding a column of widgets in
// the order they will stack. A corner is not a slot — three radiators are three tiles, and making
// somebody choose which one a corner may show is a shortage rather than a layout.
const WIDGET_TYPES = [
	['caption', 'Photo caption'],
	['clock', 'Clock'],
	['date', 'Date'],
	['climate', 'Thermostat'],
	['light', 'Light'],
	['entity', 'Home Assistant value'],
	['panel', 'Grafana panel'],
];

// Which entity domains each widget type can show. A thermostat tile pointed at a light draws
// nothing and says nothing about why, so the picker never offers the combination.
const WIDGET_DOMAINS = {
	climate: ['climate'],
	light: ['light', 'switch'],
	entity: null, // anything at all: a sensor is a number to look at
};

async function showOverlay() {
	const f = state.frame;
	f.widgets = f.widgets || [];
	await loadEntities();

	const addOptions = WIDGET_TYPES.map(([v, label]) =>
		`<option value="${v}">${label}</option>`).join('');

	const corner = (slot, title) => {
		const here = f.widgets.map((w, i) => [w, i]).filter(([w]) => w.slot === slot);
		const rows = here.map(([w, i], n) => widgetRow(w, i, n, here.length)).join('');
		return `<div class="corner ${slot}" data-slot="${slot}">
			<h3>${title}</h3>
			<div class="stack">${rows || '<div class="empty">nothing here</div>'}</div>
			<select class="add" data-add-widget>
				<option value="">+ add a widget…</option>${addOptions}
			</select>
		</div>`;
	};

	$('panel').innerHTML = `
		${hassPanel()}
		<div class="diag">
			<span>a corner holds as many widgets as you like, stacked in this order · applies on Save</span>
			<span>widget values come from the brain, so no screen holds a token</span>
			${engineOmits().length ? `<span class="warn">the native renderer is selected: it draws
				no ${engineOmits().join(', ')} widgets</span>` : ''}
			<span title="How opaque the panel behind every widget is. Nothing at all reads
			             beautifully over a dark sky and vanishes over a bright one.">backdrop
				<input class="boost-input" type="range" min="0" max="1" step="0.04"
				       data-backdrop value="${f.widget_background ?? 0}"
				       style="width:120px;vertical-align:middle">
				<b id="backdrop-v">${(f.widget_background ?? 0) === 0 ? 'none'
					: (f.widget_background).toFixed(2)}</b></span>
		</div>
		<div class="corners">
			${corner('top-left', 'Top left')}
			${corner('top-right', 'Top right')}
			${corner('bottom-left', 'Bottom left')}
			${corner('bottom-right', 'Bottom right')}
		</div>`;
}

function widgetRow(w, index, position, count) {
	const opts = WIDGET_TYPES.map(([v, label]) =>
		`<option value="${v}" ${w.type === v ? 'selected' : ''}>${label}</option>`).join('');
	// A tile the chosen renderer will not draw is worth knowing about while it is being placed,
	// rather than by counting the tiles on the wall afterwards.
	const undrawn = engineOmits().includes(w.type);
	return `<div class="wrow${undrawn ? ' undrawn' : ''}" data-widget-index="${index}">
		<div class="wtop">
			<select data-widget-type>${opts}</select>
			<button class="ghost mini" data-move="-1" ${position === 0 ? 'disabled' : ''}
			        title="move towards the corner">↑</button>
			<button class="ghost mini" data-move="1" ${position === count - 1 ? 'disabled' : ''}
			        title="move away from the corner">↓</button>
			<button class="ghost mini" data-remove title="remove">✕</button>
		</div>
		<div class="row"><span>size ×</span>
			<input class="boost-input" type="number" min="0.4" max="3" step="0.1"
			       data-widget-scale value="${w.scale || 1}"></div>
		${undrawn ? '<div class="hint">the native renderer does not draw this</div>' : ''}
		${widgetOptions(w, state.frame)}
	</div>`;
}

// Fields that only some widgets have: a clock has a format, a thermostat has an entity.
function widgetOptions(w, f) {
	switch (w.type) {
		case 'caption':
			return `<div class="opts">
				<label><input type="checkbox" data-caption="show_source" ${f.show_source !== false ? 'checked' : ''}> source</label>
				<label><input type="checkbox" data-caption="show_date" ${f.show_date !== false ? 'checked' : ''}> date</label>
				<label><input type="checkbox" data-caption="show_place" ${f.show_place !== false ? 'checked' : ''}> place</label>
			</div>`;
		case 'clock':
			return `<div class="row"><span>format</span><select data-widget-format>
				<option value="24h" ${w.format !== '12h' ? 'selected' : ''}>24-hour</option>
				<option value="12h" ${w.format === '12h' ? 'selected' : ''}>12-hour</option>
			</select></div>`;
		case 'date':
			return `<div class="row"><span>format</span><select data-widget-format>
				<option value="short" ${w.format !== 'long' ? 'selected' : ''}>Mon 3 Jun</option>
				<option value="long" ${w.format === 'long' ? 'selected' : ''}>Monday 3 June</option>
			</select></div>`;
		case 'climate':
		case 'light':
			return entityField(w) + arrowField(w) + `
				<div class="row"><span>label</span>
					<input type="text" data-widget-label placeholder="leave blank for its own name"
					       value="${escapeHTML(w.label || '')}"></div>`;
		case 'entity':
			return entityField(w) + `
				<div class="row"><span>label</span>
					<input type="text" data-widget-label placeholder="leave blank for its own name"
					       value="${escapeHTML(w.label || '')}"></div>`;
		case 'panel':
			return `<div class="row"><span>panel</span>
					<input type="text" data-widget-panel placeholder="configured panel name"
					       value="${escapeHTML(w.panel || '')}"></div>`;
		default:
			return '';
	}
}

// What left and right do to this widget. Per widget because the useful answer differs per device:
// a radiator wants its setpoint, a colour lamp wants its scenes, and an air conditioner somebody
// drives by preset wants neither. One global choice would be wrong on at least one tile in any real
// room.
const ARROW_ACTIONS = {
	climate: [
		['temperature', 'set the temperature'],
		['hvac_mode', 'cycle the mode'],
		['preset', 'cycle the preset'],
		['none', 'nothing'],
	],
	light: [
		['brightness', 'set the brightness'],
		['scene', 'step through its scenes'],
		['none', 'nothing'],
	],
};

function arrowField(w) {
	const choices = ARROW_ACTIONS[w.type];
	if (!choices) return '';
	const current = w.arrows || choices[0][0];
	const options = choices.map(([v, label]) =>
		`<option value="${v}" ${current === v ? 'selected' : ''}>${label}</option>`).join('');
	return `<div class="row"><span>← →</span>
		<select data-widget-arrows>${options}</select></div>` +
		(current === 'scene'
			? '<div class="hint">Scenes this light belongs to, tinted with the colour it takes in each.</div>'
			: '');
}

// A dropdown of what Home Assistant actually has, falling back to a text field when the brain has
// no instance to ask. Typing an entity id from memory is how a widget ends up showing nothing.
function entityField(w) {
	const domains = WIDGET_DOMAINS[w.type];
	const list = (state.entities || []).filter((e) => !domains || domains.includes(e.domain));

	if (!list.length) {
		return `<div class="row"><span>entity</span>
			<input type="text" data-widget-entity placeholder="climate.living_room"
			       value="${escapeHTML(w.entity || '')}"></div>`;
	}
	// Keep whatever is configured even when the instance no longer reports it, so opening the
	// console while Home Assistant is down does not silently erase a widget's entity on Save.
	const known = list.some((e) => e.entity === w.entity);
	const extra = w.entity && !known
		? `<option value="${escapeHTML(w.entity)}" selected>${escapeHTML(w.entity)} — not found</option>` : '';
	const options = list.map((e) =>
		`<option value="${escapeHTML(e.entity)}" ${e.entity === w.entity ? 'selected' : ''}>` +
		`${escapeHTML(e.name)}</option>`).join('');

	return `<div class="row"><span>entity</span><select data-widget-entity>
		<option value="">— choose —</option>${extra}${options}
	</select></div>`;
}

// The instance the entity widgets read from, configured where the widgets are configured. The token
// is write-only: the brain never sends it back, so the console cannot leak what it does not have.
function hassPanel() {
	const h = state.hass || {};
	const stateLine = !h.configured
		? '<span class="state">not connected — entity widgets will show nothing</span>'
		: h.error
			? `<span class="state bad">${escapeHTML(h.error)}</span>`
			: `<span class="state good">connected · watching ${h.watching || 0} entities</span>`;

	return `<div class="hass-setup">
		<h2 style="margin-bottom:10px">Home Assistant</h2>
		<div class="fields">
			<label>
				<div class="label-row"><span>address</span></div>
				<input type="text" id="hass-url" placeholder="http://homeassistant.local:8123"
				       value="${escapeHTML(h.base_url || '')}">
			</label>
			<label>
				<div class="label-row"><span>long-lived access token</span></div>
				<input type="password" id="hass-token" autocomplete="off"
				       placeholder="${h.token_set ? 'stored — leave blank to keep it' : 'paste it here'}">
			</label>
			<button id="hass-save">Connect</button>
		</div>
		<label class="check" style="margin:10px 0 0">
			<input type="checkbox" id="hass-insecure" ${h.insecure_tls ? 'checked' : ''}>
			<span>accept a self-signed certificate</span>
		</label>
		<div style="margin-top:8px">${stateLine}</div>
		<div class="hint">Profile → Security → Long-lived access tokens, in Home Assistant. The token
		lives on the brain only; no screen ever receives it.</div>
	</div>`;
}

async function loadEntities(force) {
	if (state.entities && !force) return;
	try {
		state.hass = await api('/api/hass');
		state.entities = state.hass.configured ? await api('/api/hass/entities') : [];
	} catch {
		// A console that refuses to draw the overlay tab because a thermostat is unreachable would
		// be a poor trade: the rest of the layout is still editable.
		state.entities = state.entities || [];
	}
}

async function saveHass() {
	const btn = $('hass-save');
	btn.disabled = true;
	try {
		const token = $('hass-token').value;
		const body = {
			base_url: $('hass-url').value,
			insecure_tls: $('hass-insecure').checked,
		};
		// Blank means "keep what is stored", which is the only way a console that never receives the
		// token can leave it alone.
		if (token) body.token = token;

		const result = await api('/api/hass', {
			method: 'PUT',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(body),
		});
		notice(`Home Assistant: ${result.check}`, !/^reached/.test(result.check));
		await loadEntities(true);
		await showOverlay();
	} catch (err) {
		notice(err.message, true);
	} finally {
		const again = $('hass-save');
		if (again) again.disabled = false;
	}
}

function onOverlayEdit(e) {
	if (state.tab !== 'overlay') return;
	const f = state.frame;
	f.widgets = f.widgets || [];

	if (e.target.dataset.caption !== undefined) {
		f[e.target.dataset.caption] = e.target.checked;
		return;
	}

	// The same setting as the sidebar's, repeated where the widgets are actually arranged — which is
	// where somebody deciding how solid they should look is standing. It drives the sidebar control
	// rather than the value directly, so there is still only one place readFrame reads from.
	if (e.target.hasAttribute('data-backdrop')) {
		const v = parseFloat(e.target.value);
		$('widget_background').value = v;
		FRAME_KNOBS.forEach(syncLabel);
		$('backdrop-v').textContent = v === 0 ? 'none' : v.toFixed(2);
		return;
	}

	// Adding: the corner is what was clicked, the type is what was chosen.
	if (e.target.hasAttribute('data-add-widget')) {
		const type = e.target.value;
		if (!type) return;
		const slot = e.target.closest('[data-slot]').dataset.slot;
		f.widgets.push({ id: newWidgetId(type), type, slot, scale: 1 });
		markDirty();
		showOverlay();
		return;
	}

	const row = e.target.closest('[data-widget-index]');
	if (!row) return;
	const w = f.widgets[Number(row.dataset.widgetIndex)];
	if (!w) return;

	// Redrawing the panel detaches the element the event came from, so the document-level listener
	// that lights up Save finds no #panel to match against and quietly does nothing. Anything that
	// rebuilds has to say it is dirty itself.
	if (e.target.hasAttribute('data-widget-type')) {
		w.type = e.target.value;
		// The fields depend on the type, and an entity chosen for a thermostat is meaningless on a
		// clock — drop it rather than carry it invisibly.
		w.entity = '';
		w.format = '';
		w.arrows = '';
		markDirty();
		showOverlay();
		return;
	}
	if (e.target.hasAttribute('data-widget-scale')) w.scale = parseFloat(e.target.value) || 1;
	else if (e.target.hasAttribute('data-widget-format')) w.format = e.target.value;
	else if (e.target.hasAttribute('data-widget-arrows')) {
		w.arrows = e.target.value;
		// The hint under the field depends on the choice, and a scene widget makes the brain start
		// looking for scenes — worth showing that the field meant something.
		markDirty();
		showOverlay();
		return;
	} else if (e.target.hasAttribute('data-widget-entity')) w.entity = e.target.value.trim();
	else if (e.target.hasAttribute('data-widget-panel')) w.panel = e.target.value.trim();
	else if (e.target.hasAttribute('data-widget-label')) w.label = e.target.value;
}

// Removing and reordering are clicks rather than edits, so they arrive separately.
function onOverlayClick(e) {
	if (state.tab !== 'overlay') return;

	if (e.target.id === 'hass-save') {
		saveHass();
		return;
	}

	const row = e.target.closest('[data-widget-index]');
	if (!row) return;
	const f = state.frame;
	const index = Number(row.dataset.widgetIndex);

	if (e.target.hasAttribute('data-remove')) {
		f.widgets.splice(index, 1);
		markDirty();
		showOverlay();
		return;
	}
	const move = e.target.getAttribute('data-move');
	if (move === null) return;

	// Order is the array's order, but only among the widgets sharing this corner: swapping with the
	// literal neighbour would move a widget into a different corner without anyone asking.
	const slot = f.widgets[index].slot;
	const siblings = f.widgets.map((w, i) => i).filter((i) => f.widgets[i].slot === slot);
	const at = siblings.indexOf(index);
	const other = siblings[at + Number(move)];
	if (other === undefined) return;
	[f.widgets[index], f.widgets[other]] = [f.widgets[other], f.widgets[index]];
	markDirty();
	showOverlay();
}

// Ids have to be unique because a command names one, and two widgets answering to the same name is
// how a remote ends up adjusting the wrong radiator.
function newWidgetId(type) {
	const taken = new Set((state.frame.widgets || []).map((w) => w.id));
	for (let n = 1; ; n++) {
		const id = `${type}-${n}`;
		if (!taken.has(id)) return id;
	}
}

async function showBuckets() {
	const buckets = (await api('/api/buckets')).sort((a, b) => b.share - a.share);
	if (!state.albumWeights) state.albumWeights = { ...(state.settings.album_weights || {}) };
	const max = buckets.length ? buckets[0].share : 1;

	// Every source, not the top sixty. Truncating made a chosen album look like one the sampler had
	// never heard of — and previewShares only sums the rows it can see, so the percentages under a
	// cut-off list were of a different total than the ones the brain computed.
	const rows = buckets.map((b) => {
		// The pending multiplier, which may have been typed on the album card instead: both places
		// edit the same map, so both places have to read it.
		const manual = state.albumWeights[b.key] ?? b.manual;
		return `
		<tr data-bucket-row="${b.key}" data-base-weight="${b.weight / (b.manual || 1)}">
			<td class="name" title="${escapeHTML(b.name)}">${escapeHTML(b.name)}</td>
			<td><span class="tag${b.event ? ' event' : ''}">${b.event ? 'event' : 'collection'}</span></td>
			<td>${b.assets.toLocaleString()}</td>
			<td>${b.moments.toLocaleString()}</td>
			<td>${b.spread_days.toLocaleString()} d</td>
			<td><input class="boost-input ${manual !== 1 ? 'tuned' : ''}" type="number"
			           min="0" max="10" step="0.1" data-boost="${b.key}" value="${manual}"></td>
			<td data-share>${(b.share * 100).toFixed(2)}%</td>
			<td style="width:120px"><div class="bar" style="width:${(b.share / max) * 100}%"></div></td>
		</tr>`;
	}).join('');

	$('panel').innerHTML = `
		<div class="diag">
			<span><b>${buckets.length}</b> sources the sampler draws from</span>
			<span>the multiplier is yours to overrule the arithmetic with · applies on Save</span>
			<span>an album chosen but not yet saved is not here yet — the sampler is describing
			      what it would draw <i>now</i></span>
		</div>
		<table>
			<thead><tr>
				<th>Source</th><th>Shape</th><th>Photos</th><th>Moments</th><th>Spread</th><th>Boost</th><th>Share</th><th></th>
			</tr></thead>
			<tbody>${rows}</tbody>
		</table>`;

	// Show what the pending multipliers would do, rather than what the saved ones did.
	previewShares();
}

// The settings are markup rather than a render: they live in the document from the start so that
// saving can read every control at once, whichever tab somebody happens to be looking at.
async function showSettings() {}

// Who is in the library, and how much of the wall each of them gets.
//
// The same shape as the album weights: a multiplier where 0 means never, so a ban is the bottom of
// a scale rather than a separate list with its own rules. Faces rather than names, because a list of
// names is a list of names and a list of faces is something a person recognises.
async function showFaces() {
	const everyone = state.facesScope === 'library';
	const people = await api('/api/people' + (everyone ? '?scope=library' : ''));
	if (!state.faceWeights) state.faceWeights = { ...(state.settings.face_weights || {}) };

	// A face Immich has seen twice is a clustering artefact rather than a person, and there are a
	// great many of them across a whole library.
	const floor = everyone ? 8 : 3;
	const shown = people.filter((p) => p.assets >= floor);
	const cards = shown.map((p) => {
		const w = state.faceWeights[p.id] ?? 1;
		// "No one" is a participant in the balancing like anybody else, usually the largest, so it
		// gets a card like anybody else. Leaving it out would leave the biggest lever invisible.
		const crop = p.face
			? `<img loading="lazy" src="${p.face}" alt="">`
			: '<div class="no-one">no one<br><small>landscapes, objects, everything else</small></div>';
		// Away from the pool the share of it means nothing, so say where they are instead.
		const right = everyone
			? (p.in_pool ? `${p.pool_assets.toLocaleString()} on the wall` : 'not in the pool')
			: `${(p.share * 100).toFixed(1)}%`;
		return `<label class="album ${w === 0 ? 'banned' : ''} ${everyone && !p.in_pool ? 'absent' : ''}"
		               data-face-card="${p.id}">
			<div class="cover face-crop">${crop}</div>
			<div class="who">
				<div class="n ${p.named ? '' : 'unnamed'}" title="${escapeHTML(p.name)}">${escapeHTML(p.name)}</div>
				<div class="s"><span>${p.assets.toLocaleString()} photos</span>
					<span>${right}</span></div>
			</div>
			<div class="boost" title="0 means never show a photograph with them in it">
				<span>airtime ×</span>
				<input class="boost-input ${w !== 1 ? 'tuned' : ''}" type="number"
				       min="0" max="10" step="0.1" data-face="${p.id}" value="${w}">
			</div>
		</label>`;
	}).join('');

	$('panel').innerHTML = `
		<div class="diag">
			<span><b>${shown.length}</b> ${everyone ? 'people in the library' : 'people in the pool'}${
				people.length > shown.length
					? ` · ${people.length - shown.length} with fewer than ${floor} photos are hidden` : ''}</span>
			<span>
				<button class="ghost ${everyone ? '' : 'on'}" data-faces-scope="pool">In the pool</button>
				<button class="ghost ${everyone ? 'on' : ''}" data-faces-scope="library">Everyone</button>
			</span>
			<span><input type="text" id="face-filter" placeholder="filter by name" style="width:180px"></span>
			<span>0 is never · applies on Save</span>
		</div>
		<div class="albums" id="face-grid">${cards}</div>`;

	$('face-filter').addEventListener('input', (e) => {
		const q = e.target.value.toLowerCase();
		document.querySelectorAll('[data-face-card]').forEach((card) => {
			card.style.display = card.querySelector('.n').textContent.toLowerCase().includes(q)
				? '' : 'none';
		});
	});
}

// Kept apart from the album multiplier handler because they write to different maps, and one
// document-level listener that guessed which from the element would be a guess.
function onFaceEdit(e) {
	const id = e.target.dataset && e.target.dataset.face;
	if (!id) return;
	if (!state.faceWeights) state.faceWeights = { ...(state.settings.face_weights || {}) };

	const raw = e.target.value.trim();
	if (raw === '' || isNaN(parseFloat(raw))) return;
	let v = parseFloat(raw);
	if (e.type === 'change') {
		v = Math.max(0, Math.min(10, Math.round(v * 10) / 10));
		e.target.value = v;
	}
	e.target.classList.toggle('tuned', v !== 1);
	const card = e.target.closest('[data-face-card]');
	if (card) card.classList.toggle('banned', v === 0);

	if (v === 1) delete state.faceWeights[id]; else state.faceWeights[id] = v;
	markDirty();
}

document.addEventListener('input', onFaceEdit);
document.addEventListener('change', onFaceEdit);

// Where *this browser* reaches Immich. Not where the brain does: a sidecar talks to the database
// and the disk and is routinely never told a URL at all, which is how these cards came to be
// clickable-looking and inert.
//
// So when nothing is known, guess — the console is being served from the machine Immich runs on in
// the overwhelming majority of these installations, and 2283 is Immich's own default port. A guess
// that is usually right and is spelled out in the field above beats a card that does nothing and
// does not say why.
const IMMICH_DEFAULT_PORT = 2283;

function immichGuess() {
	return `${location.protocol}//${location.hostname}:${IMMICH_DEFAULT_PORT}`;
}

// What somebody said about a photograph from the sofa. Two lists rather than one: they are answers
// to different questions — "what did I throw out, and should any of it go back" against "what am I
// pleased to see" — and a single mixed list answers neither.
async function showVerdicts() {
	const all = await api('/api/verdicts');
	const known = (await api('/api/immich')).public_url || '';
	const link = known || immichGuess();
	const binned = all.filter((v) => v.verdict === 'dislike');
	const kept = all.filter((v) => v.verdict === 'like');

	const card = (v) => {
		const img = state.mediaOK
			? `<img loading="lazy" src="${v.thumbnail}" alt="">`
			: `<div class="missing">no media</div>`;
		const inner = `<div class="frame">${img}
				${v.in_pool ? '' : '<div class="badge">not in the pool</div>'}</div>
			<div class="meta">
				<div class="sub"><span>${escapeHTML(String(v.at).slice(0, 10))}</span>
					<span>${escapeHTML([v.city, v.country].filter(Boolean).join(', '))}</span></div>
			</div>`;
		// Straight through to Immich, because the useful next step for a photograph somebody has an
		// opinion about is almost always something only Immich can do: archive it, delete it, fix
		// its date, find the rest of the roll it came from.
		return `<a class="card" href="${escapeHTML(link)}/photos/${escapeHTML(v.asset_id)}"
		           target="_blank" rel="noreferrer"
		           data-verdict-card="${escapeHTML(v.asset_id)}">${inner}</a>`;
	};

	const section = (title, list, note) => `
		<h2 style="margin-top:22px">${title} — ${list.length}</h2>
		${list.length ? `<div class="grid">${list.map(card).join('')}</div>`
			: `<div class="hint">${note}</div>`}`;

	$('panel').innerHTML = `
		<div class="hass-setup">
			<div class="fields">
				<label>
					<div class="label-row"><span>Immich address, for the links below</span></div>
					<input type="text" id="immich-url" placeholder="${escapeHTML(immichGuess())}"
					       value="${escapeHTML(known)}">
				</label>
				<button id="immich-save">Save</button>
			</div>
			<div class="hint">Every photograph below opens in Immich in a new tab. This is where
			<em>your browser</em> reaches it, which is not necessarily where the brain does — a
			sidecar talks to the database and the disk and may never have been told a URL at all.
			${known ? '' : `Nothing set, so the cards go to <code>${escapeHTML(link)}</code>,
			guessed from this page's own address.`}</div>
		</div>
		${section('Binned', binned,
			'Nothing thrown out yet. Press OK on a photograph you would rather not see again.')}
		${section('Kept', kept, 'Nothing kept yet.')}`;
}

async function saveImmichLink() {
	const btn = $('immich-save');
	btn.disabled = true;
	try {
		await api('/api/immich', {
			method: 'PUT',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ public_url: $('immich-url').value }),
		});
		await showVerdicts();
		notice('');
	} catch (err) {
		notice(err.message, true);
	} finally {
		const again = $('immich-save');
		if (again) again.disabled = false;
	}
}

async function render() {
	if (state.busy) return;
	state.busy = true;
	try {
		await ({ plan: showPlan, albums: showAlbums, overlay: showOverlay,
		         buckets: showBuckets, faces: showFaces, verdicts: showVerdicts,
		         devices: showDevices, settings: showSettings })[state.tab]();
		if (state.mediaOK) notice('');
	} catch (err) {
		notice(err.message, true);
	} finally {
		state.busy = false;
	}
}

async function save() {
	$('save').disabled = true;
	try {
		writeSettings(await api('/api/settings', {
			method: 'PUT',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(readSettings()),
		}));
		writeFrame(await api('/api/frame', {
			method: 'PUT',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify(readFrame()),
		}));
		state.albumSelection = null; // re-derive from what the server actually stored
		state.albumWeights = null;
		state.faceWeights = null;
		markClean();
		await loadStatus();
		await render();
	} catch (err) {
		notice(err.message, true);
	} finally {
		$('save').disabled = false;
	}
}

for (const k of KNOBS.concat(FRAME_KNOBS)) $(k.id).addEventListener('input', () => syncLabel(k));
$('engine').addEventListener('change', syncEngineHint);
$('save').addEventListener('click', save);

// The panel is rebuilt on every render, so its listeners are delegated and installed once. Binding
// them inside the render functions instead is how a tab ends up with six identical handlers and a
// click that removes six widgets.
$('panel').addEventListener('click', (e) => {
	if (state.tab === 'plan') {
		const card = e.target.closest('[data-plan-slot]');
		if (card) explain(Number(card.dataset.planSlot));
		return;
	}
	if (state.tab === 'overlay') onOverlayClick(e);
	if (state.tab === 'devices') onDevicesClick(e);
	if (state.tab === 'verdicts' && e.target.id === 'immich-save') saveImmichLink();
	if (state.tab === 'faces' && e.target.dataset.facesScope) {
		state.facesScope = e.target.dataset.facesScope;
		showFaces();
	}
});
$('panel').addEventListener('change', onOverlayEdit);
$('panel').addEventListener('input', onOverlayEdit);
// History is a veto, and a veto over most of the library leaves the sampler nothing to draw: the
// batch then fills with whatever was least objectionable, which looks like repetition because it is.
$('forget').addEventListener('click', async () => {
	if (!confirm('Forget what has been shown, on every screen? The slideshow will start repeating '
	           + 'itself less and repeating older photographs more.')) return;
	$('forget').disabled = true;
	try {
		const r = await api('/api/history/prune', { method: 'POST' });
		notice(`Forgot ${r.forgotten.toLocaleString()} plays.`);
		await loadStatus();
		await render();
	} catch (err) { notice(err.message, true); }
	finally { $('forget').disabled = false; }
});

$('refresh').addEventListener('click', async () => {
	$('refresh').disabled = true;
	try { await api('/api/refresh', { method: 'POST' }); await loadStatus(); await render(); }
	catch (err) { notice(err.message, true); }
	finally { $('refresh').disabled = false; }
});
// The tab survives a reload. Tuning is iterative — change a weight, look at the plan, change it
// again — and being dropped back on Preview after every reload turns that into a chore.
function selectTab(name, redraw = true) {
	const buttons = [...document.querySelectorAll('.tabs button')];
	const wanted = buttons.find((b) => b.dataset.tab === name) || buttons[0];
	buttons.forEach((b) => b.classList.toggle('on', b === wanted));
	state.tab = wanted.dataset.tab;
	localStorage.setItem('chromatrope-tab', state.tab);

	// Shown and hidden rather than built and thrown away — see the markup.
	$('settings').hidden = state.tab !== 'settings';
	$('panel').hidden = state.tab === 'settings';
	if (redraw) render();
}

for (const tab of document.querySelectorAll('.tabs button')) {
	tab.addEventListener('click', () => selectTab(tab.dataset.tab));
}

// ---- frame preview -------------------------------------------------------
//
// Renders the same render plan a television will consume: the photo fitted whole with a blurred
// enlargement of itself behind it, a slow drift, the caption and the widgets. Tuning the look in a
// browser costs a reload; tuning it on a TV costs a build and a deploy, which is why this exists
// before the TV client does.

// The multiplier is editable in two places — on the album card and in the weights table — and both
// write to the same pending map, so a number typed in one is the number saved from the other.
//
// Bound to both events on purpose: "input" is what makes typing feel live, "change" is what catches
// the spinner arrows and a value committed by blurring. Relying on either alone leaves one of those
// silently doing nothing.
function onBoostEdit(e) {
	const el = e.target;
	const id = el.dataset && el.dataset.boost;
	if (!id) return;
	if (!state.albumWeights) state.albumWeights = { ...(state.settings.album_weights || {}) };

	// While typing, an empty field or a half-written number is not a value yet — leave the pending
	// state alone rather than snapping it to something the person did not ask for.
	const raw = el.value.trim();
	if (raw === '' || isNaN(parseFloat(raw))) return;

	let v = parseFloat(raw);
	if (e.type === 'change') {
		// Clamp when the value is committed, not on every keystroke: clamping mid-typing turns
		// "1.2" into "1" the moment the first character lands.
		v = Math.max(0, Math.min(10, Math.round(v * 10) / 10));
		el.value = v;
	}

	el.classList.toggle('tuned', v !== 1);
	// Only deviations are remembered, so the stored settings stay a list of decisions rather than a
	// row per album.
	if (v === 1) delete state.albumWeights[id]; else state.albumWeights[id] = v;

	markDirty();
	previewShares();
}

document.addEventListener('input', onBoostEdit);
document.addEventListener('change', onBoostEdit);

// Recompute what the weights table would show, without a round trip. The share the server sent
// already includes whatever multiplier was saved, so dividing it out recovers the arithmetic's own
// opinion, and the pending multipliers can be applied on top.
//
// Row order deliberately stays put: re-sorting under the cursor while somebody is typing moves the
// field they are editing out from under them.
function previewShares() {
	const rows = [...document.querySelectorAll('[data-bucket-row]')];
	if (!rows.length) return;

	const pending = state.albumWeights || {};
	const weights = rows.map((row) => {
		const base = parseFloat(row.dataset.baseWeight);
		const key = row.dataset.bucketRow;
		return base * (pending[key] ?? 1);
	});
	const total = weights.reduce((a, b) => a + b, 0) || 1;
	const max = Math.max(...weights) / total || 1;

	rows.forEach((row, i) => {
		const share = weights[i] / total;
		row.querySelector('[data-share]').textContent = (share * 100).toFixed(2) + '%';
		row.querySelector('.bar').style.width = ((share / max) * 100) + '%';
	});
}

function markDirty() {
	state.dirty = true;
	$('save').classList.remove('clean');
	$('save').classList.add('dirty');
	$('save').textContent = 'Save changes';
}

function markClean() {
	state.dirty = false;
	$('save').classList.remove('dirty');
	$('save').classList.add('clean');
	$('save').textContent = 'Saved';
	setTimeout(() => { if (!state.dirty) $('save').textContent = 'Save'; }, 1600);
}

// Anything the person can move counts, including the album grid, which lives in the panel and is
// rebuilt on every tab switch.
for (const evt of ['input', 'change']) {
	document.addEventListener(evt, (e) => {
		// The Home Assistant credentials are not part of the frame settings and are saved by their
		// own button, so typing a token must not light up a Save that would not store it.
		if (e.target.closest('.hass-setup')) return;
		if (e.target.closest('#settings') || e.target.closest('#panel')) markDirty();
	});
}
for (const id of ['album-all', 'album-none']) {
	document.addEventListener('click', (e) => {
		if (e.target.id === id) markDirty();
	});
}


$('frame-start').addEventListener('click', () => frameStart().catch((e) => notice(e.message, true)));


// Previewing settings that have not been saved yet: the player asks for these when it starts, so
// the preview shows the sliders as they stand rather than as they were last stored.
window.frameOverrides = () => (state.frame ? readFrame() : null);

// ---- the door ------------------------------------------------------------
//
// There are no accounts here. The Immich server whose photographs these are already knows who is
// allowed, and it is asked; a photo frame that grows its own passwords is a second thing to forget
// and a second place to revoke somebody from.

async function whoAmI() {
	const res = await fetch('/api/session');
	if (res.ok) return res.json();
	return null;
}

function showGate(firstRun) {
	$('gate').hidden = false;
	if (firstRun) {
		// A brain nobody has ever signed into is a login screen for a reason that is not obvious
		// to somebody who has just deployed it and expected a console.
		$('gate-why').innerHTML = 'Nobody has signed in yet. Use your <b>Immich administrator</b> '
			+ 'account — the same one you administer the photo library with.';
	}
	$('gate-email').focus();
}

async function signIn(event) {
	event.preventDefault();
	$('gate-go').disabled = true;
	$('gate-error').hidden = true;
	try {
		await api('/api/session', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({
				email: $('gate-email').value, password: $('gate-password').value,
			}),
		});
		$('gate').hidden = true;
		$('gate-password').value = '';
		await boot();
	} catch (err) {
		$('gate-error').textContent = err.message;
		$('gate-error').hidden = false;
		$('gate-password').select();
	} finally {
		$('gate-go').disabled = false;
	}
}

$('gate-form').addEventListener('submit', signIn);
$('sign-out').addEventListener('click', async () => {
	await fetch('/api/session', { method: 'DELETE' });
	location.reload();
});

// ---- screens -------------------------------------------------------------

async function showDevices() {
	const data = await api('/api/devices');

	// Nobody is going to reload the page while walking back from the television. Re-read while the
	// tab is open, so a code that appears on a wall appears here too.
	clearTimeout(state.devicesTimer);
	state.devicesTimer = setTimeout(() => {
		if (state.tab === 'devices' && !state.busy) showDevices().catch(() => {});
	}, 4000);

	const waiting = (data.pending || []).filter((p) => !p.approved).map((p) => `
		<div class="screen-row waiting" data-pending="${escapeHTML(p.code)}">
			<span class="code">${escapeHTML(p.code)}</span>
			<div class="who">
				<b>a screen is asking to be let in</b>
				<span>${escapeHTML(p.suggested || 'unnamed')} · ${escapeHTML(shortAgent(p.agent))}</span>
			</div>
			<input type="text" data-pair-name placeholder="${escapeHTML(p.suggested || 'name it')}">
			<button data-approve="${escapeHTML(p.code)}">Approve</button>
		</div>`).join('');

	const paired = (data.devices || []).map((d) => `
		<div class="screen-row">
			<div class="who">
				<b>${escapeHTML(d.name)}</b>
				<span>${d.width ? `${d.physical_width}×${d.physical_height} px · ` : ''}last seen
					${escapeHTML(ago(d.last_seen))} · let in by ${escapeHTML(d.approved_by)}</span>
			</div>
			<button class="ghost" data-revoke="${escapeHTML(d.id)}"
			        title="stops it playing on its next request">Revoke</button>
		</div>`).join('');

	$('panel').innerHTML = `
		<div class="diag">
			<span>a screen shows a code; approving it here is what lets it in</span>
			<span>revoking one stops it playing on its very next request</span>
		</div>
		<div class="screens">
			${waiting}
			${paired || '<div class="notice">No screens yet. Start the app on a television, or '
				+ 'open <code>/frame</code> in any browser, and its code will appear here.</div>'}
			<div class="pair-manual">
				<label><span style="display:block;font-size:12px;color:var(--ink-dim)">or type the
					code from the screen</span>
					<input type="text" id="pair-code" placeholder="ABCD-1234"></label>
				<button id="pair-go">Approve</button>
			</div>
		</div>`;
}

// A user-agent string is a paragraph. All anybody needs here is which sort of thing it was.
function shortAgent(agent) {
	if (!agent) return 'unknown';
	if (/chromatrope/i.test(agent)) return 'television app';
	if (/android/i.test(agent)) return 'Android';
	if (/mozilla|safari|chrome/i.test(agent)) return 'browser';
	return agent.slice(0, 24);
}

function ago(iso) {
	const seconds = (Date.now() - new Date(iso).getTime()) / 1000;
	if (seconds < 90) return 'just now';
	if (seconds < 3600) return `${Math.round(seconds / 60)} min ago`;
	if (seconds < 86400) return `${Math.round(seconds / 3600)} h ago`;
	return new Date(iso).toLocaleDateString();
}

async function approve(code, name) {
	try {
		const device = await api('/api/devices/approve', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ code, name: name || '' }),
		});
		notice(`${device.name} is in. It will start playing within a few seconds.`);
		await showDevices();
	} catch (err) {
		notice(err.message, true);
	}
}

async function onDevicesClick(e) {
	const approveCode = e.target.dataset.approve;
	if (approveCode) {
		const row = e.target.closest('[data-pending]');
		return approve(approveCode, row.querySelector('[data-pair-name]').value.trim());
	}
	if (e.target.id === 'pair-go') {
		return approve($('pair-code').value, '');
	}
	const revoke = e.target.dataset.revoke;
	if (revoke) {
		if (!confirm('Stop this screen playing? It will show a pairing code again.')) return;
		try {
			await api('/api/devices/' + encodeURIComponent(revoke), { method: 'DELETE' });
			await showDevices();
		} catch (err) {
			notice(err.message, true);
		}
	}
}

async function boot() {
	writeSettings(await api('/api/settings'));
	writeFrame(await api('/api/frame'));
	await loadStatus();
	selectTab(localStorage.getItem('chromatrope-tab') || 'plan', false);
	await render();
}

(async function start() {
	try {
		const who = await whoAmI();
		if (!who) {
			const res = await fetch('/api/session');
			const body = await res.json().catch(() => ({}));
			showGate(body.first_run);
			return;
		}
		$('sign-out').title = `signed in as ${who.user}`;
		await boot();
	} catch (err) {
		notice(err.message, true);
	}
})();
