<script lang="ts">
	// Shows nothing for the first 200 ms, so quick loads never flash a spinner. The
	// space stays reserved so the layout does not jump when it appears.
	import Logo from './Logo.svelte';
	let { text = 'Loading…', delay = 200 }: { text?: string; delay?: number } = $props();

	let show = $state(false);
	$effect(() => {
		const id = setTimeout(() => (show = true), delay);
		return () => clearTimeout(id);
	});
</script>

<div class="loader" class:show>
	{#if show}
		<Logo size={64} animated label={text} />
		<p>{text}</p>
	{/if}
</div>

<style>
	.loader {
		display: grid;
		justify-items: center;
		align-content: center;
		gap: 0.75rem;
		min-height: 6.5rem;
		color: var(--muted);
		opacity: 0;
	}
	.loader.show {
		opacity: 1;
		animation: appear 200ms ease-out;
	}
	@keyframes appear {
		from {
			opacity: 0;
		}
	}
	p {
		margin: 0;
		font-size: 0.9rem;
	}
	@media (prefers-reduced-motion: reduce) {
		.loader.show {
			animation: none;
		}
	}
</style>
