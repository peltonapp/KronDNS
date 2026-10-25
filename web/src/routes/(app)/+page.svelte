<script lang="ts">
	import Pager from '#lib/Pager.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import { api, ApiError } from '#lib/api';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import BarChart from '#lib/BarChart.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Loader from '#lib/Loader.svelte';
	import IconCheck from '@tabler/icons-svelte/icons/check';

	interface Ev { id: number; kind: string; payload: Record<string, string>; createdAt: string }
	// The activity feed is its own paged, searchable list; it follows new events every 10 s.
	const activity = new ServerList<Ev>('activity', '/api/activity', { sort: 'newest', poll: 10000 });
	const HINTS = [{ key: 'kind', values: ['updated', 'changed', 'failed'], text: 'Kind of event' }];

	interface Dash {
		hosts: number;
		credentials: number;
		records: { total: number; ok: number; pending: number; error: number; drifted: number };
		ips: { ipv4?: string; ipv6?: string; ipv4Host?: string; ipv6Host?: string; updatedAt?: string };
		updates24h: number;
		failed24h: number;
		chart: { day: string; updates: number; changes: number; failed: number }[];
	}

	let { data } = $props();
	let d = $state<Dash | null>(null);
	let error = $state('');

	async function load() {
		try {
			d = await api<Dash>('/api/dashboard');
			error = '';
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not load the dashboard';
		}
	}
	$effect(() => {
		load();
		const t = setInterval(load, 10000);
		return () => clearInterval(t);
	});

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
	// --- first-steps checklist ---------------------------------------------
	const steps = $derived([
		{ done: (d?.credentials ?? 0) > 0, title: 'Create a credential', text: 'Give KronDNS access to your DNS provider. It is checked right away and stored encrypted.', action: 'Create credential', href: '/providers?add=1' },
		{ done: (d?.hosts ?? 0) > 0, title: 'Add your first host', text: 'Enter the domain and choose where its address comes from.', action: 'Add host', href: '/hosts?add=1' },
		{ done: (d?.records.ok ?? 0) > 0, title: 'See the first update land', text: 'Once an address is known, KronDNS writes the record. This step completes by itself.', action: '', href: '' }
	]);
	const doneCount = $derived(steps.filter((x) => x.done).length);
	const allDone = $derived(doneCount === steps.length);
	const firstOpen = $derived(steps.findIndex((x) => !x.done));
	// If the last step completes while you watch, say so for a moment instead of just vanishing.
	let sawIncomplete = $state(false);
	let celebrate = $state(false);
	$effect(() => {
		if (!d) return;
		if (!allDone) sawIncomplete = true;
		else if (sawIncomplete && !celebrate) {
			celebrate = true;
			setTimeout(() => (celebrate = false), 7000);
			sawIncomplete = false;
		}
	});

	const healthy = $derived(d ? d.records.total > 0 && d.records.ok === d.records.total : false);
</script>

<div class="top">
	<div>
		<h1>Dashboard</h1>
		<p class="lead">Hello, {data.user?.displayName}.</p>
	</div>
</div>

{#if error}<p class="err" role="alert">{error}</p>{/if}

{#if d === null}
	<Loader text="Loading…" />
{:else}
	{#if !allDone || celebrate}
		<Card>
			<div class="chk">
				<div class="chk-head">
					<h2>{allDone ? "You're all set" : "Let's get your first domain online"}</h2>
					<span class="count">{doneCount} of {steps.length}</span>
				</div>
				<div class="prog" role="progressbar" aria-label="Setup progress" aria-valuemin="0" aria-valuemax={steps.length} aria-valuenow={doneCount}>
					<span style="width: {(doneCount / steps.length) * 100}%"></span>
				</div>
				<ol class="steps">
					{#each steps as st, i}
						<li class:done={st.done} class:current={i === firstOpen}>
							<span class="dot" aria-hidden="true">{#if st.done}<IconCheck size={16} stroke={3} />{:else}{i + 1}{/if}</span>
							<div class="stxt">
								<strong>{st.title}</strong>
								<small>{st.done ? 'Done' : st.text}</small>
							</div>
							{#if !st.done && st.action}
								<Button variant={i === firstOpen ? 'primary' : 'secondary'} href={st.href}>{st.action}</Button>
							{:else if !st.done}
								<span class="wait">{firstOpen === i ? 'Waiting…' : ''}</span>
							{/if}
						</li>
					{/each}
				</ol>
			</div>
		</Card>
	{/if}
	{#if d.hosts > 0}
	<div class="ips">
		{#each [['IPv4', d.ips.ipv4, d.ips.ipv4Host], ['IPv6', d.ips.ipv6, d.ips.ipv6Host]] as [name, ip, host]}
			<Card>
				<div class="ipcard">
					<span class="k">Current {name}</span>
					{#if ip}
						<div class="val">
							<span class="mono big">{ip}</span>
							<CopyButton text={ip as string} label="Copy {name} address" />
						</div>
						<small>{host} · updated {ago(d.ips.updatedAt)}</small>
					{:else}
						<span class="mono big dim">not seen yet</span>
						<small>{name === 'IPv6' ? 'Normal if your network has no IPv6.' : 'Waiting for the first report.'}</small>
					{/if}
				</div>
			</Card>
		{/each}
	</div>

	<div class="stats">
		<Card>
			<span class="k">Hosts</span>
			<span class="num">{d.hosts}</span>
		</Card>
		<Card>
			<span class="k">Records healthy</span>
			<span class="num">{d.records.ok}<span class="of"> / {d.records.total}</span></span>
			{#if d.records.error}<Badge tone="bad">{d.records.error} failing</Badge>
			{:else if d.records.pending}<Badge tone="warn">{d.records.pending} pending</Badge>
			{:else if healthy}<Badge tone="ok">all good</Badge>{/if}
		</Card>
		<Card>
			<span class="k">Updates, 24 h</span>
			<span class="num">{d.updates24h}</span>
		</Card>
		<Card>
			<span class="k">Failures, 24 h</span>
			<span class="num" class:bad={d.failed24h > 0}>{d.failed24h}</span>
		</Card>
	</div>

	<div class="cols">
		<Card>
			<h2>Record updates</h2>
			<p class="sub">Per day, last 14 days</p>
			<BarChart label="Record updates" days={d.chart.map((c) => ({ day: c.day, value: c.updates }))} />
		</Card>
		<Card>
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
		</Card>
	</div>
	{/if}
{/if}

<style>
	.top h1 {
		margin: 0;
	}
	.lead {
		margin: 0.25rem 0 1.5rem;
		color: var(--muted);
	}
	h2 {
		margin: 0 0 0.25rem;
		font-size: 1.1rem;
	}
	.sub {
		margin: 0 0 0.75rem;
		color: var(--muted);
		font-size: 0.9rem;
	}
	.ips,
	.stats {
		display: grid;
		gap: 1rem;
		margin-bottom: 1rem;
	}
	.ips {
		grid-template-columns: repeat(2, 1fr);
	}
	.stats {
		grid-template-columns: repeat(4, 1fr);
	}
	.cols {
		display: grid;
		grid-template-columns: 1.1fr 1fr;
		gap: 1rem;
		align-items: start;
	}
	@media (max-width: 1000px) {
		.stats {
			grid-template-columns: repeat(2, 1fr);
		}
		.cols {
			grid-template-columns: 1fr;
		}
	}
	@media (max-width: 560px) {
		.ips {
			grid-template-columns: 1fr;
		}
	}
	.ipcard,
	.stats :global(.card) {
		display: grid;
		gap: 0.4rem;
		align-content: start;
	}
	.k {
		color: var(--muted);
		font-size: 0.85rem;
		font-weight: 600;
	}
	.val {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.big {
		font-size: 1.35rem;
		font-weight: 700;
		overflow-wrap: anywhere;
	}
	.dim {
		color: var(--muted);
		font-weight: 500;
	}
	small {
		color: var(--muted);
	}
	.num {
		font-size: 2rem;
		font-weight: 800;
		line-height: 1.1;
	}
	.num.bad {
		color: var(--danger);
	}
	.of {
		font-size: 1.1rem;
		color: var(--muted);
		font-weight: 600;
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
	.chk {
		display: grid;
		gap: 0.9rem;
	}
	.chk-head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		gap: 1rem;
	}
	.chk-head h2 {
		margin: 0;
	}
	.count {
		color: var(--muted);
		font-weight: 700;
		font-size: 0.9rem;
	}
	.prog {
		height: 0.6rem;
		border-radius: 1rem;
		background: var(--bg);
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
		overflow: hidden;
	}
	.prog span {
		display: block;
		height: 100%;
		border-radius: 1rem;
		background: var(--primary);
		transition: width 500ms cubic-bezier(0.4, 0, 0.2, 1);
	}
	.steps {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 0.9rem;
		padding: 0.75rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--bg);
		flex-wrap: wrap;
		transition: opacity 200ms ease;
	}
	.steps li:not(.done):not(.current) {
		opacity: 0.75;
	}
	.steps li.current {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.dot {
		display: grid;
		place-items: center;
		flex: none;
		width: 1.8rem;
		height: 1.8rem;
		border-radius: 50%;
		border: 2px solid var(--border);
		font-weight: 800;
		font-size: 0.85rem;
		color: var(--muted);
		transition: background 250ms ease, border-color 250ms ease;
	}
	li.current .dot {
		border-color: var(--primary);
		color: var(--primary);
	}
	li.done .dot {
		background: var(--ok-solid);
		border-color: var(--ok-solid);
		color: white;
	}
	.stxt {
		display: grid;
		flex: 1;
		min-width: 12rem;
	}
	.stxt small {
		color: var(--muted);
	}
	li.done .stxt strong {
		text-decoration: line-through;
		text-decoration-color: var(--muted);
	}
	.wait {
		color: var(--muted);
		font-weight: 600;
		font-size: 0.9rem;
	}
	@media (prefers-reduced-motion: reduce) {
		.prog span,
		.dot,
		.steps li {
			transition: none;
		}
	}
	.icon {
		display: grid;
		place-items: center;
		padding: 0.35rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.icon:hover {
		background: var(--secondary);
		color: var(--text);
	}
	.err {
		color: var(--danger);
		font-weight: 600;
	}
</style>
