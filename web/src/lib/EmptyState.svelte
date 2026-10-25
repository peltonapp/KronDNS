<script lang="ts">
	import Button from './Button.svelte';

	let {
		icon,
		title,
		text,
		action,
		href,
		onclick
	}: { icon?: any; title: string; text?: string; action: string; href?: string; onclick?: () => void } = $props();
	const Icon = $derived(icon);
</script>

<div class="empty">
	{#if Icon}<div class="ic"><Icon size={30} /></div>{/if}
	<h2>{title}</h2>
	{#if text}<p>{text}</p>{/if}
	{#if href}<Button {href}>{action}</Button>{:else}<Button {onclick}>{action}</Button>{/if}
</div>

<style>
	.empty {
		display: grid;
		justify-items: center;
		gap: 0.6rem;
		text-align: center;
		padding: 2.5rem 1rem;
		border: 2px dashed var(--border);
		border-radius: 1rem;
	}
	.ic {
		display: grid;
		place-items: center;
		width: 4rem;
		height: 4rem;
		border-radius: 50%;
		background: var(--secondary);
		color: var(--muted);
		box-shadow: 0 3px 0 var(--lip);
	}
	h2 {
		margin: 0.4rem 0 0;
		font-size: 1.2rem;
	}
	p {
		margin: 0 0 0.75rem;
		color: var(--muted);
		max-width: 28rem;
	}
</style>
