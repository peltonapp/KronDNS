import { EXIT, INTRO_END, LINES_AT, PH, ROWS, SCENE, STAGGER, clamp, inOutInv } from './kgeom';

// A short glassy melody for the welcome screen, synthesized with Web Audio so nothing
// is downloaded. Each note is a few sine partials at bell-like (inharmonic) ratios that
// fade at different rates, which is what makes it sound like struck glass, sent through
// a generated reverb. The notes are E major pentatonic, so any overlap sounds fine.

// E major pentatonic from E3 to E6. Everything is built from these, so layers that
// overlap always sound consistent.
const S = [
	164.81, 185.0, 207.65, 246.94, 277.18, // E3 F#3 G#3 B3 C#4
	329.63, 369.99, 415.3, 493.88, 554.37, // E4 F#4 G#4 B4 C#5
	659.26, 739.99, 830.61, 987.77, 1108.73, // E5 F#5 G#5 B5 C#6
	1318.51 // E6
];
const BASS = { E1: 41.2, B1: 61.74, Cs2: 69.3, E2: 82.41, B2: 123.47 };

const PARTIALS: [ratio: number, gain: number, decay: number][] = [
	[1, 1, 1],
	[2.01, 0.28, 0.6],
	[2.76, 0.16, 0.35],
	[5.4, 0.05, 0.18]
];

/** One struck-glass note. `len` is the length of the main decay in seconds. */
function note(ctx: BaseAudioContext, dest: AudioNode, at: number, freq: number, gain: number, len = 1.2) {
	for (const [ratio, g, d] of PARTIALS) {
		const f = freq * ratio;
		if (f > 9000) continue;
		const osc = ctx.createOscillator();
		const env = ctx.createGain();
		osc.type = 'sine';
		osc.frequency.value = f;
		const dur = Math.max(0.12, len * d);
		env.gain.setValueAtTime(0, at);
		env.gain.linearRampToValueAtTime(gain * g, at + 0.005);
		env.gain.exponentialRampToValueAtTime(0.0001, at + dur);
		osc.connect(env).connect(dest);
		osc.start(at);
		osc.stop(at + dur + 0.05);
	}
}

/** A sine that slides from one pitch to another (the K rising, the K sinking). */
function glide(ctx: BaseAudioContext, dest: AudioNode, at: number, dur: number, f0: number, f1: number, gain: number) {
	const osc = ctx.createOscillator();
	const env = ctx.createGain();
	osc.type = 'sine';
	osc.frequency.setValueAtTime(f0, at);
	osc.frequency.exponentialRampToValueAtTime(f1, at + dur);
	env.gain.setValueAtTime(0, at);
	env.gain.linearRampToValueAtTime(gain, at + dur * 0.3);
	env.gain.linearRampToValueAtTime(0.0001, at + dur);
	osc.connect(env).connect(dest);
	osc.start(at);
	osc.stop(at + dur + 0.05);
}

/** Soft sustained chord: two slightly detuned triangles through a low-pass. */
function pad(ctx: BaseAudioContext, dest: AudioNode, at: number, freqs: number[], gain: number, hold: number, attack = 0.7, release = 1.2) {
	const lp = ctx.createBiquadFilter();
	lp.type = 'lowpass';
	lp.frequency.value = 1400;
	const env = ctx.createGain();
	env.gain.setValueAtTime(0, at);
	env.gain.linearRampToValueAtTime(gain, at + attack);
	env.gain.setValueAtTime(gain, at + attack + hold);
	env.gain.linearRampToValueAtTime(0.0001, at + attack + hold + release);
	lp.connect(env).connect(dest);
	for (const f of freqs) {
		for (const cents of [-6, 6]) {
			const osc = ctx.createOscillator();
			osc.type = 'triangle';
			osc.frequency.value = f;
			osc.detune.value = cents;
			osc.connect(lp);
			osc.start(at);
			osc.stop(at + attack + hold + release + 0.05);
		}
	}
}

/**
 * Background bass: a sine with a quiet saw an octave of harmonics above it, low-passed
 * so it stays round. `open` lets the filter sweep up, which brightens it as things build.
 */
function bass(ctx: BaseAudioContext, dest: AudioNode, at: number, dur: number, freq: number, gain: number, open = 0) {
	const lp = ctx.createBiquadFilter();
	lp.type = 'lowpass';
	lp.frequency.setValueAtTime(220, at);
	if (open) lp.frequency.exponentialRampToValueAtTime(220 + open, at + dur);
	const env = ctx.createGain();
	env.gain.setValueAtTime(0, at);
	env.gain.linearRampToValueAtTime(gain, at + 0.12);
	env.gain.setValueAtTime(gain, at + Math.max(0.12, dur - 0.25));
	env.gain.linearRampToValueAtTime(0.0001, at + dur + 0.2);
	lp.connect(env).connect(dest);
	const sine = ctx.createOscillator();
	sine.type = 'sine';
	sine.frequency.value = freq;
	sine.connect(env);
	const saw = ctx.createOscillator();
	const sawGain = ctx.createGain();
	sawGain.gain.value = 0.3;
	saw.type = 'sawtooth';
	saw.frequency.value = freq;
	saw.connect(sawGain).connect(lp);
	for (const o of [sine, saw]) {
		o.start(at);
		o.stop(at + dur + 0.25);
	}
}

/** A short low thump, like a soft kick. */
function thump(ctx: BaseAudioContext, dest: AudioNode, at: number, freq: number, gain: number) {
	const osc = ctx.createOscillator();
	const env = ctx.createGain();
	osc.type = 'sine';
	osc.frequency.setValueAtTime(freq * 2.2, at);
	osc.frequency.exponentialRampToValueAtTime(freq, at + 0.09);
	env.gain.setValueAtTime(gain, at);
	env.gain.exponentialRampToValueAtTime(0.0001, at + 0.45);
	osc.connect(env).connect(dest);
	osc.start(at);
	osc.stop(at + 0.5);
}

let noiseBuf: AudioBuffer | null = null;
function noise(ctx: BaseAudioContext) {
	if (!noiseBuf || noiseBuf.sampleRate !== ctx.sampleRate) {
		noiseBuf = ctx.createBuffer(1, ctx.sampleRate, ctx.sampleRate);
		const d = noiseBuf.getChannelData(0);
		let seed = 99;
		for (let i = 0; i < d.length; i++) {
			seed = (seed * 1664525 + 1013904223) >>> 0;
			d[i] = (seed / 0xffffffff) * 2 - 1;
		}
	}
	const src = ctx.createBufferSource();
	src.buffer = noiseBuf;
	src.loop = true;
	return src;
}

/** Filtered noise that sweeps between two frequencies: wind, rings, a rising shimmer. */
function sweep(ctx: BaseAudioContext, dest: AudioNode, at: number, dur: number, f0: number, f1: number, gain: number, q = 4) {
	const src = noise(ctx);
	const bp = ctx.createBiquadFilter();
	bp.type = 'bandpass';
	bp.Q.value = q;
	bp.frequency.setValueAtTime(f0, at);
	bp.frequency.exponentialRampToValueAtTime(f1, at + dur);
	const env = ctx.createGain();
	env.gain.setValueAtTime(0, at);
	env.gain.linearRampToValueAtTime(gain, at + dur * 0.4);
	env.gain.linearRampToValueAtTime(0.0001, at + dur);
	src.connect(bp).connect(env).connect(dest);
	src.start(at);
	src.stop(at + dur + 0.05);
}

/** A very short bright tick, for the lines being cut. */
function tick(ctx: BaseAudioContext, dest: AudioNode, at: number, gain: number) {
	const src = noise(ctx);
	const hp = ctx.createBiquadFilter();
	hp.type = 'highpass';
	hp.frequency.value = 5000;
	const env = ctx.createGain();
	env.gain.setValueAtTime(gain, at);
	env.gain.exponentialRampToValueAtTime(0.0001, at + 0.05);
	src.connect(hp).connect(env).connect(dest);
	src.start(at);
	src.stop(at + 0.08);
}

/** Noise with an exponential tail: a cheap, smooth room. */
function impulse(ctx: BaseAudioContext, seconds = 2.4) {
	const rate = ctx.sampleRate;
	const n = Math.floor(rate * seconds);
	const buf = ctx.createBuffer(2, n, rate);
	for (let c = 0; c < 2; c++) {
		const d = buf.getChannelData(c);
		let seed = 12345 + c * 777; // fixed seed: the same room every time
		for (let i = 0; i < n; i++) {
			seed = (seed * 1664525 + 1013904223) >>> 0;
			d[i] = ((seed / 0xffffffff) * 2 - 1) * (1 - i / n) ** 3.2;
		}
	}
	return buf;
}

/** Output stage: dry + reverb into a compressor, so stacked layers cannot clip. */
export function bus(ctx: BaseAudioContext) {
	const input = ctx.createGain();
	const dry = ctx.createGain();
	const wet = ctx.createGain();
	const verb = ctx.createConvolver();
	const comp = ctx.createDynamicsCompressor();
	const master = ctx.createGain();
	dry.gain.value = 0.8;
	wet.gain.value = 0.45;
	master.gain.value = 0.9;
	verb.buffer = impulse(ctx);
	input.connect(dry).connect(comp);
	input.connect(verb).connect(wet).connect(comp);
	comp.connect(master).connect(ctx.destination);
	return { input, master };
}

// Every sound below is placed on an event of the animation (see kgeom.ts), so what you
// hear is what moves. Rows are numbered bottom (0) to top (6), the order they animate in.
const ms = (v: number) => v / 1000;

/** `words` is the number of words in the title, which blur in one after another. */
export function scheduleIntro(ctx: BaseAudioContext, dest: AudioNode, t0: number, words = 3) {
	// Background bass: a slow progression under everything, opening up as the K is built.
	bass(ctx, dest, t0, 1.45, BASS.E2, 0.2, 500);
	bass(ctx, dest, t0 + 1.35, 1.45, BASS.B1, 0.22, 600);
	bass(ctx, dest, t0 + 2.7, 1.45, BASS.Cs2, 0.22, 700);
	bass(ctx, dest, t0 + 4.05, 3.4, BASS.E2, 0.24, 300);

	for (let k = 0; k < ROWS; k++) {
		// 1. Each line grows out of a dot: a soft rising tap.
		note(ctx, dest, t0 + ms(PH.draw[0] + k * STAGGER.draw), S[3 + k], 0.07, 0.5);
		// 2. Then it is cut in two: a tick and a high glass note.
		const cut = t0 + ms(PH.cut[0] + k * STAGGER.cut);
		tick(ctx, dest, cut, 0.05);
		note(ctx, dest, cut, S[9 + (k % 4)], 0.045, 0.45);
		// 3. The halves snap into the K: the main rising run, one note per row.
		note(ctx, dest, t0 + ms(PH.shrink[0] + k * STAGGER.shrink), S[5 + k], 0.12, 0.9);
		thump(ctx, dest, t0 + ms(PH.shrink[0] + k * STAGGER.shrink), BASS.E2, 0.05);
	}
	sweep(ctx, dest, t0 + 1.2, 0.5, 2500, 6000, 0.04, 2);

	// The K is complete and rises.
	const built = t0 + ms(INTRO_END);
	[S[5], S[8], S[10]].forEach((f) => note(ctx, dest, built, f, 0.09, 1.6));
	thump(ctx, dest, built, BASS.E2, 0.22);
	glide(ctx, dest, t0 + ms(SCENE.rise[0]), ms(SCENE.rise[1] - SCENE.rise[0]), S[2], S[7], 0.08);
	pad(ctx, dest, t0 + ms(SCENE.rise[0]), [S[0], S[3], S[5], S[7]], 0.05, 3.2);

	// The rings spread from the middle: a sweep and a sparkle climbing as they widen.
	const rings = t0 + ms(SCENE.shader[0]);
	sweep(ctx, dest, rings, 2.6, 250, 3200, 0.06);
	for (let k = 0; k < 10; k++) note(ctx, dest, rings + k * 0.085, S[5 + k], 0.05 * (1 - k * 0.06), 0.8);

	// The title blurs in word by word (BlurText steps 140 ms).
	for (let k = 0; k < Math.max(1, words); k++) {
		note(ctx, dest, t0 + ms(SCENE.text[0]) + k * 0.14, S[8 + Math.min(k * 2, 6)], 0.12, 1.1);
	}

	// The button appears: an open chord that rings out.
	const btn = t0 + ms(SCENE.button[0]);
	[S[5], S[8], S[10], S[12]].forEach((f) => note(ctx, dest, btn, f, 0.08, 3));
	thump(ctx, dest, btn, BASS.E2, 0.18);
}

export function scheduleOutro(ctx: BaseAudioContext, dest: AudioNode, t0: number) {
	const x = (v: number) => t0 + ms(v);
	// Everything fades: a soft glass note, and the bass settles.
	note(ctx, dest, t0 + 0.02, S[10], 0.09, 1.3);
	bass(ctx, dest, t0, 1.2, BASS.E2, 0.2);
	// The K sinks back to the middle.
	glide(ctx, dest, x(EXIT.derise[0]), ms(EXIT.derise[1] - EXIT.derise[0]), S[7], S[2], 0.08);
	// Each bar reaches across to its arm: a rising run, bottom bar first like the build.
	for (let k = 0; k < ROWS; k++) note(ctx, dest, x(EXIT.join[0] + 60 + k * 55), S[3 + k], 0.08, 0.7);
	bass(ctx, dest, x(EXIT.join[0]), 1.4, BASS.B1, 0.22, 400);
	// The arms run out to the edge: a sweep that opens up.
	sweep(ctx, dest, x(EXIT.extend[0]), ms(EXIT.extend[1] - EXIT.extend[0]), 300, 2600, 0.05, 3);
	// The rows thicken into a block, which lands.
	glide(ctx, dest, x(EXIT.fat[0]), ms(EXIT.fat[1] - EXIT.fat[0]), S[0], S[3], 0.1);
	thump(ctx, dest, x(EXIT.fat[1]), BASS.E2, 0.26);
	[S[3], S[5], S[8]].forEach((f) => note(ctx, dest, x(EXIT.fat[1]), f, 0.1, 1.6));
	// The block splits into lines.
	tick(ctx, dest, x(EXIT.split[0]), 0.07);
	note(ctx, dest, x(EXIT.split[0]), S[10], 0.07, 0.8);
	note(ctx, dest, x(EXIT.split[1]), S[7], 0.07, 0.8);
	// The lines fold into the middle, top row first: a falling run on each row's own moment.
	for (let i = 0; i < ROWS; i++) {
		const settled = PH.draw[1] + (ROWS - 1 - i) * STAGGER.draw;
		const p = inOutInv(clamp(1 - settled / LINES_AT));
		const at = EXIT.collapse[0] + p * (EXIT.collapse[1] - EXIT.collapse[0]);
		note(ctx, dest, x(at), S[12 - i], 0.09, 0.8);
		thump(ctx, dest, x(at), BASS.B1, 0.04);
	}
	bass(ctx, dest, x(EXIT.collapse[0]), 1.8, BASS.E1 * 2, 0.22);
	// And the dashboard comes back: one low note that rings out under the fade.
	note(ctx, dest, x(EXIT.collapse[1]), S[5], 0.12, 2.4);
	thump(ctx, dest, x(EXIT.collapse[1]), BASS.E2, 0.2);
}

const KEY = 'krondns.welcomeSound';

export function soundEnabled(): boolean {
	try {
		return localStorage.getItem(KEY) !== 'off';
	} catch {
		return true;
	}
}

export function setSoundEnabled(on: boolean) {
	try {
		localStorage.setItem(KEY, on ? 'on' : 'off');
	} catch {
		// private mode: the choice just lasts for this screen
	}
}

export function createChime() {
	let ctx: AudioContext | null = null;
	let out: ReturnType<typeof bus> | null = null;

	// Browsers keep an AudioContext suspended until the page has seen a click or key
	// press. The welcome follows one, but if the browser still refuses we stay silent
	// rather than play late.
	async function ready() {
		try {
			if (!ctx) {
				ctx = new AudioContext();
				out = bus(ctx);
			}
			if (ctx.state !== 'running') {
				await Promise.race([ctx.resume(), new Promise((r) => setTimeout(r, 300))]);
			}
			return ctx.state === 'running' ? { ctx, out: out! } : null;
		} catch {
			return null;
		}
	}

	return {
		async intro(words = 3) {
			const a = await ready();
			if (a) scheduleIntro(a.ctx, a.out.input, a.ctx.currentTime + 0.05, words);
		},
		async outro() {
			const a = await ready();
			if (!a) return;
			// Whatever is still ringing from the intro fades out under the new notes.
			a.out.master.gain.cancelScheduledValues(a.ctx.currentTime);
			a.out.master.gain.setValueAtTime(a.out.master.gain.value, a.ctx.currentTime);
			a.out.master.gain.linearRampToValueAtTime(0.8, a.ctx.currentTime + 0.4);
			scheduleOutro(a.ctx, a.out.input, a.ctx.currentTime + 0.05);
		},
		/** Fade everything out quickly (skip, mute or leaving the screen). */
		stop() {
			if (!ctx || !out) return;
			const now = ctx.currentTime;
			out.master.gain.cancelScheduledValues(now);
			out.master.gain.setValueAtTime(out.master.gain.value, now);
			out.master.gain.linearRampToValueAtTime(0, now + 0.25);
		},
		close() {
			this.stop();
			const c = ctx;
			ctx = null;
			out = null;
			if (c) setTimeout(() => void c.close().catch(() => {}), 400);
		}
	};
}
