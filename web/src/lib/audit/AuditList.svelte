<script lang="ts">
	// A page of the audit log: who did what, newest first, searchable. The same list serves the
	// whole log (administrators), one host's history, and a person's own account activity.
	import Badge from '#lib/Badge.svelte';
	import Pager from '#lib/Pager.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import Loader from '#lib/Loader.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import { ago } from '#lib/time';
	import { AUDIT_HINTS, describe, type Entry } from '#lib/audit';

	let {
		path,
		storageKey,
		showActor = true,
		search = true,
		empty = 'Nothing has been recorded yet.'
	}: { path: string; storageKey: string; showActor?: boolean; search?: boolean; empty?: string } = $props();

	// svelte-ignore state_referenced_locally
	const list = new ServerList<Entry>(storageKey, path, { sort: 'newest' });
	const SORTS = [
		{ value: 'newest', label: 'Newest first' },
		{ value: 'oldest', label: 'Oldest first' }
	];
	const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'medium' });
	/** For the export link: the same search as on screen. */
	export const query = () => list.applied.trim();
</script>

{#if search && !list.empty && list.items !== null}
	<div class="tools">
		<SearchBox bind:value={list.q} placeholder="Search the log" label="Search the log" hints={AUDIT_HINTS} />
		<SortSelect key={storageKey} options={SORTS} bind:value={list.sort} />
	</div>
{/if}
{#if list.error}<p class="err" role="alert">{list.error}</p>{/if}
{#if list.items === null}
	<Loader text="Loading…" />
{:else if list.empty}
	<p class="none">{empty}</p>
{:else}
	{#if list.noMatch}<p class="none">Nothing matches “{list.applied.trim()}”.</p>{/if}
	<ul class="log">
		{#each list.items as e (e.id)}
			{@const x = describe(e)}
			<li>
				<time datetime={e.at} title={when(e.at)}>{ago(e.at)}</time>
				<span class="what">
					{#if showActor}<strong>{e.actor || 'someone'}</strong>{/if}
					{x.text}
				</span>
				<span class="meta">
					{#if x.tone === 'bad'}<Badge tone="bad">notable</Badge>{/if}
					{#if e.ip}<small class="mono">{e.ip}</small>{/if}
				</span>
			</li>
		{/each}
	</ul>
	<Pager pg={list.pg} total={list.total} noun="entries" />
{/if}

<style>
	.tools {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem 1rem;
		flex-wrap: wrap;
		margin-bottom: 1rem;
	}
	.none {
		margin: 0 0 1rem;
		color: var(--muted);
	}
	.err {
		color: var(--danger);
		font-weight: 600;
	}
	.log {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	.log li {
		display: grid;
		grid-template-columns: 7rem minmax(0, 1fr) auto;
		align-items: baseline;
		gap: 0.75rem;
		padding: 0.6rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--card);
	}
	time {
		color: var(--muted);
		font-size: 0.85rem;
		font-variant-numeric: tabular-nums;
	}
	.what {
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	small {
		color: var(--muted);
	}
	@media (max-width: 640px) {
		.log li {
			grid-template-columns: 1fr;
			gap: 0.15rem;
		}
	}
</style>
