<script lang="ts">
	// The bar that appears while rows are selected: what is selected, the actions that
	// apply to all of them, and a way out (the button, or Escape).
	import type { Snippet } from 'svelte';
	import Button from './Button.svelte';

	let { count, noun = 'selected', onclear, children }: { count: number; noun?: string; onclear: () => void; children: Snippet } = $props();

	function key(e: KeyboardEvent) {
		// Escape belongs to an open dialog or dropdown first.
		if (e.key === 'Escape' && count > 0 && !document.querySelector('dialog[open], [role=listbox]')) onclear();
	}
</script>

<svelte:window onkeydown={key} />

{#if count > 0}
	<div class="bar" role="region" aria-label="Actions for the selected {noun}">
		<span class="n" role="status"><strong>{count}</strong> {noun}</span>
		<div class="acts">{@render children()}</div>
		<Button type="button" variant="secondary" onclick={onclear}>Clear</Button>
	</div>
{/if}

<style>
	.bar {
		position: sticky;
		bottom: 1rem;
		z-index: 15;
		display: flex;
		align-items: center;
		gap: 0.75rem 1rem;
		flex-wrap: wrap;
		margin-top: 1rem;
		padding: 0.7rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.9rem;
		background: var(--card);
		box-shadow: 0 4px 0 var(--lip), 0 10px 24px hsl(var(--shadow) / 0.18);
		animation: rise 160ms ease-out;
	}
	.n {
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}
	.acts {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
		margin-left: auto;
	}
	@keyframes rise {
		from {
			opacity: 0;
			transform: translateY(8px);
		}
	}
	@media (max-width: 560px) {
		.bar {
			bottom: 0.5rem;
			padding: 0.55rem 0.7rem;
			gap: 0.5rem;
		}
		.n {
			flex: 1;
		}
		/* Count and Clear share the first row; the actions get a row of their own. */
		.acts {
			order: 3;
			margin-left: 0;
			width: 100%;
		}
		.acts :global(.btn) {
			flex: 1;
			justify-content: center;
			padding: 0.5rem 0.6rem;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.bar {
			animation: none;
		}
	}
</style>
