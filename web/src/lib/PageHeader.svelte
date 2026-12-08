<script lang="ts">
	import type { Snippet } from 'svelte';

	// The top of every list page: the title and what the page is for on the left, the buttons for
	// making something on the right, and below them the search and sort of the list. On a phone the
	// buttons go under the title and the search takes the full width.
	let {
		title,
		lead = '',
		actions,
		tools
	}: { title: string; lead?: string; actions?: Snippet; tools?: Snippet } = $props();
</script>

<header class="ph">
	<div class="row">
		<div class="titles">
			<h1>{title}</h1>
			{#if lead}<p class="lead">{lead}</p>{/if}
		</div>
		{#if actions}<div class="actions">{@render actions()}</div>{/if}
	</div>
	{#if tools}<div class="tools">{@render tools()}</div>{/if}
</header>

<style>
	.ph {
		display: grid;
		gap: 1.1rem;
		margin-bottom: 1.5rem;
	}
	.row {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 1rem 1.5rem;
		flex-wrap: wrap;
	}
	.titles {
		min-width: 0;
		flex: 1 1 22rem;
	}
	h1 {
		margin: 0;
	}
	.lead {
		margin: 0.5rem 0 0;
		max-width: 46rem;
		color: var(--muted);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.6rem;
		align-items: center;
		padding-top: 0.2rem;
	}
	.tools {
		display: flex;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.tools:empty {
		display: none;
	}
	@media (max-width: 700px) {
		.titles {
			flex-basis: 100%;
		}
		.actions {
			width: 100%;
		}
	}
</style>
