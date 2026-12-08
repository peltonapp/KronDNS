<script lang="ts">
	import IconLeft from '@tabler/icons-svelte/icons/chevron-left';
	import IconRight from '@tabler/icons-svelte/icons/chevron-right';
	import Select from './Select.svelte';
	import { PAGE_SIZES, type Pagination } from './paginate.svelte';

	let { pg, total, noun = 'items' }: { pg: Pagination; total: number; noun?: string } = $props();

	const pages = $derived(pg.pages(total));
	const page = $derived(Math.min(pg.page, pages));
	const from = $derived(total === 0 ? 0 : (page - 1) * pg.size + 1);
	const to = $derived(Math.min(total, page * pg.size));

	// A list that shrank (a deleted row, a filter) must not leave us past its end.
	$effect(() => {
		if (pg.page > pages) pg.page = pages;
	});

	// First, last, the current page and its neighbours; gaps become an ellipsis.
	const shown = $derived.by(() => {
		const set = new Set([1, pages, page - 1, page, page + 1].filter((n) => n >= 1 && n <= pages));
		const out: (number | '…')[] = [];
		let last = 0;
		for (const n of [...set].sort((a, b) => a - b)) {
			if (n - last > 1) out.push('…');
			out.push(n);
			last = n;
		}
		return out;
	});
</script>

{#if total > PAGE_SIZES[0]}
	<nav class="pager" aria-label="Pagination">
		<span class="count" aria-live="polite">{from}-{to} of {total} {noun}</span>
		<div class="ctl">
			<button type="button" class="step" disabled={page <= 1} onclick={() => (pg.page = page - 1)} aria-label="Previous page"><IconLeft size={16} /></button>
			{#each shown as n}
				{#if n === '…'}<span class="gap" aria-hidden="true">…</span>
				{:else}<button type="button" class="num" class:on={n === page} aria-current={n === page ? 'page' : undefined} aria-label="Page {n}" onclick={() => (pg.page = n)}>{n}</button>{/if}
			{/each}
			<button type="button" class="step" disabled={page >= pages} onclick={() => (pg.page = page + 1)} aria-label="Next page"><IconRight size={16} /></button>
		</div>
		<div class="size">
			<span>Per page</span>
			<Select
				value={String(pg.size)}
				options={PAGE_SIZES.map((n) => ({ value: String(n), label: String(n) }))}
				compact
				label="Items per page"
				onselect={(v) => pg.setSize(Number(v))}
			/>
		</div>
	</nav>
{/if}

<style>
	.pager {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem 1.25rem;
		flex-wrap: wrap;
		margin-top: 1rem;
		color: var(--muted);
		font-size: 0.88rem;
	}
	.count {
		font-variant-numeric: tabular-nums;
	}
	.ctl {
		display: flex;
		align-items: center;
		gap: 0.3rem;
	}
	.step,
	.num {
		min-width: 2rem;
		height: 2rem;
		display: grid;
		place-items: center;
		padding: 0 0.4rem;
		border: 1px solid var(--border);
		border-radius: 0.55rem;
		background: var(--card);
		color: var(--text);
		font: 600 0.85rem var(--font-ui);
		font-variant-numeric: tabular-nums;
		cursor: pointer;
		box-shadow: 0 2px 0 var(--lip);
		transition: transform 80ms ease, box-shadow 80ms ease;
	}
	.step:hover:not(:disabled),
	.num:hover:not(.on) {
		background: var(--secondary);
	}
	.step:active:not(:disabled),
	.num:active:not(.on) {
		transform: translateY(1px);
		box-shadow: 0 1px 0 var(--lip);
	}
	.step:disabled {
		opacity: 0.45;
		cursor: default;
		box-shadow: none;
	}
	.num.on {
		background: var(--primary);
		border-color: var(--primary-lip);
		color: white;
		box-shadow: 0 2px 0 var(--primary-lip);
		cursor: default;
	}
	.step:focus-visible,
	.num:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
	}
	.gap {
		padding: 0 0.15rem;
	}
	.size {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	@media (max-width: 560px) {
		.pager {
			justify-content: center;
		}
		.count {
			width: 100%;
			text-align: center;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.step,
		.num {
			transition: none;
		}
	}
</style>
