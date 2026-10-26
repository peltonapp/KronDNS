<script lang="ts">
	import Pager from '#lib/Pager.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import Status from '#lib/Status.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Button from '#lib/Button.svelte';
	import { type Kind } from '#lib/CredentialModal.svelte';
	import AddHostModal from '#lib/hosts/AddHostModal.svelte';
	import { page as route } from '$app/state';
	import HostCard, { type Host } from '#lib/hosts/HostCard.svelte';
	import TokensModal from '#lib/hosts/TokensModal.svelte';
	import ShareModal from '#lib/hosts/ShareModal.svelte';
	import HostHistory from '#lib/hosts/HostHistory.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import Loader from '#lib/Loader.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import IconWorld from '@tabler/icons-svelte/icons/world';
	import IconPlus from '@tabler/icons-svelte/icons/plus';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconRefresh from '@tabler/icons-svelte/icons/refresh';
	import IconRadar from '@tabler/icons-svelte/icons/radar-2';
	import BulkBar from '#lib/BulkBar.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';


	// The list pages, sorts and searches on the server; status changes come from the
	// background worker, so it also refreshes every few seconds.
	const me = $derived(route.data.user?.id ?? 0);
	const list = new ServerList<Host>('hosts', '/api/hosts', { poll: 5000, sort: 'name' });
	const sel = list.sel;
	let kinds = $state<Kind[]>([]);
	let autoOpened = false; // the dashboard checklist links here with ?add

	$effect(() => {
		api<Kind[]>('/api/providers/kinds').then((k) => (kinds = k)).catch(() => {});
	});
	// The first answer of the list may open the "add host" dialog the dashboard asked for.
	$effect(() => {
		if (autoOpened || list.items === null || kinds.length === 0) return;
		if (new URLSearchParams(location.search).has('add')) {
			autoOpened = true;
			history.replaceState(null, '', location.pathname);
			(addOpen = true);
		}
	});

	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'problems', label: 'Problems first' },
		{ value: 'updated', label: 'Recently updated' },
		{ value: 'mode', label: 'Auto-detect first' }
	];
	const HINTS = [
		{ key: 'mode', values: ['detect', 'push'], text: 'How the address is found' },
		{ key: 'status', values: ['ok', 'pending', 'error', 'drifted'], text: 'A record is in this state' },
		{ key: 'type', values: ['a', 'aaaa'], text: 'Has an A or AAAA record' },
		{ key: 'provider', values: [], text: 'Provider or credential name, e.g. provider:cloudflare' },
		{ key: 'role', values: ['owner', 'editor', 'viewer'], text: 'What you may do with it' }
	];

	// --- update now / recheck IP -------------------------------------------
	let act = $state<{ text: string; tone: 'ok' | 'err' }>({ text: '', tone: 'ok' });
	let acting = $state(false);
	// What the running action is about: the ids it was started for, or null for every host (or none).
	let actingIds = $state<number[] | null>(null);
	let actingWhat = $state('');
	const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;

	const MAX_BULK = 5000; // what the server takes in one request
	async function updateNow(ids?: number[]) {
		if (ids && ids.length > MAX_BULK) {
			act = { text: `Select at most ${MAX_BULK} hosts for one update. “Update all now” covers every host.`, tone: 'err' };
			return;
		}
		acting = true;
		actingIds = ids ?? null;
		actingWhat = 'update';
		act = { text: ids ? `Updating ${plural(ids.length, 'host')}…` : 'Updating all hosts…', tone: 'ok' };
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
			await list.load();
		} catch (x) {
			act = { text: x instanceof ApiError ? x.message : 'Could not reach the server', tone: 'err' };
		} finally {
			acting = false;
		}
	}

	async function recheckIP() {
		acting = true;
		actingIds = [];
		actingWhat = 'recheck';
		act = { text: 'Looking up your public address…', tone: 'ok' };
		try {
			const r = await api<{ ipv4: string; ipv6: string; hosts: number }>('/api/ip/recheck', { method: 'POST' });
			const ips = [r.ipv4 && `IPv4 ${r.ipv4}`, r.ipv6 && `IPv6 ${r.ipv6}`].filter(Boolean).join(' · ');
			act = { text: `Your address is ${ips}. ${r.hosts ? `${plural(r.hosts, 'auto-detect host')} checked.` : 'No host uses auto-detect.'}`, tone: 'ok' };
			await list.load();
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
			let deleted = 0;
			for (let i = 0; i < ids.length; i += 1000) { // a very large selection goes in pieces
				deleted += (await api<{ deleted: number }>('/api/hosts/bulk-delete', { body: { ids: ids.slice(i, i + 1000) } })).deleted;
			}
			act = { text: `${plural(deleted, 'host')} deleted.${deleted < ids.length ? ' The others are shared with you; only their owner can delete them.' : ''}`, tone: 'ok' };
			await list.afterRemoval();
		} catch (x) {
			act = { text: x instanceof ApiError ? x.message : 'Could not reach the server', tone: 'err' };
		} finally {
			acting = false;
		}
	}

	let addOpen = $state(false);
	let tokHost = $state<Host | null>(null);
	let shareHost = $state<Host | null>(null);
	let historyHost = $state<Host | null>(null);
	let { data } = $props();

	async function removeHost(h: Host) {
		const ok = await confirmDialog({
			title: `Delete ${h.name}?`,
			message: 'Its records and tokens are removed from KronDNS. The DNS records at your provider are not deleted.',
			confirmLabel: 'Delete', danger: true
		});
		if (!ok) return;
		await api(`/api/hosts/${h.id}`, { method: 'DELETE' });
		await list.load();
	}
</script>

<div class="top">
	<h1>Hosts</h1>
	<div class="tools">
		{#if !list.empty && list.items !== null}
			<SearchBox bind:value={list.q} placeholder="Search hosts" label="Search hosts" hints={HINTS} />
			<SortSelect key="hosts" options={SORTS} bind:value={list.sort} />
		{/if}
		{#if !list.empty && list.items !== null}
			<Button variant="secondary" onclick={recheckIP} disabled={acting} loading={acting && actingWhat === 'recheck'}><IconRadar size={18} /> Recheck IP</Button>
			<Button variant="secondary" onclick={() => updateNow()} disabled={acting} loading={acting && actingWhat === 'update' && actingIds === null}><IconRefresh size={18} /> Update all now</Button>
		{/if}
		<Button onclick={() => (addOpen = true)}><IconPlus size={18} /> Add host</Button>
	</div>
</div>
<p class="lead">A host is a domain name whose address KronDNS keeps up to date at your DNS provider.</p>

{#if list.error}<p class="err" role="alert">{list.error}</p>{/if}
{#if !list.empty && list.items !== null}<Status text={act.text} tone={act.tone} busy={acting} />{/if}

{#if list.items === null}
	<Loader text="Loading…" />
{:else if list.empty}
	<EmptyState icon={IconWorld} title="No hosts yet" text="A host is a domain whose address KronDNS keeps up to date at your DNS provider." action="Add your first host" onclick={() => (addOpen = true)} />
{/if}

{#if list.noMatch}
	<p class="nomatch">No hosts match “{list.applied.trim()}”.</p>
{/if}
<SelectHeader {sel} page={list.ids} total={list.total} onall={() => list.selectAll()} noun="hosts" />
<div class="hosts">
	{#each list.items ?? [] as h (h.id)}
		<HostCard
			host={h}
			{me}
			selected={sel.has(h.id)}
			busy={acting}
			updating={acting && actingWhat === 'update' && (actingIds === null || actingIds.includes(h.id))}
			oncheck={(shift) => list.click(h.id, shift)}
			onupdate={() => updateNow([h.id])}
			ondelete={() => removeHost(h)}
			ontokens={() => (tokHost = h)}
			onshare={() => (shareHost = h)}
			onhistory={() => (historyHost = h)}
		/>
	{/each}
</div>
<Pager pg={list.pg} total={list.total} noun="hosts" />
<BulkBar count={sel.count} noun={sel.count === 1 ? 'host selected' : 'hosts selected'} onclear={() => sel.clear()}>
	<Button type="button" variant="secondary" onclick={() => updateNow(sel.keys)} disabled={acting} loading={acting && actingWhat === 'update' && actingIds !== null}><IconRefresh size={18} /> Update now</Button>
	<Button type="button" variant="danger" onclick={deleteSelected} disabled={acting}><IconTrash size={18} /> Delete</Button>
</BulkBar>

<AddHostModal open={addOpen} {kinds} onclose={() => (addOpen = false)} onadded={async () => void (await list.load())} />
<TokensModal host={tokHost} onclose={() => (tokHost = null)} />
<HostHistory host={historyHost} onclose={() => (historyHost = null)} />
<ShareModal host={shareHost} me={data.user?.id ?? 0} onclose={() => (shareHost = null)} onchanged={async () => void (await list.load())} />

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
	h1 {
		margin: 0;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
	}
	.hosts {
		display: grid;
		gap: 1.25rem;
	}
	.nomatch {
		margin: 0 0 1rem;
		color: var(--muted);
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
