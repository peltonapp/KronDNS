<script lang="ts">
	import Logo from './Logo.svelte';
	let { text = 'Loading…' }: { text?: string } = $props();
</script>

<div class="loader">
	<Logo size={56} animated label={text} />
	<p>{text}</p>
</div>

<style>
	.loader {
		display: grid;
		justify-items: center;
		gap: 0.75rem;
		color: var(--muted);
	}
	p {
		margin: 0;
		font-size: 0.9rem;
	}
</style>
