<script lang="ts">
	// Full-screen welcome, shown once per account. Seven long lines (the rows of the
	// logo) are cut in two and shrink into the K, which then rises while the shader
	// backdrop, the welcome text and finally the button fade in.
	import { onMount } from 'svelte';
	import BlurText from './BlurText.svelte';
	import Button from './Button.svelte';
	import ShaderAnimation from './ShaderAnimation.svelte';

	let { title, subtitle = '', onDone }: { title: string; subtitle?: string; onDone: () => void } = $props();

	// Logo geometry (see Logo.svelte): rows 12 apart, bars 8 tall, K spans x 14..94.
	const ROWS = 7;
	const armX = [72, 62, 52, 42, 52, 62, 72];
	const LEFT = 14;
	const RIGHT = 94;
	const MID = (LEFT + RIGHT) / 2;

	// Timeline in milliseconds. Each row starts a little after the one below it, so the
	// whole thing reads as a wave travelling from the bottom up.
	const T = {
		draw: [0, 650],
		cut: [1350, 1700],
		shrink: [1650, 2350],
		rise: [2750, 3450],
		shader: [3000, 4100],
		text: [3450, 4050],
		button: [4050, 4550]
	} as const;
	const STAGGER = { draw: 70, cut: 55, shrink: 60 };
	const END = 4600;

	let t = $state(0);
	let stackH = $state(0);
	let btn = $state<HTMLElement | null>(null);

	const clamp = (x: number) => Math.min(1, Math.max(0, x));
	const range = ([a, b]: readonly [number, number]) => clamp((t - a) / (b - a));
	const inOut = (x: number) => (x < 0.5 ? 4 * x ** 3 : 1 - (-2 * x + 2) ** 3 / 2);
	const out = (x: number) => 1 - (1 - x) ** 3;
	// Slight overshoot, so the pieces snap into the K.
	const back = (x: number) => 1 + 2.2 * (x - 1) ** 3 + 1.2 * (x - 1) ** 2;
	// Row 6 (bottom) goes first.
	const delay = (i: number, step: number) => (ROWS - 1 - i) * step;
	const rowP = (i: number, [a, b]: readonly [number, number], step: number) => clamp((t - a - delay(i, step)) / (b - a));

	const rise = $derived(inOut(range(T.rise)));
	const shaderP = $derived(range(T.shader));
	const textP = $derived(out(range(T.text)));
	const buttonP = $derived(out(range(T.button)));

	// Per-row geometry for the current time.
	const rows = $derived(
		Array.from({ length: ROWS }, (_, i) => {
			const cy = 14 + i * 12;
			// 1. The line grows out of a dot in the middle, rising a few units as it goes.
			const dp = out(rowP(i, T.draw, STAGGER.draw));
			const full = (RIGHT - LEFT) * dp;
			const h = 8 * (0.35 + 0.65 * dp);
			const lift = (1 - dp) * 7;
			const base = { y: cy - h / 2 + lift, h, opacity: Math.min(1, dp * 3) };
			if (dp < 1 || t < T.cut[0] + delay(i, STAGGER.cut)) {
				return { ...base, sx: MID - full / 2, sw: full, ax: 0, aw: 0, one: true };
			}
			// 2. The line is carved in two, with a gap opening in the middle.
			const gap = 7 * inOut(rowP(i, T.cut, STAGGER.cut));
			const half = (RIGHT - LEFT) / 2 - gap / 2;
			// 3. Both halves are cut down to the K's bar length.
			const sp = back(rowP(i, T.shrink, STAGGER.shrink));
			const armStart = MID + gap / 2;
			return {
				...base,
				sx: LEFT,
				sw: half + (22 - half) * sp,
				ax: armStart + (armX[i] - armStart) * sp,
				aw: half + (22 - half) * sp,
				one: false
			};
		})
	);

	const logoStyle = $derived(
		`transform: translateY(${((stackH - 96) / 2) * (1 - rise)}px) scale(${1 + 1.4 * (1 - rise)}); transform-origin: center;`
	);

	let raf = 0;
	onMount(() => {
		if (matchMedia('(prefers-reduced-motion: reduce)').matches) {
			onDone();
			return;
		}
		const t0 = performance.now();
		const tick = () => {
			t = Math.min(END, performance.now() - t0);
			if (t < END) raf = requestAnimationFrame(tick);
		};
		raf = requestAnimationFrame(tick);
		const key = (e: KeyboardEvent) => {
			if (e.key === 'Escape') skip();
		};
		window.addEventListener('keydown', key);
		return () => {
			cancelAnimationFrame(raf);
			window.removeEventListener('keydown', key);
		};
	});
	let skipped = $state(false);
	function skip() {
		cancelAnimationFrame(raf);
		skipped = true;
		t = END;
	}
	// Move focus to the button once it appears.
	$effect(() => {
		if (buttonP >= 1) btn?.querySelector('button')?.focus();
	});
</script>

<div class="welcome" role="dialog" aria-label="Welcome" onclick={() => t < END && skip()}>
	{#if t >= 3000}
		<div class="bg" style="opacity:{shaderP}"><ShaderAnimation /></div>
	{/if}
	<div class="stack">
		<div class="content" bind:clientHeight={stackH}>
		<svg class="logo" style={logoStyle} width="96" height="96" viewBox="0 0 100 100" aria-hidden="true">
			{#each rows as r, i}
				{#if r.sw > 0.1}
					<rect x={r.sx} y={r.y} width={r.sw} height={r.h} rx={r.h / 2} opacity={r.opacity} />
				{/if}
				{#if !r.one && r.aw > 0.1}
					<rect x={r.ax} y={r.y} width={r.aw} height={r.h} rx={r.h / 2} opacity={r.opacity} />
				{/if}
			{/each}
		</svg>
		<h1><BlurText text={title} play={t >= T.text[0]} instant={skipped} delay={140} stepDuration={0.45} /></h1>
		{#if subtitle}<p style="opacity:{textP}">{subtitle}</p>{/if}
		<div bind:this={btn} class="btn" style="opacity:{buttonP}; transform: translateY({(1 - buttonP) * 8}px)" inert={buttonP < 1}>
			<Button onclick={(e: MouseEvent) => { e.stopPropagation(); onDone(); }}>Continue</Button>
		</div>
		</div>
	</div>
</div>

<style>
	.welcome {
		position: fixed;
		inset: 0;
		z-index: 100;
		background: #030306;
		overflow: hidden;
	}
	.bg {
		position: absolute;
		inset: 0;
	}
	.stack {
		position: relative;
		z-index: 1;
		height: 100%;
		display: grid;
		place-content: center;
		color: #fff;
		text-align: center;
		padding: 1rem;
	}
	/* The block whose height decides how far the K starts below its final place. */
	.content {
		display: grid;
		justify-items: center;
		gap: 1.25rem;
	}
	.logo rect {
		fill: var(--primary);
	}
	h1 {
		margin: 0;
		font-size: clamp(1.75rem, 5vw, 3rem);
		text-shadow: 0 2px 0 rgb(0 0 0 / 0.6);
	}
	p {
		margin: 0;
		color: hsl(0 0% 100% / 0.75);
	}
	.btn {
		padding-bottom: 4px;
	}
</style>
