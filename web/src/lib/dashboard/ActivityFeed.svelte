<script lang="ts">
	// The recent events of this account: paged and searchable on the server, refreshed every 10 s.
	import Pager from '#lib/Pager.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import Badge from '#lib/Badge.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import { ago } from '#lib/time';

	interface Ev { id: number; kind: string; payload: Record<string, string>; createdAt: string }
	const activity = new ServerList<Ev>('activity', '/api/activity', { sort: 'newest', poll: 10000 });
	const HINTS = [{ key: 'kind', values: ['updated', 'changed', 'failed'], text: 'Kind of event' }];

	function describe(e: Ev): { text: string; tone: 'ok' | 'warn' | 'bad' | 'neutral' } {
		const p = e.payload;
		switch (e.kind) {
			case 'ip.changed':
				return { text: `${p.host} is now ${p.ip}`, tone: 'neutral' };
			case 'record.updated':
				return { text: `${p.name} (${p.type}) set to ${p.value}`, tone: 'ok' };
			case 'job.failed':
				return { text: `${p.name} (${p.type}) failed: ${p.error}`, tone: 'bad' };
			default:
				return { text: e.kind, tone: 'neutral' };
		}
	}
	const label: Record<string, string> = { 'ip.changed': 'address', 'record.updated': 'updated', 'job.failed': 'failed' };
</script>

<h2>Activity</h2>
{#if activity.empty}
	<p class="sub">Nothing yet. Events appear here as addresses change.</p>
{:else if activity.items !== null}
	<SearchBox bind:value={activity.q} placeholder="Search activity" label="Search activity" hints={HINTS} />
	{#if activity.noMatch}<p class="sub">No events match “{activity.applied.trim()}”.</p>{/if}
	<ul class="feed">
		{#each activity.items as e (e.id)}
			{@const x = describe(e)}
			<li>
				<Badge tone={x.tone}>{label[e.kind] ?? e.kind}</Badge>
				<span class="msg">{x.text}</span>
				<small>{ago(e.createdAt)}</small>
			</li>
		{/each}
	</ul>
	<Pager pg={activity.pg} total={activity.total} noun="events" />
{/if}

<style>
	h2 {
		margin: 0 0 0.25rem;
		font-size: 1.1rem;
	}
	.sub {
		margin: 0 0 0.75rem;
		color: var(--muted);
		font-size: 0.9rem;
	}
	small {
		color: var(--muted);
	}
	.feed {
		list-style: none;
		margin: 0.5rem 0 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.feed li {
		display: grid;
		grid-template-columns: auto 1fr auto;
		gap: 0.6rem;
		align-items: center;
	}
	.msg {
		overflow-wrap: anywhere;
		min-width: 0;
	}
</style>
