<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import Badge from '$lib/Badge.svelte';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Field from '$lib/Field.svelte';
	import Loader from '$lib/Loader.svelte';
	import { confirmDialog } from '$lib/dialog.svelte';
	import IconPlus from '@tabler/icons-svelte/icons/plus';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconCopy from '@tabler/icons-svelte/icons/copy';

	interface Host { id: number; name: string; mode: 'detect' | 'push'; ipv4?: string; ipv6?: string; updatedAt?: string }
	interface Rec { id: number; hostId: number; providerId: number; zone: string; name: string; type: string; ttl: number; status: string; appliedValue?: string; lastError?: string }
	interface Provider { id: number; name: string }
	interface Token { id: number; prefix: string; label: string; lastUsedAt?: string; revoked: boolean }

	let hosts = $state<Host[] | null>(null);
	let records = $state<Rec[]>([]);
	let providers = $state<Provider[]>([]);
	let tokens = $state<Record<number, Token[]>>({});
	let loadErr = $state('');

	async function load() {
		try {
			[hosts, records, providers] = await Promise.all([
				api<Host[]>('/api/hosts'), api<Rec[]>('/api/records'), api<Provider[]>('/api/providers')
			]);
			loadErr = '';
		} catch (e) {
			loadErr = e instanceof ApiError ? e.message : 'Could not load hosts';
		}
	}
	// Status changes arrive from the background worker, so refresh periodically.
	$effect(() => {
		load();
		const t = setInterval(load, 5000);
		return () => clearInterval(t);
	});

	const tone = (s: string) => (s === 'ok' ? 'ok' : s === 'error' ? 'bad' : 'warn');
	const pname = (id: number) => providers.find((p) => p.id === id)?.name ?? '?';

	// --- add host ---------------------------------------------------------
	let addingHost = $state(false);
	let hostName = $state('');
	let hostMode = $state<'detect' | 'push'>('detect');
	let hostErr = $state<{ field?: string; msg: string } | null>(null);

	async function addHost(e: Event) {
		e.preventDefault();
		hostErr = null;
		try {
			await api('/api/hosts', { body: { name: hostName, mode: hostMode } });
			addingHost = false;
			hostName = '';
			await load();
		} catch (x) {
			hostErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}

	async function removeHost(h: Host) {
		if (!(await confirmDialog({ title: `Delete "${h.name}"?`, message: 'Its records and tokens are removed from KronDNS. DNS records at your provider are not deleted.', confirmLabel: 'Delete', danger: true }))) return;
		await api(`/api/hosts/${h.id}`, { method: 'DELETE' });
		await load();
	}

	// --- add record -------------------------------------------------------
	let recFor = $state<number | null>(null);
	let rec = $state({ providerId: 0, zone: '', name: '', type: 'A', ttl: 120 });
	let recErr = $state<{ field?: string; msg: string } | null>(null);

	function openRecord(h: Host) {
		recFor = h.id;
		recErr = null;
		rec = { providerId: providers[0]?.id ?? 0, zone: '', name: '', type: 'A', ttl: 120 };
	}

	async function addRecord(e: Event) {
		e.preventDefault();
		recErr = null;
		try {
			await api('/api/records', { body: { hostId: recFor, ...rec, ttl: Number(rec.ttl), providerId: Number(rec.providerId) } });
			recFor = null;
			await load();
		} catch (x) {
			recErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}

	async function removeRecord(r: Rec) {
		if (!(await confirmDialog({ title: `Stop managing ${r.name}?`, message: 'The record at your provider stays as it is.', confirmLabel: 'Stop managing', danger: true }))) return;
		await api(`/api/records/${r.id}`, { method: 'DELETE' });
		await load();
	}

	// --- push tokens ------------------------------------------------------
	let tokenFor = $state<number | null>(null);
	let tokenLabel = $state('');
	let fresh = $state<{ hostId: number; token: string; prefix: string } | null>(null);

	async function openTokens(h: Host) {
		tokenFor = tokenFor === h.id ? null : h.id;
		if (tokenFor !== null) tokens[h.id] = await api<Token[]>(`/api/hosts/${h.id}/tokens`);
	}
	async function createToken(h: Host) {
		const t = await api<{ token: string; prefix: string }>(`/api/hosts/${h.id}/tokens`, { body: { label: tokenLabel } });
		fresh = { hostId: h.id, ...t };
		tokenLabel = '';
		tokens[h.id] = await api<Token[]>(`/api/hosts/${h.id}/tokens`);
	}
	async function revoke(h: Host, t: Token) {
		if (!(await confirmDialog({ title: `Revoke token ${t.prefix}?`, message: 'Devices using it stop updating immediately.', confirmLabel: 'Revoke', danger: true }))) return;
		await api(`/api/tokens/${t.id}`, { method: 'DELETE' });
		tokens[h.id] = await api<Token[]>(`/api/hosts/${h.id}/tokens`);
	}
	const origin = typeof location === 'undefined' ? '' : location.origin;
	const copy = (s: string) => navigator.clipboard?.writeText(s);
</script>

<div class="top">
	<h1>Hosts</h1>
	{#if !addingHost}<Button onclick={() => (addingHost = true)}><IconPlus size={18} /> Add host</Button>{/if}
</div>
<p class="lead">A host is something whose IP address you keep in DNS: this server, or a device that reports its own.</p>

{#if addingHost}
	<Card>
		<form onsubmit={addHost}>
			<h2>Add host</h2>
			<Field label="Name" error={hostErr?.field === 'name' ? hostErr.msg : ''}>
				<input class="input" bind:value={hostName} placeholder="home" required />
			</Field>
			<label class="choice">
				<input type="radio" bind:group={hostMode} value="detect" />
				<span><strong>This server's public IP</strong><br /><small>KronDNS detects it itself, using several independent sources.</small></span>
			</label>
			<label class="choice">
				<input type="radio" bind:group={hostMode} value="push" />
				<span><strong>A device reports it</strong><br /><small>A router or script calls KronDNS (dyndns2 or webhook) with a token.</small></span>
			</label>
			{#if hostErr && hostErr.field !== 'name'}<p class="err" role="alert">{hostErr.msg}</p>{/if}
			<div class="row">
				<Button type="submit">Add host</Button>
				<Button type="button" variant="secondary" onclick={() => (addingHost = false)}>Cancel</Button>
			</div>
		</form>
	</Card>
{/if}

{#if loadErr}<p class="err" role="alert">{loadErr}</p>{/if}

{#if hosts === null}
	<Loader text="Loading…" />
{:else if hosts.length === 0 && !addingHost}
	<Card><p class="empty">No hosts yet.</p></Card>
{/if}

<div class="hosts">
	{#each hosts ?? [] as h (h.id)}
		{@const hrecs = records.filter((r) => r.hostId === h.id)}
		<Card>
			<div class="hhead">
				<div>
					<h2>{h.name} <Badge>{h.mode === 'detect' ? 'auto-detect' : 'push'}</Badge></h2>
					<p class="ips mono">
						{#if h.ipv4 || h.ipv6}{[h.ipv4, h.ipv6].filter(Boolean).join('  ·  ')}{:else}no address yet{/if}
					</p>
				</div>
				<div class="actions">
					<Button variant="secondary" onclick={() => openRecord(h)} disabled={providers.length === 0}><IconPlus size={16} /> Record</Button>
					{#if h.mode === 'push'}<Button variant="secondary" onclick={() => openTokens(h)}>Tokens</Button>{/if}
					<button class="icon" aria-label="Delete host {h.name}" onclick={() => removeHost(h)}><IconTrash size={20} /></button>
				</div>
			</div>
			{#if providers.length === 0}<p class="hint">Add a provider first to create records.</p>{/if}

			{#if hrecs.length}
				<ul class="recs">
					{#each hrecs as r (r.id)}
						<li>
							<div class="rname">
								<span class="mono">{r.name}</span> <small>{r.type} · {pname(r.providerId)}</small>
								{#if r.lastError}<small class="errtext">{r.lastError}</small>{/if}
							</div>
							<div class="rside">
								{#if r.appliedValue}<span class="mono val">{r.appliedValue}</span>{/if}
								<Badge tone={tone(r.status)}>{r.status}</Badge>
								<button class="icon" aria-label="Remove {r.name}" onclick={() => removeRecord(r)}><IconTrash size={18} /></button>
							</div>
						</li>
					{/each}
				</ul>
			{/if}

			{#if recFor === h.id}
				<form class="sub" onsubmit={addRecord}>
					<h3>New record</h3>
					<Field label="Provider">
						<select class="input" bind:value={rec.providerId}>{#each providers as p}<option value={p.id}>{p.name}</option>{/each}</select>
					</Field>
					<Field label="Zone" hint="The domain registered at your provider." error={recErr?.field === 'zone' ? recErr.msg : ''}>
						<input class="input mono" bind:value={rec.zone} placeholder="example.com" required />
					</Field>
					<Field label="Record name" error={recErr?.field === 'name' ? recErr.msg : ''}>
						<input class="input mono" bind:value={rec.name} placeholder="home.example.com" required />
					</Field>
					<div class="two">
						<Field label="Type">
							<select class="input" bind:value={rec.type}><option>A</option><option>AAAA</option></select>
						</Field>
						<Field label="TTL (seconds)" error={recErr?.field === 'ttl' ? recErr.msg : ''}>
							<input class="input" type="number" min="60" max="86400" bind:value={rec.ttl} />
						</Field>
					</div>
					{#if recErr && !['zone', 'name', 'ttl'].includes(recErr.field ?? '')}<p class="err" role="alert">{recErr.msg}</p>{/if}
					<div class="row">
						<Button type="submit">Create record</Button>
						<Button type="button" variant="secondary" onclick={() => (recFor = null)}>Cancel</Button>
					</div>
				</form>
			{/if}

			{#if tokenFor === h.id}
				<div class="sub">
					<h3>Push tokens</h3>
					{#each tokens[h.id] ?? [] as t (t.id)}
						<div class="tok">
							<span class="mono">{t.prefix}</span>
							<small>{t.label || 'no label'}{t.lastUsedAt ? ` · last used ${t.lastUsedAt}` : ' · never used'}</small>
							{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
								<button class="icon" aria-label="Revoke {t.prefix}" onclick={() => revoke(h, t)}><IconTrash size={18} /></button>
							{/if}
						</div>
					{/each}
					<form class="inline" onsubmit={(e) => { e.preventDefault(); createToken(h); }}>
						<input class="input" placeholder="Label, e.g. router" bind:value={tokenLabel} aria-label="Token label" />
						<Button type="submit">Create token</Button>
					</form>
					{#if fresh && fresh.hostId === h.id}
						<div class="fresh">
							<p><strong>Copy this now. It is shown only once.</strong></p>
							<div class="code"><code>{fresh.token}</code> <button class="icon" aria-label="Copy token" onclick={() => copy(fresh!.token)}><IconCopy size={18} /></button></div>
							<p class="hint">Webhook (preferred, keeps the token out of URLs):</p>
							<pre>curl -fsS -X POST -H "Authorization: Bearer {fresh.token}" {origin}/hook</pre>
							<p class="hint">dyndns2 (routers): server <code>{origin.replace(/^https?:\/\//, '')}</code>, username <code>{fresh.prefix}</code>, password is the part after the dot, path <code>/nic/update</code>.</p>
						</div>
					{/if}
				</div>
			{/if}
		</Card>
	{/each}
</div>

<style>
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1,
	h2,
	h3 {
		margin: 0;
	}
	h2 {
		font-size: 1.15rem;
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	h3 {
		font-size: 1rem;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
	}
	.hosts {
		display: grid;
		gap: 1.25rem;
		margin-top: 1.25rem;
	}
	.hosts :global(.card),
	form {
		display: grid;
		gap: 1rem;
	}
	form {
		max-width: 34rem;
	}
	.hhead {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		align-items: flex-start;
	}
	.ips {
		margin: 0.35rem 0 0;
		color: var(--muted);
		font-size: 0.9rem;
		overflow-wrap: anywhere;
	}
	.actions,
	.row {
		display: flex;
		gap: 0.6rem;
		align-items: center;
		flex-wrap: wrap;
		padding-bottom: 4px;
	}
	.recs {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	.recs li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.75rem;
		flex-wrap: wrap;
		padding: 0.65rem 0.85rem;
		border: 1px solid var(--border);
		border-radius: 0.7rem;
		background: var(--bg);
	}
	.rname {
		display: grid;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.rname small {
		color: var(--muted);
	}
	.errtext {
		color: var(--danger) !important;
	}
	.rside {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.val {
		font-size: 0.85rem;
		color: var(--muted);
	}
	.sub {
		display: grid;
		gap: 0.9rem;
		padding-top: 1rem;
		border-top: 1px solid var(--border);
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
	}
	.tok {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		flex-wrap: wrap;
	}
	.tok small {
		color: var(--muted);
		flex: 1;
	}
	.inline :global(.btn) {
		white-space: nowrap;
	}
	.inline {
		display: flex;
		gap: 0.6rem;
		max-width: 28rem;
		align-items: center;
	}
	.fresh {
		padding: 0.9rem;
		border-radius: 0.7rem;
		background: var(--bg);
		border: 1px solid var(--border);
		min-width: 0;
	}
	.fresh p {
		margin: 0 0 0.5rem;
	}
	.code {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-bottom: 0.75rem;
	}
	.code code,
	pre {
		overflow-wrap: anywhere;
		white-space: pre-wrap;
		font-family: var(--font-mono);
		font-size: 0.85rem;
	}
	pre {
		margin: 0 0 0.75rem;
		padding: 0.6rem;
		border-radius: 0.5rem;
		background: var(--card);
	}
	.hint {
		color: var(--muted);
		font-size: 0.88rem;
	}
	.choice {
		display: flex;
		gap: 0.75rem;
		align-items: flex-start;
		padding: 0.8rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
		cursor: pointer;
	}
	.choice small {
		color: var(--muted);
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
	}
	.icon:hover {
		background: var(--secondary);
		color: var(--text);
	}
	.empty {
		margin: 0;
		color: var(--muted);
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
