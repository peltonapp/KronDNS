<script lang="ts">
	// "Record K": a K built from stacked rounded bars, like rows of a zone file.
	// Below 28px the compact 5-row variant keeps the bars legible (favicon, tabs).
	let {
		size = 48,
		animated = false,
		label = 'KronDNS'
	}: { size?: number; animated?: boolean; label?: string } = $props();

	const full = { rows: 7, h: 8, step: 12, y0: 10, right: [72, 62, 52, 42, 52, 62, 72] };
	const compact = { rows: 5, h: 12, step: 18, y0: 8, right: [70, 54, 40, 54, 70] };
	const g = $derived(size < 28 ? compact : full);
</script>

<svg
	class:animated
	width={size}
	height={size}
	viewBox="0 0 100 100"
	role={animated ? 'status' : 'img'}
	aria-label={label}
>
	{#each g.right as x, i}
		<rect class="stem" x="14" y={g.y0 + i * g.step} width="22" height={g.h} rx={g.h / 2} />
		<rect
			class="arm"
			{x}
			y={g.y0 + i * g.step}
			width="22"
			height={g.h}
			rx={g.h / 2}
			style="--i: {i}; --n: {g.rows}"
		/>
	{/each}
</svg>

<style>
	rect {
		fill: var(--primary);
	}
	/* Loader: the arms slide out of the stem one row at a time, hold, then retract. */
	.animated .arm {
		animation: arm 1.4s cubic-bezier(0.4, 0, 0.2, 1) infinite;
		animation-delay: calc(var(--i) * 70ms);
		transform-box: fill-box;
		transform-origin: left center;
	}
	@keyframes arm {
		0%,
		100% {
			transform: translateX(-52px) scaleX(0.4);
			opacity: 0;
		}
		35%,
		65% {
			transform: none;
			opacity: 1;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.animated .arm {
			animation: none;
		}
	}
</style>
