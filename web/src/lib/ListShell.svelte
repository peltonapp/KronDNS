<script lang="ts">
	// A list as a table of rows: optional column titles, rows laid out on the same grid,
	// and the room of a full page kept free, so the pager and everything below it stay put
	// when the last page has fewer rows (or a row is removed).
	import type { Snippet } from 'svelte';
	import Pager from './Pager.svelte';
	import type { Pagination } from './paginate.svelte';

	let {
		pg,
		total,
		cols,
		heads = [],
		rowRem = 4,
		noun = 'items',
		children
	}: {
		pg: Pagination;
		total: number;
		/** CSS grid-template-columns shared by the titles and every row (desktop). */
		cols: string;
		heads?: string[];
		/** Minimum row height in rem; the reserved page height is this times the page size. */
		rowRem?: number;
		noun?: string;
		children: Snippet;
	} = $props();

	const GAP = 0.6;
	const reserve = $derived(total > pg.size ? `${pg.size * rowRem + (pg.size - 1) * GAP}rem` : '0');
</script>

{#if heads.length}
	<div class="heads" style="--cols: {cols}" aria-hidden="true">
		{#each heads as h}<span>{h}</span>{/each}
	</div>
{/if}
<ul class="rows" style="--cols: {cols}; --row: {rowRem}rem; min-height: {reserve}">
	{@render children()}
</ul>
<Pager {pg} {total} {noun} />

<style>
	.heads,
	.rows :global(li) {
		display: grid;
		grid-template-columns: var(--cols);
		align-items: center;
		column-gap: 0.85rem;
	}
	.heads {
		padding: 0 calc(1rem + 1px) 0.4rem;
		color: var(--muted);
		font-size: 0.78rem;
		font-weight: 700;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
		align-content: start;
	}
	.rows :global(li) {
		min-height: var(--row);
		padding: 0.65rem 1rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--card);
		min-width: 0;
	}
	.rows :global(li.on) {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	/* A phone has no room for columns: each row wraps instead. */
	@media (max-width: 640px) {
		.heads {
			display: none;
		}
		.rows :global(li) {
			display: flex;
			flex-wrap: wrap;
			gap: 0.4rem 0.7rem;
		}
	}
</style>
