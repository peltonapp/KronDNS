<script lang="ts">
	let { tone = 'neutral', children }: { tone?: 'ok' | 'warn' | 'bad' | 'neutral'; children: import('svelte').Snippet } = $props();
</script>

<span class="badge {tone}">{@render children()}</span>

<style>
	.badge {
		display: inline-block;
		padding: 0.1rem 0.6rem;
		border-radius: 1rem;
		font-size: 0.78rem;
		font-weight: 700;
		text-transform: capitalize;
		background: var(--secondary);
		color: var(--text);
		border: 1px solid var(--border);
	}
	.ok {
		background: var(--ok-bg);
		color: var(--ok-fg);
		border-color: var(--ok-bd);
	}
	.warn {
		background: var(--warn-bg);
		color: var(--warn-fg);
		border-color: var(--warn-bd);
	}
	.bad {
		background: var(--bad-bg);
		color: var(--bad-fg);
		border-color: var(--bad-bd);
	}
</style>
