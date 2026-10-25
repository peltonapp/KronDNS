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
		background: hsl(150 55% 88%);
		color: hsl(150 60% 22%);
		border-color: hsl(150 40% 70%);
	}
	.warn {
		background: hsl(40 90% 86%);
		color: hsl(35 80% 25%);
		border-color: hsl(40 60% 68%);
	}
	.bad {
		background: hsl(355 80% 90%);
		color: hsl(355 65% 30%);
		border-color: hsl(355 55% 72%);
	}
	@media (prefers-color-scheme: dark) {
		.ok {
			background: hsl(150 35% 16%);
			color: hsl(150 50% 75%);
			border-color: hsl(150 30% 28%);
		}
		.warn {
			background: hsl(40 40% 16%);
			color: hsl(40 70% 72%);
			border-color: hsl(40 35% 28%);
		}
		.bad {
			background: hsl(355 40% 17%);
			color: hsl(355 70% 78%);
			border-color: hsl(355 35% 30%);
		}
	}
</style>
