<script lang="ts">
	// A copy button that says what happened: the icon turns into a check with a small
	// "Copied" bubble, or a cross with "Copy failed" when the browser refuses.
	import IconCopy from '@tabler/icons-svelte/icons/copy';
	import IconCheck from '@tabler/icons-svelte/icons/check';
	import IconX from '@tabler/icons-svelte/icons/x';
	import Button from './Button.svelte';
	import { copyText } from './copy';

	let {
		text,
		label = 'Copy',
		variant = 'icon',
		buttonText
	}: {
		text: string;
		/** Accessible name, e.g. "Copy token". */
		label?: string;
		/** `icon` is a small icon button; `button` is a labelled secondary button. */
		variant?: 'icon' | 'button';
		/** Visible label for the `button` variant. Defaults to `label`. */
		buttonText?: string;
	} = $props();

	let phase = $state<'idle' | 'ok' | 'fail'>('idle');
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function copy() {
		phase = (await copyText(text)) ? 'ok' : 'fail';
		clearTimeout(timer);
		timer = setTimeout(() => (phase = 'idle'), 1800);
	}
	$effect(() => () => clearTimeout(timer));
	const said = $derived(phase === 'ok' ? 'Copied' : phase === 'fail' ? 'Copy failed' : '');
</script>

{#if variant === 'button'}
	<Button type="button" variant="secondary" onclick={copy}>
		{#if phase === 'ok'}<IconCheck size={18} />{:else if phase === 'fail'}<IconX size={18} />{:else}<IconCopy size={18} />{/if}
		<!-- Both labels share one cell, so the button keeps its width while the text changes. -->
		<span class="labels">
			<span class:gone={phase !== 'idle'}>{buttonText ?? label}</span>
			<span class="alt" class:gone={phase === 'idle'}>{phase === 'fail' ? 'Copy failed' : 'Copied'}</span>
		</span>
	</Button>
{:else}
	<span class="wrap">
		<button type="button" class="icon" class:ok={phase === 'ok'} class:fail={phase === 'fail'} aria-label={label} onclick={copy}>
			{#if phase === 'ok'}<IconCheck size={18} stroke={2.5} />{:else if phase === 'fail'}<IconX size={18} stroke={2.5} />{:else}<IconCopy size={18} />{/if}
		</button>
		{#if phase !== 'idle'}<span class="tip" class:fail={phase === 'fail'} aria-hidden="true">{said}</span>{/if}
	</span>
{/if}
<span class="sr" role="status">{said}</span>

<style>
	.wrap {
		position: relative;
		display: inline-flex;
	}
	.icon {
		display: grid;
		place-items: center;
		padding: 0.45rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
		transition: color 120ms ease, background 120ms ease;
	}
	.icon:hover {
		background: var(--secondary);
		color: var(--text);
	}
	.icon:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 1px;
	}
	.icon.ok {
		color: hsl(150 60% 32%);
		background: hsl(150 50% 50% / 0.16);
	}
	.icon.fail {
		color: var(--danger);
		background: hsl(355 80% 55% / 0.14);
	}
	.icon :global(svg) {
		animation: pop 220ms cubic-bezier(0.34, 1.56, 0.64, 1);
	}
	@keyframes pop {
		from {
			transform: scale(0.5);
		}
	}
	.tip {
		position: absolute;
		bottom: calc(100% + 6px);
		left: 50%;
		transform: translateX(-50%);
		padding: 0.25rem 0.55rem;
		border-radius: 0.45rem;
		background: var(--text);
		color: var(--bg);
		font-size: 0.78rem;
		font-weight: 600;
		white-space: nowrap;
		pointer-events: none;
		animation: tip 180ms ease-out;
	}
	.tip.fail {
		background: var(--danger);
		color: white;
	}
	@keyframes tip {
		from {
			opacity: 0;
			transform: translate(-50%, 4px);
		}
	}
	.labels {
		display: inline-grid;
	}
	.labels > span {
		grid-area: 1 / 1;
		text-align: left;
	}
	.gone {
		visibility: hidden;
	}
	.sr {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
	@media (prefers-reduced-motion: reduce) {
		.icon :global(svg),
		.tip {
			animation: none;
		}
	}
</style>
