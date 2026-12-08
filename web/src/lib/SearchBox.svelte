<script lang="ts">
	// The search field above a list. Words narrow the list; "key:value" words filter it.
	// The (i) button lists the filters the list understands, and a click on one adds it.
	import IconSearch from '@tabler/icons-svelte/icons/search';
	import IconX from '@tabler/icons-svelte/icons/x';
	import IconInfo from '@tabler/icons-svelte/icons/info-circle';

	export interface Hint {
		key: string;
		values: string[];
		text: string;
	}
	let {
		value = $bindable(''),
		placeholder = 'Search',
		label = 'Search',
		hints = []
	}: { value?: string; placeholder?: string; label?: string; hints?: Hint[] } = $props();

	let help = $state(false);
	let input = $state<HTMLInputElement | null>(null);
	let root = $state<HTMLElement | null>(null);

	// The panel closes on a click anywhere else, or Escape.
	function outside(e: MouseEvent) {
		if (help && root && !root.contains(e.target as Node)) help = false;
	}
	function key(e: KeyboardEvent) {
		if (e.key === 'Escape' && help) help = false;
	}

	function add(token: string) {
		const t = value.trimEnd();
		value = (t ? t + ' ' : '') + token + ' ';
		input?.focus();
	}
</script>

<svelte:window onclick={outside} onkeydown={key} />

<div class="search" bind:this={root}>
	<div class="box">
		<IconSearch size={18} />
		<input bind:this={input} type="search" {placeholder} aria-label={label} bind:value spellcheck="false" autocapitalize="off" autocomplete="off" />
		{#if value}
			<button type="button" class="ico" aria-label="Clear the search" onclick={() => { value = ''; input?.focus(); }}><IconX size={16} /></button>
		{/if}
		{#if hints.length}
			<button type="button" class="ico" class:on={help} aria-label="Search filters" aria-expanded={help} onclick={() => (help = !help)}><IconInfo size={18} /></button>
		{/if}
	</div>
	{#if help}
		<div class="help">
			<p>Type words to search, or add filters. Several filters of one kind match any of them, different kinds must all match.</p>
			<ul>
				{#each hints as h}
					<li>
						<code>{h.key}:</code>
						<span>{h.text}</span>
						<span class="chips">
							{#each h.values as v}<button type="button" class="chip" onclick={() => add(`${h.key}:${v}`)}>{v}</button>{/each}
						</span>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</div>

<style>
	.search {
		position: relative;
		min-width: min(100%, 15rem);
		flex: 1 1 15rem;
		max-width: 26rem;
	}
	.box {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		padding: 0 0.4rem 0 0.75rem;
		border: 1px solid var(--border);
		border-radius: 0.7rem;
		background: var(--card);
		color: var(--muted);
	}
	.box:focus-within {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	input {
		flex: 1;
		min-width: 0;
		padding: 0.6rem 0;
		border: 0;
		outline: 0;
		background: transparent;
		color: var(--text);
		font: inherit;
		font-size: 0.95rem;
	}
	input::-webkit-search-cancel-button {
		display: none;
	}
	.ico {
		display: grid;
		place-items: center;
		padding: 0.35rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.ico:hover,
	.ico.on {
		background: var(--secondary);
		color: var(--text);
	}
	.ico:focus-visible {
		outline: 2px solid var(--primary);
	}
	.help {
		position: absolute;
		z-index: 20;
		top: calc(100% + 0.4rem);
		left: 0;
		width: min(26rem, 90vw);
		padding: 0.8rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--card);
		box-shadow: 0 4px 0 var(--lip), 0 10px 24px hsl(var(--shadow) / 0.18);
		font-size: 0.88rem;
	}
	.help p {
		margin: 0 0 0.6rem;
		color: var(--muted);
	}
	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	li {
		display: grid;
		gap: 0.2rem;
	}
	code {
		font-family: var(--font-mono);
		font-weight: 700;
	}
	li > span:not(.chips) {
		color: var(--muted);
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.35rem;
	}
	.chip {
		padding: 0.15rem 0.55rem;
		border: 1px solid var(--border);
		border-radius: 999px;
		background: var(--bg);
		color: var(--text);
		font: 600 0.8rem var(--font-mono);
		cursor: pointer;
	}
	.chip:hover {
		border-color: var(--primary);
	}
</style>
