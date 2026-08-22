// The handful of things both documents need, and neither owns.
//
// These lived at the top of player.js, which meant the console loaded the player to get hold of
// getElementById — a dependency in the wrong direction, and one that made "what does /frame
// actually need" impossible to answer by reading the file.
//
// Loaded first by both the console and /frame.

const $ = (id) => document.getElementById(id);

async function api(path, opts) {
	const res = await fetch(path, opts);
	if (!res.ok) {
		let detail = res.statusText;
		try { detail = (await res.json()).error || detail; } catch {}
		throw new Error(detail);
	}
	return res.status === 204 ? null : res.json();
}

function escapeHTML(s) {
	return String(s).replace(/[&<>"']/g, (c) =>
		({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function parseDuration(s) {
	let total = 0;
	for (const [, n, unit] of String(s || '').matchAll(/([\d.]+)(ns|us|ms|s|m|h)/g)) {
		const mult = { ns: 1e-9, us: 1e-6, ms: 1e-3, s: 1, m: 60, h: 3600 }[unit];
		total += parseFloat(n) * mult;
	}
	return total;
}
