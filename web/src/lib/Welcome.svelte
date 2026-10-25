<script lang="ts">
	// Full-screen welcome, shown once per account. Seven long lines (the rows of the
	// logo) are cut in two and shrink into the K, which then rises while the ring shader,
	// the welcome text and finally the button fade in; a glassy melody plays along.
	//
	// "Continue" runs it backwards: everything fades out, the K sinks back to the middle
	// and becomes a solid block, the block splits into lines, the lines fold into a dot
	// and the screen fades into the dashboard underneath.
	import { onMount } from 'svelte';
	import IconVolume from '@tabler/icons-svelte/icons/volume';
	import IconVolumeOff from '@tabler/icons-svelte/icons/volume-off';
	import BlurText from './BlurText.svelte';
	import Button from './Button.svelte';
	import ShaderAnimation from './ShaderAnimation.svelte';
	import { createChime, setSoundEnabled, soundEnabled } from './chime';
	import { EXIT, EXIT_END, INTRO_END, LINES_AT, SCENE, SCENE_END, clamp, inOut, krows, out } from './kgeom';

	let {
		title,
		subtitle = '',
		onSeen,
		onDone
	}: {
		title: string;
		subtitle?: string;
		/** Called when Continue is pressed, so the server can remember the welcome was seen. */
		onSeen?: () => void;
		/** Called when the exit has finished and the overlay can go. */
		onDone: () => void;
	} = $props();

	const T = SCENE;
	const END = SCENE_END;
	const X = EXIT;
	const X_END = EXIT_END;

	type Span = readonly [number, number];
	let t = $state(0); // intro clock
	let x = $state<number | null>(null); // exit clock, once Continue was pressed
	let stackH = $state(0);
	let btn = $state<HTMLElement | null>(null);
	let sound = $state(soundEnabled());
	const chime = createChime();

	const at = (clock: number, [a, b]: Span) => clamp((clock - a) / (b - a));
	const exiting = $derived(x !== null);
	const xr = (s: Span) => at(x ?? 0, s);

	const fade = $derived(inOut(xr(X.fade)));
	const rise = $derived(x === null ? inOut(at(t, T.rise)) : 1 - inOut(xr(X.derise)));
	const shaderP = $derived(at(t, T.shader) * (1 - fade));
	const textP = $derived(out(at(t, T.text)) * (1 - fade));
	const buttonP = $derived(out(at(t, T.button)) * (1 - fade));
	const screenP = $derived(x === null ? 1 : 1 - inOut(xr(X.overlay)));

	const rects = $derived.by(() => {
		if (x === null) return krows(Math.min(t, INTRO_END));
		if (x < X.collapse[0]) {
			const wide = inOut(xr(X.join)) + inOut(xr(X.extend));
			const fat = inOut(xr(X.fat)) * (1 - inOut(xr(X.split)));
			return krows(INTRO_END, wide, fat);
		}
		return krows(LINES_AT * (1 - inOut(xr(X.collapse))));
	});

	const logoStyle = $derived(
		`transform: translateY(${((stackH - 96) / 2) * (1 - rise)}px) scale(${1 + 1.4 * (1 - rise)}); transform-origin: center;`
	);

	let raf = 0;
	let t0 = 0;
	let x0 = 0;
	function tick() {
		const now = performance.now();
		if (x === null) {
			t = Math.min(END, now - t0);
			if (t < END) raf = requestAnimationFrame(tick);
		} else {
			x = Math.min(X_END, now - x0);
			if (x < X_END) raf = requestAnimationFrame(tick);
			else onDone();
		}
	}

	onMount(() => {
		if (matchMedia('(prefers-reduced-motion: reduce)').matches) {
			onSeen?.();
			onDone();
			return;
		}
		t0 = performance.now();
		raf = requestAnimationFrame(tick);
		if (sound) void chime.intro(title.split(' ').length);
		const key = (e: KeyboardEvent) => {
			if (e.key === 'Escape') skip();
		};
		window.addEventListener('keydown', key);
		return () => {
			cancelAnimationFrame(raf);
			window.removeEventListener('keydown', key);
			chime.close();
		};
	});

	let skipped = $state(false);
	function skip() {
		if (x !== null) {
			// Skipping the exit: straight to the dashboard.
			cancelAnimationFrame(raf);
			x = X_END;
			onDone();
			return;
		}
		if (t >= END) return;
		cancelAnimationFrame(raf);
		skipped = true;
		t = END;
		chime.stop();
	}

	function proceed() {
		if (x !== null) return;
		onSeen?.();
		cancelAnimationFrame(raf);
		t = END;
		x0 = performance.now();
		x = 0;
		raf = requestAnimationFrame(tick);
		if (sound) void chime.outro();
	}

	function toggleSound() {
		sound = !sound;
		setSoundEnabled(sound);
		if (!sound) chime.stop();
	}

	// Move focus to the button once it appears.
	$effect(() => {
		// No focus ring: it would appear on its own, which looks like a glitch.
		if (buttonP >= 1 && !exiting) btn?.querySelector('button')?.focus({ focusVisible: false } as FocusOptions);
	});
</script>

<!-- Clicking anywhere skips the animation; the keyboard has Escape and the button. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<div class="welcome" role="dialog" tabindex="-1" aria-label="Welcome" style="opacity:{screenP}" onclick={skip}>
	{#if t >= T.shader[0]}
		<div class="bg" style="opacity:{shaderP}"><ShaderAnimation duration={3400} /></div>
	{/if}
	<button class="sound" type="button" onclick={(e) => { e.stopPropagation(); toggleSound(); }} aria-pressed={sound} aria-label={sound ? 'Mute sound' : 'Turn sound on'} title={sound ? 'Mute sound' : 'Turn sound on'} style="opacity:{1 - fade}">
		{#if sound}<IconVolume size={20} />{:else}<IconVolumeOff size={20} />{/if}
	</button>
	<div class="stack">
		<div class="content" bind:clientHeight={stackH}>
			<svg class="logo" style={logoStyle} width="96" height="96" viewBox="0 0 100 100" aria-hidden="true">
				{#each rects as r}
					<rect x={r.x} y={r.y} width={r.w} height={r.h} rx={r.rx} opacity={r.o} />
				{/each}
			</svg>
			<h1 style="opacity:{1 - fade}"><BlurText text={title} play={t >= T.text[0]} instant={skipped} delay={140} stepDuration={0.45} /></h1>
			{#if subtitle}<p style="opacity:{textP}">{subtitle}</p>{/if}
			<div bind:this={btn} class="btn" style="opacity:{buttonP}; transform: translateY({(1 - buttonP) * 8}px)" inert={buttonP < 1 || exiting}>
				<Button onclick={(e: MouseEvent) => { e.stopPropagation(); proceed(); }}>Continue</Button>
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
	.sound {
		position: absolute;
		z-index: 2;
		top: 1rem;
		right: 1rem;
		display: grid;
		place-items: center;
		padding: 0.55rem;
		border: 0;
		border-radius: 0.6rem;
		background: hsl(0 0% 100% / 0.1);
		color: hsl(0 0% 100% / 0.8);
		cursor: pointer;
	}
	.sound:hover {
		background: hsl(0 0% 100% / 0.18);
		color: #fff;
	}
	.sound:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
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
