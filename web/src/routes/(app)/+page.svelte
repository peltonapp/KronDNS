<script lang="ts">
	import CopyButton from '#lib/CopyButton.svelte';
	import { api, ApiError } from '#lib/api';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import BarChart from '#lib/BarChart.svelte';
	import Card from '#lib/Card.svelte';
	import Loader from '#lib/Loader.svelte';
	import Checklist from '#lib/dashboard/Checklist.svelte';
	import ActivityFeed from '#lib/dashboard/ActivityFeed.svelte';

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
	<Checklist credentials={d.credentials} hosts={d.hosts} recordsOk={d.records.ok} />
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
			<ActivityFeed />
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
	.err {
		color: var(--danger);
		font-weight: 600;
	}
</style>
