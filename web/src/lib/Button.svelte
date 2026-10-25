<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';

	interface Props extends HTMLButtonAttributes {
		variant?: 'primary' | 'secondary' | 'danger';
		href?: string;
		/** A link to another site: opens in a new tab without handing it this page. */
		external?: boolean;
		children: Snippet;
	}
	let { variant = 'primary', href, external = false, children, ...rest }: Props = $props();
</script>

<!-- A physical-looking key: the "lip" is a hard bottom shadow that collapses on press. -->
{#if href}
	<a class="btn {variant}" {href} target={external ? '_blank' : undefined} rel={external ? 'noopener noreferrer' : undefined}>{@render children()}</a>
{:else}
	<button class="btn {variant}" {...rest}>{@render children()}</button>
{/if}

<style>
	.btn {
		--face: var(--primary);
		--lip-color: var(--primary-lip);
		--fg: white;
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.65rem 1.2rem;
		border: 0;
		border-radius: 0.75rem;
		font: 600 0.95rem var(--font-ui);
		color: var(--fg);
		text-decoration: none;
		cursor: pointer;
		background: var(--face);
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.25),
			0 4px 0 var(--lip-color);
		transform: translateY(0);
		transition:
			transform 80ms ease,
			box-shadow 80ms ease,
			filter 120ms ease;
	}
	.btn:hover {
		filter: brightness(1.06);
	}
	.btn:active {
		transform: translateY(3px);
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.15),
			0 1px 0 var(--lip-color);
	}
	.btn:focus-visible {
		outline: 3px solid var(--primary);
		outline-offset: 3px;
	}
	.btn:disabled {
		opacity: 0.55;
		cursor: not-allowed;
		transform: none;
	}
	.secondary {
		--face: var(--card);
		--lip-color: var(--lip);
		--fg: var(--text);
	}
	.danger {
		--face: var(--danger);
		--lip-color: var(--danger-lip);
	}
	@media (prefers-reduced-motion: reduce) {
		.btn {
			transition: none;
		}
	}
</style>
