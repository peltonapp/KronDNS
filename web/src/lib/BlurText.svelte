<script lang="ts">
	// Word-by-word blur-in text, after the "BlurText" component (React Bits). The same
	// keyframes are run with the Web Animations API, so no animation library is shipped.
	let {
		text,
		delay = 200,
		animateBy = 'words',
		direction = 'top',
		stepDuration = 0.35,
		play = true,
		instant = false,
		onAnimationComplete
	}: {
		text: string;
		/** Milliseconds between one segment starting and the next. */
		delay?: number;
		animateBy?: 'words' | 'letters';
		direction?: 'top' | 'bottom';
		/** Seconds per keyframe step (there are two steps). */
		stepDuration?: number;
		/** Start when true; segments stay hidden until then. */
		play?: boolean;
		/** Show the final state at once (skipped animations). */
		instant?: boolean;
		onAnimationComplete?: () => void;
	} = $props();

	const parts = $derived(animateBy === 'words' ? text.split(' ') : text.split(''));
	let spans: (HTMLSpanElement | undefined)[] = $state([]);

	$effect(() => {
		if (!play) return;
		const sign = direction === 'top' ? -1 : 1;
		const anims = spans.flatMap((el, i) => {
			if (!el) return [];
			const a = el.animate(
				[
					{ filter: 'blur(10px)', opacity: 0, transform: `translateY(${sign * 50}px)` },
					{ filter: 'blur(5px)', opacity: 0.5, transform: `translateY(${-sign * 5}px)` },
					{ filter: 'blur(0px)', opacity: 1, transform: 'translateY(0)' }
				],
				{ duration: instant ? 0 : stepDuration * 2000, delay: instant ? 0 : i * delay, easing: 'ease', fill: 'both' }
			);
			return [a];
		});
		const last = anims[anims.length - 1];
		last?.finished.then(() => onAnimationComplete?.()).catch(() => {});
		return () => anims.forEach((a) => a.cancel());
	});
</script>

<span class="blur" role="text" aria-label={text}>
	{#each parts as part, i (i)}
		<span bind:this={spans[i]} class="seg" style:opacity={play ? undefined : 0} aria-hidden="true"
			>{part === ' ' ? ' ' : part}{animateBy === 'words' && i < parts.length - 1 ? ' ' : ''}</span
		>
	{/each}
</span>

<style>
	.blur {
		display: inline-flex;
		flex-wrap: wrap;
		justify-content: center;
	}
	.seg {
		display: inline-block;
		will-change: transform, filter, opacity;
	}
</style>
