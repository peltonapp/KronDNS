<script lang="ts">
	// "Record K": a K built from stacked rounded bars, like rows of a zone file. It is
	// drawn from the same geometry as the welcome animation (see kgeom.ts), so it can
	// build itself: once on load (`intro`), on hover or via `play()`, or forever as a
	// loader (`animated`).
	import { onMount } from 'svelte';
	import { INTRO_END, LINES_AT, inOut, krows } from './kgeom';

	let {
		size = 48,
		animated = false,
		intro = false,
		hover = true,
		label = 'KronDNS'
	}: { size?: number; animated?: boolean; intro?: boolean; hover?: boolean; label?: string } = $props();

	// svelte-ignore state_referenced_locally
	let t = $state(animated || intro ? 0 : INTRO_END);
	let raf = 0;
	let running = false;
	const rects = $derived(krows(t));

	const reduced = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

	function stop() {
		cancelAnimationFrame(raf);
		running = false;
	}

	function run(duration: number, at: (elapsed: number) => number) {
		running = true;
		const t0 = performance.now();
		const tick = () => {
			const e = performance.now() - t0;
			t = at(Math.min(e, duration));
			if (e < duration) raf = requestAnimationFrame(tick);
			else running = false;
		};
		raf = requestAnimationFrame(tick);
	}

	/** Build the K from nothing, `rate` times faster than the welcome (first load). */
	function build(rate: number) {
		t = 0;
		run(INTRO_END / rate, (e) => e * rate);
	}

	/**
	 * Hover: the K comes apart into its seven lines and builds itself again. It starts from
	 * the K as it stands, so nothing jumps, and never goes back to the empty first frame.
	 */
	export function play() {
		if (running || reduced()) return;
		const out = 420;
		const hold = 60;
		const back = 950;
		run(out + hold + back, (e) => {
			if (e < out) return INTRO_END - (INTRO_END - LINES_AT) * inOut(e / out);
			if (e < out + hold) return LINES_AT;
			return LINES_AT + ((INTRO_END - LINES_AT) * (e - out - hold)) / back;
		});
	}

	// Loader: build, hold, take it apart again, repeat.
	function loop(rate: number) {
		const f = INTRO_END / rate;
		const hold = 450;
		const cycle = 2 * f + hold + 150;
		const t0 = performance.now();
		const tick = () => {
			const p = (performance.now() - t0) % cycle;
			t = p < f ? p * rate : p < f + hold ? INTRO_END : p < 2 * f + hold ? INTRO_END - (p - f - hold) * rate : 0;
			raf = requestAnimationFrame(tick);
		};
		raf = requestAnimationFrame(tick);
	}

	onMount(() => {
		if (reduced()) {
			t = INTRO_END;
		} else if (animated) loop(1.6);
		else if (intro) build(1.1);
		return stop;
	});
</script>

<!-- Hovering is decoration only; the logo is never the sole way to do anything. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<span class="logo" onpointerenter={() => hover && !animated && play()}>
	<svg width={size} height={size} viewBox="0 0 100 100" role={animated ? 'status' : 'img'} aria-label={label}>
		{#each rects as r}
			<rect x={r.x} y={r.y} width={r.w} height={r.h} rx={r.rx} opacity={r.o} />
		{/each}
	</svg>
</span>

<style>
	.logo {
		display: inline-flex;
		flex: none;
	}
	svg {
		display: block;
	}
	rect {
		fill: var(--primary);
	}
</style>
