<script lang="ts">
	// The row above a list: a checkbox that selects the rows on this page, and once the
	// whole page is selected a link to select every row of every page.
	import Check from './Check.svelte';
	import type { Selection } from './selection.svelte';

	type K = string | number;
	let {
		sel,
		page,
		all,
		noun = 'items'
	}: { sel: Selection<any>; page: K[]; all: K[]; noun?: string } = $props();

	const onPage = $derived(page.filter((k) => sel.has(k)).length);
	const pageFull = $derived(page.length > 0 && onPage === page.length);
	const allFull = $derived(all.length > 0 && all.every((k) => sel.has(k)));
</script>

{#if all.length > 1}
	<div class="head">
		<Check
			label={pageFull ? `Clear the ${page.length} ${noun} on this page` : `Select the ${page.length} ${noun} on this page`}
			checked={pageFull}
			indeterminate={onPage > 0 && !pageFull}
			onclick={() => sel.setMany(page, !pageFull)}
		/>
		<span class="txt">
			{#if sel.count === 0}Select {noun}{:else}{sel.count} of {all.length} selected{/if}
		</span>
		{#if pageFull && !allFull && all.length > page.length}
			<button type="button" class="link" onclick={() => sel.setMany(all, true)}>Select all {all.length}</button>
		{/if}
		<span class="tip">Shift-click to select a range</span>
	</div>
{/if}

<style>
	.head {
		display: flex;
		align-items: center;
		gap: 0.65rem;
		margin: 0 0 0.75rem;
		padding: 0 0.15rem;
		color: var(--muted);
		font-size: 0.9rem;
		flex-wrap: wrap;
	}
	.txt {
		font-variant-numeric: tabular-nums;
	}
	.link {
		padding: 0;
		border: 0;
		background: none;
		color: var(--primary);
		font: inherit;
		font-weight: 700;
		cursor: pointer;
	}
	.link:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
	}
	.tip {
		margin-left: auto;
		font-size: 0.82rem;
	}
	@media (max-width: 560px) {
		.tip {
			display: none;
		}
	}
</style>
