<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import { ago } from '$lib/time';
	import Badge from '$lib/Badge.svelte';
	import BarChart from '$lib/BarChart.svelte';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Loader from '$lib/Loader.svelte';
	import IconCopy from '@tabler/icons-svelte/icons/copy';
	import IconCheck from '@tabler/icons-svelte/icons/check';

	interface Dash {
		hosts: number;
		records: { total: number; ok: number; pending: number; error: number; drifted: number };
		ips: { ipv4?: string; ipv6?: string; ipv4Host?: string; ipv6Host?: string; updatedAt?: string };
		updates24h: number;
		failed24h: number;
		chart: { day: string; updates: number; changes: number; failed: number }[];
		activity: { id: number; kind: string; payload: Record<string, string>; createdAt: string }[];
	}

	let { data } = $props();
	let d = $state<Dash | null>(null);
	let error = $state('');
	let copied = $state('');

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

	async function copy(key: string, value: string) {
		await navigator.clipboard?.writeText(value);
		copied = key;
		setTimeout(() => (copied = ''), 1500);
	}

	function describe(e: Dash['activity'][number]): { text: string; tone: 'ok' | 'warn' | 'bad' | 'neutral' } {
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
{:else if d.hosts === 0}
	<Card>
		<h2>Let's get your first domain online</h2>
		<ol class="steps">
			<li><strong>Create a credential</strong><small>Give KronDNS access to your DNS provider.</small></li>
			<li><strong>Add a host</strong><small>Enter the domain and pick where its address comes from.</small></li>
			<li><strong>Relax</strong><small>KronDNS keeps the record up to date, and tells you here if something fails.</small></li>
		</ol>
		<div class="row"><Button href="/hosts">Add a host</Button><Button variant="secondary" href="/providers">Credentials</Button></div>
	</Card>
{:else}
	<div class="ips">
		{#each [['IPv4', d.ips.ipv4, d.ips.ipv4Host], ['IPv6', d.ips.ipv6, d.ips.ipv6Host]] as [name, ip, host]}
			<Card>
				<div class="ipcard">
					<span class="k">Current {name}</span>
					{#if ip}
						<div class="val">
							<span class="mono big">{ip}</span>
							<button class="icon" aria-label="Copy {name} address" onclick={() => copy(name as string, ip as string)}>
								{#if copied === name}<IconCheck size={18} />{:else}<IconCopy size={18} />{/if}
							</button>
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
			{#if d.activity.length === 0}
				<p class="sub">Nothing yet. Events appear here as addresses change.</p>
			{:else}
				<ul class="feed">
					{#each d.activity as e (e.id)}
						{@const x = describe(e)}
						<li>
							<Badge tone={x.tone}>{label[e.kind] ?? e.kind}</Badge>
							<span class="msg">{x.text}</span>
							<small>{ago(e.createdAt)}</small>
						</li>
					{/each}
				</ul>
			{/if}
		</Card>
	</div>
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
	.steps {
		margin: 0.75rem 0 1.25rem;
		padding-left: 1.2rem;
		display: grid;
		gap: 0.75rem;
	}
	.steps li small {
		display: block;
	}
	.row {
		display: flex;
		gap: 0.75rem;
		flex-wrap: wrap;
		padding-bottom: 4px;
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
