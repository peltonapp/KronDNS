<script lang="ts">
	import Status from '#lib/Status.svelte';
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import Pager from '#lib/Pager.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Button from '#lib/Button.svelte';
	import CredentialModal, { type Credential, type Kind } from '#lib/CredentialModal.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import Loader from '#lib/Loader.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import IconPlug from '@tabler/icons-svelte/icons/plug-connected';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconPencil from '@tabler/icons-svelte/icons/pencil';
	import IconPlus from '@tabler/icons-svelte/icons/plus';

	interface Cred extends Credential { createdAt: string }

	const list = new ServerList<Cred>('credentials', '/api/providers', { sort: 'name' });
	const sel = list.sel;
	let bulkMsg = $state('');
	let kinds = $state<Kind[]>([]);
	let open = $state(false);
	let editId = $state<number | null>(null);
	let error = $state('');
	let autoOpened = false; // the dashboard checklist links here with ?add

	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'provider', label: 'Provider' },
		{ value: 'newest', label: 'Newest first' }
	];
	// The filter values are the provider ids, so the hint lists them once they are loaded.
	const hints = $derived([{ key: 'kind', values: kinds.map((k) => k.id), text: 'Only this provider' }]);

	const label = (id: string) => kinds.find((k) => k.id === id)?.label ?? id;

	$effect(() => {
		api<Kind[]>('/api/providers/kinds').then((k) => (kinds = k)).catch((e) => (error = e instanceof ApiError ? e.message : 'Could not load providers'));
	});
	$effect(() => {
		if (autoOpened || list.items === null) return;
		if (new URLSearchParams(location.search).has('add')) {
			autoOpened = true;
			history.replaceState(null, '', location.pathname);
			open = true;
		}
	});

	async function removeSelected() {
		const ids = sel.keys;
		if (!(await confirmDialog({
			title: `Delete ${ids.length} credential${ids.length === 1 ? '' : 's'}?`,
			message: 'The stored credentials are erased. Any that hosts still use cannot be deleted and are skipped.',
			confirmLabel: `Delete ${ids.length}`, danger: true
		}))) return;
		const r = await runBulk(ids, (id) => api(`/api/providers/${id}`, { method: 'DELETE' }));
		bulkMsg = summarize('deleted', r);
		await list.afterRemoval();
	}

	async function remove(c: Cred) {
		const ok = await confirmDialog({
			title: `Delete "${c.name}"?`,
			message: 'The stored credential is erased. Hosts that use it must be removed first.',
			confirmLabel: 'Delete', danger: true
		});
		if (!ok) return;
		try {
			await api(`/api/providers/${c.id}`, { method: 'DELETE' });
			await list.load();
		} catch (x) {
			error = x instanceof ApiError ? x.message : 'Could not delete';
		}
	}
</script>

<div class="top">
	<h1>Credentials</h1>
	<div class="tools">
		{#if list.items !== null && !list.empty}
			<SearchBox bind:value={list.q} placeholder="Search credentials" label="Search credentials" {hints} />
			<SortSelect key="credentials" options={SORTS} bind:value={list.sort} />
		{/if}
		<Button onclick={() => (open = true)}><IconPlus size={18} /> Create credential</Button>
	</div>
</div>
<p class="lead">Access KronDNS uses to change records at your DNS provider. Each is checked when you add it and stored encrypted.</p>

{#if error || list.error}<p class="err" role="alert">{error || list.error}</p>{/if}

{#if list.items === null}
	<Loader text="Loading…" />
{:else if list.empty}
	<EmptyState icon={IconPlug} title="No credentials yet" text="A credential gives KronDNS access to your DNS provider. You can also create one while adding a host." action="Create your first credential" onclick={() => (open = true)} />
{:else}
	{#if list.noMatch}<p class="nomatch">No credentials match “{list.applied.trim()}”.</p>{/if}
	<SelectHeader {sel} page={list.ids} total={list.total} onall={() => list.selectAll()} noun="credentials" />
	<ul class="list">
		{#each list.items as c (c.id)}
			<li class:on={sel.has(c.id)}>
				<Check label="Select {c.name}" checked={sel.has(c.id)} onclick={(e) => list.click(c.id, e.shiftKey)} />
				<div><strong>{c.name}</strong><small>{label(c.kind)}</small></div>
				<button class="icon" aria-label="Edit {c.name}" title="Edit" onclick={() => (editId = c.id)}><IconPencil size={20} /></button>
				<button class="icon danger" aria-label="Delete {c.name}" title="Delete" onclick={() => remove(c)}><IconTrash size={20} /></button>
			</li>
		{/each}
	</ul>
	<Pager pg={list.pg} total={list.total} noun="credentials" />
	<Status text={bulkMsg} />
	<BulkBar count={sel.count} noun={sel.count === 1 ? 'credential selected' : 'credentials selected'} onclear={() => sel.clear()}>
		<Button type="button" variant="danger" onclick={removeSelected}><IconTrash size={18} /> Delete</Button>
	</BulkBar>
{/if}

<CredentialModal
	open={open || editId !== null}
	{kinds}
	{editId}
	onclose={() => { open = false; editId = null; }}
	oncreated={async () => { open = false; await list.load(); }}
	onsaved={async () => { editId = null; await list.load(); }}
/>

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
	.list {
		list-style: none;
		margin: 1.5rem 0 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.list li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.85rem;
		padding: 0.8rem 1rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--card);
	}
	.list li > div:not(.acts) {
		flex: 1;
		min-width: 0;
	}
	.list li.on {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.list small {
		display: block;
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
	.icon.danger:hover {
		color: var(--danger);
	}
	.nomatch {
		margin: 1.5rem 0 0;
		color: var(--muted);
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
