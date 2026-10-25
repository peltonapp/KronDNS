<script lang="ts">
	import Pager from '#lib/Pager.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Status from '#lib/Status.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import CredentialModal, { type Credential, type Kind } from '#lib/CredentialModal.svelte';
	import Field from '#lib/Field.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import Loader from '#lib/Loader.svelte';
	import Select from '#lib/Select.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import IconWorld from '@tabler/icons-svelte/icons/world';
	import Modal from '#lib/Modal.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import IconPlus from '@tabler/icons-svelte/icons/plus';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconRefresh from '@tabler/icons-svelte/icons/refresh';
	import IconRadar from '@tabler/icons-svelte/icons/radar-2';
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { Selection } from '#lib/selection.svelte';

	const pg = new Pagination('hosts');
	const sel = new Selection<number>();

	interface Host { id: number; name: string; mode: 'detect' | 'push'; ipv4?: string; ipv6?: string; updatedAt?: string }
	interface Rec { id: number; hostId: number; providerId: number; type: string; ttl: number; status: string; appliedValue?: string; lastError?: string }
	interface Token { id: number; prefix: string; label: string; lastUsedAt?: string; revoked: boolean }

	let hosts = $state<Host[] | null>(null);
	let records = $state<Rec[]>([]);
	let creds = $state<Credential[]>([]);
	let kinds = $state<Kind[]>([]);
	let loadErr = $state('');
	let autoOpened = false; // the dashboard checklist links here with ?add

	async function load() {
		try {
			[hosts, records, creds, kinds] = await Promise.all([
				api<Host[]>('/api/hosts'), api<Rec[]>('/api/records'), api<Credential[]>('/api/providers'), api<Kind[]>('/api/providers/kinds')
			]);
			loadErr = '';
			if (!autoOpened && new URLSearchParams(location.search).has('add')) {
				autoOpened = true;
				history.replaceState(null, '', location.pathname);
				openAdd();
			}
		} catch (e) {
			loadErr = e instanceof ApiError ? e.message : 'Could not load hosts';
		}
	}
	// Status changes come from the background worker, so refresh periodically.
	$effect(() => {
		load();
		const t = setInterval(load, 5000);
		return () => clearInterval(t);
	});

	// --- sorting ----------------------------------------------------------
	let sort = $state('');
	$effect(() => {
		void sort;
		pg.page = 1; // a different order starts from the first page
	});
	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'problems', label: 'Problems first' },
		{ value: 'updated', label: 'Recently updated' },
		{ value: 'mode', label: 'Auto-detect first' }
	];
	const severity = (id: number) => {
		const st = records.filter((r) => r.hostId === id).map((r) => r.status);
		return st.includes('error') ? 3 : st.some((x) => x !== 'ok') ? 2 : st.length ? 1 : 0;
	};
	const sorted = $derived.by(() => {
		const list = [...(hosts ?? [])];
		const byName = (a: Host, b: Host) => a.name.localeCompare(b.name);
		switch (sort) {
			case 'name-desc': return list.sort((a, b) => byName(b, a));
			case 'problems': return list.sort((a, b) => severity(b.id) - severity(a.id) || byName(a, b));
			case 'updated': return list.sort((a, b) => (b.updatedAt ?? '').localeCompare(a.updatedAt ?? '') || byName(a, b));
			case 'mode': return list.sort((a, b) => (a.mode === b.mode ? byName(a, b) : a.mode === 'detect' ? -1 : 1));
			default: return list.sort(byName);
		}
	});

	const order = $derived(sorted.map((h) => h.id));
	const pageIds = $derived(pg.slice(sorted).map((h) => h.id));
	$effect(() => {
		if (hosts) sel.prune(hosts.map((h) => h.id));
	});

	// --- update now / recheck IP -------------------------------------------
	let act = $state<{ text: string; tone: 'ok' | 'err' }>({ text: '', tone: 'ok' });
	let acting = $state(false);
	const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;

	async function updateNow(ids?: number[]) {
		acting = true;
		act = { text: '', tone: 'ok' };
		try {
			const r = await api<{
				hosts: { recordsQueued: number }[];
				detected?: { ipv4: string; ipv6: string };
				detectError?: string;
			}>('/api/hosts/sync', { body: ids ? { ids } : {} });
			const queued = r.hosts.reduce((n, h) => n + h.recordsQueued, 0);
			const ip = r.detected ? ` Address: ${[r.detected.ipv4, r.detected.ipv6].filter(Boolean).join(' · ') || 'none found'}.` : '';
			act = r.detectError
				? { text: `Could not find your address (${r.detectError}). ${plural(queued, 'record')} re-applied with the last known one.`, tone: 'err' }
				: { text: `${plural(r.hosts.length, 'host')} updated, ${plural(queued, 'record')} queued.${ip}`, tone: 'ok' };
			await load();
		} catch (x) {
			act = { text: x instanceof ApiError ? x.message : 'Could not reach the server', tone: 'err' };
		} finally {
			acting = false;
		}
	}

	async function recheckIP() {
		acting = true;
		act = { text: '', tone: 'ok' };
		try {
			const r = await api<{ ipv4: string; ipv6: string; hosts: number }>('/api/ip/recheck', { method: 'POST' });
			const ips = [r.ipv4 && `IPv4 ${r.ipv4}`, r.ipv6 && `IPv6 ${r.ipv6}`].filter(Boolean).join(' · ');
			act = { text: `Your address is ${ips}. ${r.hosts ? `${plural(r.hosts, 'auto-detect host')} checked.` : 'No host uses auto-detect.'}`, tone: 'ok' };
			await load();
		} catch (x) {
			act = { text: x instanceof ApiError ? x.message : 'Could not reach the server', tone: 'err' };
		} finally {
			acting = false;
		}
	}

	async function deleteSelected() {
		const ids = sel.keys;
		const ok = await confirmDialog({
			title: `Delete ${plural(ids.length, 'host')}?`,
			message: 'Their records and tokens are removed from KronDNS. The DNS records at your provider are not deleted.',
			confirmLabel: `Delete ${ids.length}`, danger: true
		});
		if (!ok) return;
		acting = true;
		try {
			const r = await api<{ deleted: number }>('/api/hosts/bulk-delete', { body: { ids } });
			act = { text: `${plural(r.deleted, 'host')} deleted.`, tone: 'ok' };
			sel.clear();
			await load();
		} catch (x) {
			act = { text: x instanceof ApiError ? x.message : 'Could not reach the server', tone: 'err' };
		} finally {
			acting = false;
		}
	}

	const tone = (s: string) => (s === 'ok' ? 'ok' : s === 'error' ? 'bad' : 'warn');
	const credName = (id: number) => creds.find((c) => c.id === id)?.name ?? '?';
	const origin = typeof location === 'undefined' ? '' : location.origin;

	// --- add host ---------------------------------------------------------
	const NEW = '__new';
	let addOpen = $state(false);
	let credOpen = $state(false);
	let f = $state({ domain: '', mode: 'detect' as 'detect' | 'push', kind: '', cred: '' as string | number, v4: true, v6: false, ttl: 120, zone: '' });
	let needZone = $state(false);
	let err = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);
	let created = $state<{ host: Host; token?: { token: string; prefix: string } } | null>(null);

	const credsOfKind = $derived(creds.filter((c) => c.kind === f.kind));

	function openAdd() {
		f = { domain: '', mode: 'detect', kind: kinds[0]?.id ?? '', cred: '', v4: true, v6: false, ttl: 120, zone: '' };
		needZone = false;
		err = null;
		created = null;
		addOpen = true;
	}
	// Choosing a provider pre-selects its first credential, if there is one.
	function onKind() {
		f.cred = credsOfKind[0]?.id ?? '';
	}
	function onCred(v: string | number) {
		if (v === NEW) credOpen = true;
	}
	async function credentialCreated(c: Credential) {
		credOpen = false;
		creds = await api<Credential[]>('/api/providers');
		f.kind = c.kind;
		f.cred = c.id;
	}

	async function submit(e: Event) {
		e.preventDefault();
		err = null;
		const types = [f.v4 && 'A', f.v6 && 'AAAA'].filter(Boolean) as string[];
		if (!f.cred) {
			err = { field: 'providerId', msg: 'Choose a credential, or create one' };
			return;
		}
		if (!types.length) {
			err = { field: 'types', msg: 'Enable IPv4, IPv6 or both' };
			return;
		}
		busy = true;
		try {
			const body: Record<string, unknown> = {
				domain: f.domain, mode: f.mode, providerId: Number(f.cred), types, ttl: Number(f.ttl)
			};
			if (f.zone.trim()) body.zone = f.zone.trim();
			const r = await api<{ host: Host }>('/api/hosts', { body });
			let token: { token: string; prefix: string } | undefined;
			if (f.mode === 'push') token = await api(`/api/hosts/${r.host.id}/tokens`, { body: { label: 'default' } });
			created = { host: r.host, token };
			await load();
			if (!token) addOpen = false;
		} catch (x) {
			if (x instanceof ApiError) {
				if (x.field === 'zone') needZone = true;
				err = { field: x.field, msg: x.message };
			} else err = { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}

	async function removeHost(h: Host) {
		const ok = await confirmDialog({
			title: `Delete ${h.name}?`,
			message: 'Its records and tokens are removed from KronDNS. The DNS records at your provider are not deleted.',
			confirmLabel: 'Delete', danger: true
		});
		if (!ok) return;
		await api(`/api/hosts/${h.id}`, { method: 'DELETE' });
		await load();
	}

	// --- tokens -----------------------------------------------------------
	let tokHost = $state<Host | null>(null);
	let tokens = $state<Token[]>([]);
	let tokLabel = $state('');
	let fresh = $state<{ token: string; prefix: string } | null>(null);

	async function openTokens(h: Host) {
		tokHost = h;
		fresh = null;
		tokLabel = '';
		tokens = await api<Token[]>(`/api/hosts/${h.id}/tokens`);
	}
	async function createToken(e: Event) {
		e.preventDefault();
		fresh = await api(`/api/hosts/${tokHost!.id}/tokens`, { body: { label: tokLabel } });
		tokLabel = '';
		tokens = await api<Token[]>(`/api/hosts/${tokHost!.id}/tokens`);
	}
	async function revoke(t: Token) {
		const ok = await confirmDialog({ title: `Revoke token ${t.prefix}?`, message: 'Devices using it stop updating immediately.', confirmLabel: 'Revoke', danger: true });
		if (!ok) return;
		await api(`/api/tokens/${t.id}`, { method: 'DELETE' });
		tokens = await api<Token[]>(`/api/hosts/${tokHost!.id}/tokens`);
	}
</script>

<div class="top">
	<h1>Hosts</h1>
	<div class="tools">
		{#if hosts && hosts.length > 1}<SortSelect key="hosts" options={SORTS} bind:value={sort} />{/if}
		{#if hosts && hosts.length > 0}
			<Button variant="secondary" onclick={recheckIP} disabled={acting}><IconRadar size={18} /> Recheck IP</Button>
			<Button variant="secondary" onclick={() => updateNow()} disabled={acting}><IconRefresh size={18} /> Update all now</Button>
		{/if}
		<Button onclick={openAdd}><IconPlus size={18} /> Add host</Button>
	</div>
</div>
<p class="lead">A host is a domain name whose address KronDNS keeps up to date at your DNS provider.</p>

{#if loadErr}<p class="err" role="alert">{loadErr}</p>{/if}
{#if hosts && hosts.length > 0}<Status text={act.text} tone={act.tone} />{/if}

{#if hosts === null}
	<Loader text="Loading…" />
{:else if hosts.length === 0}
	<EmptyState icon={IconWorld} title="No hosts yet" text="A host is a domain whose address KronDNS keeps up to date at your DNS provider." action="Add your first host" onclick={openAdd} />
{/if}

<SelectHeader {sel} page={pageIds} all={order} noun="hosts" />
<div class="hosts">
	{#each pg.slice(sorted) as h (h.id)}
		{@const hrecs = records.filter((r) => r.hostId === h.id)}
		<div class="hostwrap" class:on={sel.has(h.id)}>
		<Card>
			<div class="hhead">
				<div class="id">
					<Check label="Select {h.name}" checked={sel.has(h.id)} onclick={(e) => sel.click(h.id, order, e.shiftKey)} />
					<h2 class="mono">{h.name}</h2>
					<Badge>{h.mode === 'detect' ? 'auto-detect' : 'push'}</Badge>
				</div>
				<div class="actions">
					{#if h.mode === 'push'}<Button variant="secondary" onclick={() => openTokens(h)}>Tokens</Button>{/if}
					<button class="icon" aria-label="Update {h.name} now" title="Update now" disabled={acting} onclick={() => updateNow([h.id])}><IconRefresh size={20} /></button>
					<button class="icon" aria-label="Delete {h.name}" onclick={() => removeHost(h)}><IconTrash size={20} /></button>
				</div>
			</div>
			<ul class="recs">
				{#each hrecs as r (r.id)}
					<li>
						<div class="rname">
							<span><strong>{r.type}</strong> <small>· {credName(r.providerId)} · TTL {r.ttl}</small></span>
							{#if r.lastError}<small class="errtext">{r.lastError}</small>{/if}
						</div>
						<div class="rside">
							<span class="mono val">{r.appliedValue ?? (r.type === 'A' ? h.ipv4 : h.ipv6) ?? 'waiting for an address'}</span>
							<Badge tone={tone(r.status)}>{r.status}</Badge>
						</div>
					</li>
				{/each}
			</ul>
		</Card>
		</div>
	{/each}
</div>
<Pager {pg} total={sorted.length} noun="hosts" />
<BulkBar count={sel.count} noun={sel.count === 1 ? 'host selected' : 'hosts selected'} onclear={() => sel.clear()}>
	<Button type="button" variant="secondary" onclick={() => updateNow(sel.keys)} disabled={acting}><IconRefresh size={18} /> Update now</Button>
	<Button type="button" variant="danger" onclick={deleteSelected} disabled={acting}><IconTrash size={18} /> Delete</Button>
</BulkBar>

<!-- Add host -->
<Modal open={addOpen} title={created ? 'Host added' : 'Add host'} onclose={() => (addOpen = false)} wide>
	{#if created}
		<p class="lead2"><strong class="mono">{created.host.name}</strong> is set up.</p>
		{#if created.token}
			<p class="lead2">Give this token to the device that reports its address. <strong>It is shown only now.</strong></p>
			<div class="code"><code>{created.token.token}</code> <CopyButton text={created!.token!.token} label="Copy token" /></div>
			<p class="hint">Webhook (preferred, keeps the token out of URLs):</p>
			<pre>curl -fsS -X POST -H "Authorization: Bearer {created.token.token}" {origin}/hook</pre>
			<p class="hint">dyndns2 (routers): server <code>{origin.replace(/^https?:\/\//, '')}</code>, path <code>/nic/update</code>, username <code>{created.token.prefix}</code>, password the part after the dot.</p>
		{:else}
			<p class="lead2">Records appear as soon as an address is known.</p>
		{/if}
	{:else}
		<form id="addhost" onsubmit={submit}>
			<Field label="Domain" hint="The full name to keep updated, e.g. home.example.com" error={err?.field === 'domain' ? err.msg : ''}>
				<input class="input mono" bind:value={f.domain} placeholder="home.example.com" autocapitalize="none" spellcheck="false" required />
			</Field>

			<fieldset class="seg">
				<legend>Where does the address come from?</legend>
				<label class:on={f.mode === 'detect'}>
					<input type="radio" bind:group={f.mode} value="detect" />
					<span><strong>This server</strong><small>KronDNS detects its own public IP</small></span>
				</label>
				<label class:on={f.mode === 'push'}>
					<input type="radio" bind:group={f.mode} value="push" />
					<span><strong>A device</strong><small>A router or script reports it with a token</small></span>
				</label>
			</fieldset>

			<div class="two">
				<Field label="Provider">
					<Select bind:value={f.kind} label="Provider" onselect={onKind} options={[
						...kinds.map((k) => ({ value: k.id, label: k.label })),
						{ value: 'strato', label: 'Strato (coming soon)', disabled: true },
						{ value: 'namecheap', label: 'Namecheap (coming soon)', disabled: true }
					]} />
				</Field>
				<Field label="Credential" error={err?.field === 'providerId' ? err.msg : ''}>
					<Select bind:value={f.cred} label="Credential" placeholder="Choose…" onselect={onCred} options={[
						...credsOfKind.map((c) => ({ value: c.id, label: c.name })),
						{ value: NEW, label: '＋ Create credential…', action: true }
					]} />
				</Field>
			</div>

			<div class="two">
				<Toggle bind:checked={f.v4} label="IPv4" description="A record" onText="On" offText="Off" />
				<Toggle bind:checked={f.v6} label="IPv6" description="AAAA record" onText="On" offText="Off" />
			</div>
			<Status tone="err" text={(err?.field === 'types') ? err.msg : ''} />

			{#if needZone}
				<Field label="Zone" hint="The domain registered at your provider, e.g. example.com" error={err?.field === 'zone' ? err.msg : ''}>
					<input class="input mono" bind:value={f.zone} placeholder="example.com" />
				</Field>
			{/if}

			<Field label="TTL (seconds)" hint="How long resolvers may cache the record. Lower reacts faster." error={err?.field === 'ttl' ? err.msg : ''}>
				<input class="input" type="number" min="60" max="86400" bind:value={f.ttl} />
			</Field>
			<Status tone="err" text={(err && !['domain', 'providerId', 'types', 'zone', 'ttl'].includes(err.field ?? '')) ? err.msg : ''} />
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<Button onclick={() => (addOpen = false)}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={() => (addOpen = false)}>Cancel</Button>
			<Button type="submit" form="addhost" disabled={busy}>{busy ? 'Adding…' : 'Add host'}</Button>
		{/if}
	{/snippet}
</Modal>

<CredentialModal open={credOpen} {kinds} kindId={f.kind} onclose={() => (credOpen = false)} oncreated={credentialCreated} />

<!-- Tokens -->
<Modal open={tokHost !== null} title={tokHost ? `Tokens for ${tokHost.name}` : ''} onclose={() => (tokHost = null)} wide>
	{#if tokHost}
		{#if tokens.length === 0}<p class="lead2">No tokens yet.</p>{/if}
		{#each tokens as t (t.id)}
			<div class="tok">
				<span class="mono">{t.prefix}</span>
				<small>{t.label || 'no label'}{t.lastUsedAt ? ` · last used ${t.lastUsedAt}` : ' · never used'}</small>
				{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
					<button class="icon" aria-label="Revoke {t.prefix}" onclick={() => revoke(t)}><IconTrash size={18} /></button>
				{/if}
			</div>
		{/each}
		<form class="inline" onsubmit={createToken}>
			<input class="input" placeholder="Label, e.g. router" bind:value={tokLabel} aria-label="Token label" />
			<Button type="submit">Create token</Button>
		</form>
		{#if fresh}
			<div class="fresh">
				<p><strong>Copy this now. It is shown only once.</strong></p>
				<div class="code"><code>{fresh.token}</code> <CopyButton text={fresh!.token} label="Copy token" /></div>
				<pre>curl -fsS -X POST -H "Authorization: Bearer {fresh.token}" {origin}/hook</pre>
			</div>
		{/if}
	{/if}
	{#snippet footer()}
		<Button onclick={() => (tokHost = null)}>Close</Button>
	{/snippet}
</Modal>

<style>
	.tools {
		display: flex;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1,
	h2 {
		margin: 0;
	}
	h2 {
		font-size: 1.15rem;
		overflow-wrap: anywhere;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
	}
	.lead2 {
		margin: 0;
		color: var(--muted);
	}
	.lead2 strong {
		color: var(--text);
	}
	.hosts {
		display: grid;
		gap: 1.25rem;
	}
	.hostwrap :global(.card) {
		transition: border-color 120ms ease;
	}
	.hostwrap.on :global(.card) {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary), 0 4px 0 var(--primary-lip);
	}
	.hosts :global(.card) {
		display: grid;
		gap: 1rem;
	}
	.hhead {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		align-items: center;
	}
	.id {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		flex-wrap: wrap;
		min-width: 0;
	}
	.actions {
		display: flex;
		gap: 0.6rem;
		align-items: center;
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
	small,
	.hint {
		color: var(--muted);
	}
	.errtext {
		color: var(--danger);
	}
	.rside {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.val {
		font-size: 0.85rem;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	form {
		display: grid;
		gap: 1rem;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
		align-items: start;
	}
	@media (max-width: 560px) {
		.two {
			grid-template-columns: 1fr;
		}
	}
	.seg {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.6rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.seg legend {
		font-weight: 600;
		font-size: 0.9rem;
		margin-bottom: 0.35rem;
		padding: 0;
	}
	.seg label {
		display: flex;
		gap: 0.6rem;
		align-items: flex-start;
		padding: 0.75rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
		cursor: pointer;
	}
	.seg label.on {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.seg span {
		display: grid;
	}
	.seg small {
		font-size: 0.82rem;
	}
	@media (max-width: 560px) {
		.seg {
			grid-template-columns: 1fr;
		}
	}
	.tok {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		flex-wrap: wrap;
	}
	.tok small {
		flex: 1;
	}
	.inline {
		display: flex;
		gap: 0.6rem;
		align-items: center;
	}
	.inline :global(.btn) {
		white-space: nowrap;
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
	.icon:hover:not(:disabled) {
		background: var(--secondary);
		color: var(--text);
	}
	.icon:disabled {
		opacity: 0.4;
		cursor: default;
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
