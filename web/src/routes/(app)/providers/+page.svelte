<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Field from '$lib/Field.svelte';
	import Loader from '$lib/Loader.svelte';
	import { confirmDialog } from '$lib/dialog.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconPlus from '@tabler/icons-svelte/icons/plus';

	interface Kind { id: string; label: string; fields: { key: string; label: string; secret: boolean }[] }
	interface Provider { id: number; kind: string; name: string; createdAt: string }

	let providers = $state<Provider[] | null>(null);
	let kinds = $state<Kind[]>([]);
	let adding = $state(false);
	let kindId = $state('');
	let name = $state('');
	let creds = $state<Record<string, string>>({});
	let busy = $state(false);
	let err = $state<{ field?: string; msg: string } | null>(null);
	let listErr = $state('');

	const kind = $derived(kinds.find((k) => k.id === kindId));
	const label = (id: string) => kinds.find((k) => k.id === id)?.label ?? id;

	async function load() {
		try {
			[providers, kinds] = await Promise.all([api<Provider[]>('/api/providers'), api<Kind[]>('/api/providers/kinds')]);
			if (!kindId && kinds.length) kindId = kinds[0].id;
		} catch (e) {
			listErr = e instanceof ApiError ? e.message : 'Could not load providers';
		}
	}
	$effect(() => {
		load();
	});

	async function add(e: Event) {
		e.preventDefault();
		busy = true;
		err = null;
		try {
			await api('/api/providers', { body: { kind: kindId, name, credentials: creds } });
			adding = false;
			name = '';
			creds = {};
			await load();
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}

	async function remove(p: Provider) {
		if (!(await confirmDialog({ title: `Delete "${p.name}"?`, message: 'The stored credentials are erased. Records using them must be removed first.', confirmLabel: 'Delete', danger: true }))) return;
		try {
			await api(`/api/providers/${p.id}`, { method: 'DELETE' });
			await load();
		} catch (x) {
			listErr = x instanceof ApiError ? x.message : 'Could not delete';
		}
	}
</script>

<div class="top">
	<h1>Providers</h1>
	{#if !adding}<Button onclick={() => (adding = true)}><IconPlus size={18} /> Add provider</Button>{/if}
</div>
<p class="lead">Accounts KronDNS uses to change your DNS records. Credentials are checked when you add them and stored encrypted.</p>

{#if adding}
	<Card>
		<form onsubmit={add}>
			<h2>Add provider</h2>
			<Field label="Provider">
				<select class="input" bind:value={kindId} onchange={() => (creds = {})}>
					{#each kinds as k}<option value={k.id}>{k.label}</option>{/each}
				</select>
			</Field>
			<Field label="Name" hint="A label for you, e.g. “Personal Cloudflare”." error={err?.field === 'name' ? err.msg : ''}>
				<input class="input" bind:value={name} required />
			</Field>
			{#each kind?.fields ?? [] as f}
				<Field label={f.label} error={err?.field === 'credentials' ? err.msg : ''}>
					<input class="input mono" type={f.secret ? 'password' : 'text'} bind:value={creds[f.key]} autocomplete="off" required />
				</Field>
			{/each}
			{#if err && !['name', 'credentials'].includes(err.field ?? '')}<p class="err" role="alert">{err.msg}</p>{/if}
			<div class="row">
				<Button type="submit" disabled={busy}>{busy ? 'Checking credentials…' : 'Verify and save'}</Button>
				<Button type="button" variant="secondary" onclick={() => (adding = false)} disabled={busy}>Cancel</Button>
			</div>
		</form>
	</Card>
{/if}

{#if listErr}<p class="err" role="alert">{listErr}</p>{/if}

{#if providers === null}
	<Loader text="Loading…" />
{:else if providers.length === 0 && !adding}
	<Card><p class="empty">No providers yet. Add one to start managing records.</p></Card>
{:else}
	<ul class="list">
		{#each providers as p}
			<li>
				<div>
					<strong>{p.name}</strong>
					<small>{label(p.kind)}</small>
				</div>
				<button class="icon" aria-label="Delete {p.name}" onclick={() => remove(p)}><IconTrash size={20} /></button>
			</li>
		{/each}
	</ul>
{/if}

<style>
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
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
	}
	form {
		display: grid;
		gap: 1rem;
		max-width: 32rem;
	}
	.row {
		display: flex;
		gap: 0.75rem;
		flex-wrap: wrap;
		padding-bottom: 4px;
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
