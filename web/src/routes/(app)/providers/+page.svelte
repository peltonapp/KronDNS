<script lang="ts">
	import Status from '#lib/Status.svelte';
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { Selection } from '#lib/selection.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import Pager from '#lib/Pager.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import CredentialModal, { type Credential, type Kind } from '#lib/CredentialModal.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import Loader from '#lib/Loader.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import IconPlug from '@tabler/icons-svelte/icons/plug-connected';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconPlus from '@tabler/icons-svelte/icons/plus';

	const pg = new Pagination('credentials');
	const sel = new Selection<number>();
	let bulkMsg = $state('');

	interface Cred extends Credential { createdAt: string }

	let creds = $state<Cred[] | null>(null);
	let kinds = $state<Kind[]>([]);
	let open = $state(false);
	let error = $state('');
	let autoOpened = false; // the dashboard checklist links here with ?add

	let sort = $state('');
	$effect(() => {
		void sort;
		pg.page = 1; // a different order starts from the first page
	});
	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'provider', label: 'Provider' },
		{ value: 'newest', label: 'Newest first' }
	];
	const sorted = $derived.by(() => {
		const list = [...(creds ?? [])];
		const byName = (a: Cred, b: Cred) => a.name.localeCompare(b.name);
		switch (sort) {
			case 'name-desc': return list.sort((a, b) => byName(b, a));
			case 'provider': return list.sort((a, b) => label(a.kind).localeCompare(label(b.kind)) || byName(a, b));
			case 'newest': return list.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
			default: return list.sort(byName);
		}
	});

	const order = $derived(sorted.map((c) => c.id));
	const pageIds = $derived(pg.slice(sorted).map((c) => c.id));
	$effect(() => {
		if (creds) sel.prune(creds.map((c) => c.id));
	});

	async function removeSelected() {
		const picked = sorted.filter((c) => sel.has(c.id));
		if (!(await confirmDialog({
			title: `Delete ${picked.length} credential${picked.length === 1 ? '' : 's'}?`,
			message: 'The stored credentials are erased. Any that hosts still use cannot be deleted and are skipped.',
			confirmLabel: `Delete ${picked.length}`, danger: true
		}))) return;
		const r = await runBulk(picked, (c) => api(`/api/providers/${c.id}`, { method: 'DELETE' }));
		bulkMsg = summarize('deleted', r);
		sel.clear();
		await load();
	}

	const label = (id: string) => kinds.find((k) => k.id === id)?.label ?? id;

	async function load() {
		try {
			[creds, kinds] = await Promise.all([api<Cred[]>('/api/providers'), api<Kind[]>('/api/providers/kinds')]);
			if (!autoOpened && new URLSearchParams(location.search).has('add')) {
				autoOpened = true;
				history.replaceState(null, '', location.pathname);
				open = true;
			}
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not load credentials';
		}
	}
	$effect(() => {
		load();
	});

	async function remove(c: Cred) {
		const ok = await confirmDialog({
			title: `Delete "${c.name}"?`,
			message: 'The stored credential is erased. Hosts that use it must be removed first.',
			confirmLabel: 'Delete', danger: true
		});
		if (!ok) return;
		try {
			await api(`/api/providers/${c.id}`, { method: 'DELETE' });
			await load();
		} catch (x) {
			error = x instanceof ApiError ? x.message : 'Could not delete';
		}
	}
</script>

<div class="top">
	<h1>Credentials</h1>
	<div class="tools">
		{#if creds && creds.length > 1}<SortSelect key="credentials" options={SORTS} bind:value={sort} />{/if}
		<Button onclick={() => (open = true)}><IconPlus size={18} /> Create credential</Button>
	</div>
</div>
<p class="lead">Access KronDNS uses to change records at your DNS provider. Each is checked when you add it and stored encrypted.</p>

{#if error}<p class="err" role="alert">{error}</p>{/if}

{#if creds === null}
	<Loader text="Loading…" />
{:else if creds.length === 0}
	<EmptyState icon={IconPlug} title="No credentials yet" text="A credential gives KronDNS access to your DNS provider. You can also create one while adding a host." action="Create your first credential" onclick={() => (open = true)} />
{:else}
	<SelectHeader {sel} page={pageIds} all={order} noun="credentials" />
	<ul class="list">
		{#each pg.slice(sorted) as c (c.id)}
			<li class:on={sel.has(c.id)}>
				<Check label="Select {c.name}" checked={sel.has(c.id)} onclick={(e) => sel.click(c.id, order, e.shiftKey)} />
				<div><strong>{c.name}</strong><small>{label(c.kind)}</small></div>
				<button class="icon" aria-label="Delete {c.name}" onclick={() => remove(c)}><IconTrash size={20} /></button>
			</li>
		{/each}
	</ul>
	<Pager {pg} total={sorted.length} noun="credentials" />
	<Status text={bulkMsg} />
	<BulkBar count={sel.count} noun={sel.count === 1 ? 'credential selected' : 'credentials selected'} onclear={() => sel.clear()}>
		<Button type="button" variant="danger" onclick={removeSelected}><IconTrash size={18} /> Delete</Button>
	</BulkBar>
{/if}

<CredentialModal {open} {kinds} onclose={() => (open = false)} oncreated={async () => { open = false; await load(); }} />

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
		color: var(--danger);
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
