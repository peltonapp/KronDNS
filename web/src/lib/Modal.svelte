<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		open,
		title,
		onclose,
		children,
		footer,
		wide = false
	}: { open: boolean; title: string; onclose: () => void; children: Snippet; footer?: Snippet; wide?: boolean } = $props();

	let el: HTMLDialogElement;
	const id = `m${Math.random().toString(36).slice(2, 9)}`;

	// The native <dialog> gives a focus trap, Escape handling and an inert page behind it.
	$effect(() => {
		if (open && !el.open) el.showModal();
		if (!open && el.open) el.close();
	});
</script>

<dialog
	bind:this={el}
	class:wide
	aria-labelledby="{id}-t"
	oncancel={(e) => {
		e.preventDefault();
		onclose();
	}}
	onclick={(e) => {
		if (e.target === el) onclose(); // click on the backdrop
	}}
>
	{#if open}
		<div class="panel">
			<h2 id="{id}-t">{title}</h2>
			<div class="body">{@render children()}</div>
			{#if footer}<div class="footer">{@render footer()}</div>{/if}
		</div>
	{/if}
</dialog>

<style>
	dialog {
		width: min(94vw, 28rem);
		max-height: 90vh;
		padding: 0;
		border: 1px solid var(--border);
		border-radius: 1rem;
		background: var(--card);
		color: var(--text);
		box-shadow: 0 6px 0 var(--lip);
		overflow: visible;
	}
	dialog.wide {
		width: min(94vw, 38rem);
	}
	dialog::backdrop {
		background: hsl(0 0% 0% / 0.5);
	}
	dialog[open] {
		animation: pop 160ms ease-out;
	}
	dialog[open]::backdrop {
		animation: fade 160ms ease-out;
	}
	.panel {
		display: grid;
		gap: 1rem;
		padding: 1.5rem;
		max-height: calc(90vh - 6px);
		overflow-y: auto;
	}
	h2 {
		margin: 0;
		font-size: 1.25rem;
	}
	.body {
		display: grid;
		gap: 1rem;
	}
	.body :global(form) {
		display: grid;
		gap: 1rem;
	}
	.footer {
		display: flex;
		justify-content: flex-end;
		gap: 0.75rem;
		flex-wrap: wrap;
		padding-bottom: 4px;
	}
	@keyframes pop {
		from {
			opacity: 0;
			transform: translateY(8px) scale(0.98);
		}
	}
	@keyframes fade {
		from {
			opacity: 0;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		dialog[open],
		dialog[open]::backdrop {
			animation: none;
		}
	}
</style>
