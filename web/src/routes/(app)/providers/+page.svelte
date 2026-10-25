<script lang="ts">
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
	<ul class="list">
		{#each pg.slice(sorted) as c (c.id)}
			<li>
				<div><strong>{c.name}</strong><small>{label(c.kind)}</small></div>
				<button class="icon" aria-label="Delete {c.name}" onclick={() => remove(c)}><IconTrash size={20} /></button>
			</li>
		{/each}
	</ul>
	<Pager {pg} total={sorted.length} noun="credentials" />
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
		padding: 0.8rem 1rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--card);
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
