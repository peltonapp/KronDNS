<script lang="ts">
	// A flat bar chart of one value per day. Colours come from the theme tokens.
	let { days, label }: { days: { day: string; value: number }[]; label: string } = $props();

	const W = 560;
	const H = 150;
	const pad = { l: 28, r: 4, t: 8, b: 22 };
	const max = $derived(Math.max(1, ...days.map((d) => d.value)));
	const bw = $derived((W - pad.l - pad.r) / days.length);
	const total = $derived(days.reduce((a, d) => a + d.value, 0));
	const fmt = (d: string) => new Date(d + 'T12:00:00Z').toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
</script>

<svg viewBox="0 0 {W} {H}" role="img" aria-label="{label}: {total} in the last {days.length} days" preserveAspectRatio="xMidYMid meet">
	<line class="grid" x1={pad.l} x2={W - pad.r} y1={H - pad.b} y2={H - pad.b} />
	<line class="grid faint" x1={pad.l} x2={W - pad.r} y1={pad.t} y2={pad.t} />
	<text class="axis" x={pad.l - 6} y={pad.t + 4} text-anchor="end">{max}</text>
	<text class="axis" x={pad.l - 6} y={H - pad.b} text-anchor="end">0</text>
	{#each days as d, i}
		{@const h = (d.value / max) * (H - pad.t - pad.b)}
		<rect
			class="bar"
			class:zero={d.value === 0}
			x={pad.l + i * bw + bw * 0.15}
			y={d.value === 0 ? H - pad.b - 2 : H - pad.b - h}
			width={bw * 0.7}
			height={d.value === 0 ? 2 : h}
			rx="3"
		>
			<title>{fmt(d.day)}: {d.value}</title>
		</rect>
	{/each}
	<text class="axis" x={pad.l} y={H - 6}>{fmt(days[0].day)}</text>
	<text class="axis" x={W - pad.r} y={H - 6} text-anchor="end">{fmt(days[days.length - 1].day)}</text>
</svg>

<style>
	svg {
		width: 100%;
		height: auto;
		display: block;
	}
	.bar {
		fill: var(--primary);
	}
	.bar.zero {
		fill: var(--border);
	}
	.grid {
		stroke: var(--border);
		stroke-width: 1;
	}
	.faint {
		stroke-dasharray: 3 4;
	}
	.axis {
		fill: var(--muted);
		font-size: 10px;
		font-family: var(--font-ui);
	}
</style>
