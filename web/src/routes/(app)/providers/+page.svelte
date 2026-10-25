<script lang="ts">
	import { api, ApiError } from '$lib/api';
	import { confirmDialog } from '$lib/dialog.svelte';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import CredentialModal, { type Credential, type Kind } from '$lib/CredentialModal.svelte';
	import Loader from '$lib/Loader.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconPlus from '@tabler/icons-svelte/icons/plus';

	interface Cred extends Credential { createdAt: string }

	let creds = $state<Cred[] | null>(null);
	let kinds = $state<Kind[]>([]);
	let open = $state(false);
	let error = $state('');

	const label = (id: string) => kinds.find((k) => k.id === id)?.label ?? id;

	async function load() {
		try {
			[creds, kinds] = await Promise.all([api<Cred[]>('/api/providers'), api<Kind[]>('/api/providers/kinds')]);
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
	<Button onclick={() => (open = true)}><IconPlus size={18} /> Create credential</Button>
</div>
<p class="lead">Access KronDNS uses to change records at your DNS provider. Each is checked when you add it and stored encrypted.</p>

{#if error}<p class="err" role="alert">{error}</p>{/if}

{#if creds === null}
	<Loader text="Loading…" />
{:else if creds.length === 0}
	<Card><p class="empty">No credentials yet. Create one, or do it while adding a host.</p></Card>
{:else}
	<ul class="list">
		{#each creds as c (c.id)}
			<li>
				<div><strong>{c.name}</strong><small>{label(c.kind)}</small></div>
				<button class="icon" aria-label="Delete {c.name}" onclick={() => remove(c)}><IconTrash size={20} /></button>
			</li>
		{/each}
	</ul>
{/if}

<CredentialModal {open} {kinds} onclose={() => (open = false)} oncreated={async () => { open = false; await load(); }} />

<style>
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
