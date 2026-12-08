<script lang="ts">
	import type { Snippet } from 'svelte';
	let { children }: { children: Snippet } = $props();
</script>

<section class="card">{@render children()}</section>

<style>
	.card {
		padding: 1.5rem;
		border-radius: 1rem;
		background: var(--card);
		border: 1px solid var(--border);
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.2),
			0 5px 0 var(--lip);
	}
</style>
