<script lang="ts">
	// The push tokens of one host: list, create (the secret is shown once) and revoke.
	import { api } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Modal from '#lib/Modal.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Token { id: number; prefix: string; label: string; lastUsedAt?: string; revoked: boolean }
	let { host, onclose }: { host: { id: number; name: string } | null; onclose: () => void } = $props();

	const origin = typeof location === 'undefined' ? '' : location.origin;
	let tokens = $state<Token[]>([]);
	let label = $state('');
	let fresh = $state<{ token: string; prefix: string } | null>(null);

	const reload = async () => (tokens = await api<Token[]>(`/api/hosts/${host!.id}/tokens`));
	let shownFor = 0;
	$effect(() => {
		if (host && host.id !== shownFor) {
			shownFor = host.id;
			fresh = null;
			label = '';
			reload();
		}
		if (!host) shownFor = 0;
	});

	async function create(e: Event) {
		e.preventDefault();
		fresh = await api(`/api/hosts/${host!.id}/tokens`, { body: { label } });
		label = '';
		await reload();
	}
	async function revoke(t: Token) {
		const ok = await confirmDialog({ title: `Revoke token ${t.prefix}?`, message: 'Devices using it stop updating immediately.', confirmLabel: 'Revoke', danger: true });
		if (!ok) return;
		await api(`/api/tokens/${t.id}`, { method: 'DELETE' });
		await reload();
	}
</script>

<Modal open={host !== null} title={host ? `Tokens for ${host.name}` : ''} {onclose} wide>
	{#if host}
		{#if tokens.length === 0}<p class="none">No tokens yet.</p>{/if}
		{#each tokens as t (t.id)}
			<div class="tok">
				<span class="mono">{t.prefix}</span>
				<small>{t.label || 'no label'}{t.lastUsedAt ? ` · last used ${t.lastUsedAt}` : ' · never used'}</small>
				{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
					<button class="icon" aria-label="Revoke {t.prefix}" onclick={() => revoke(t)}><IconTrash size={18} /></button>
				{/if}
			</div>
		{/each}
		<form class="inline" onsubmit={create}>
			<input class="input" placeholder="Label, e.g. router" bind:value={label} aria-label="Token label" />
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
		<Button onclick={onclose}>Close</Button>
	{/snippet}
</Modal>

<style>
	.none {
		margin: 0;
		color: var(--muted);
	}
	.tok {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		flex-wrap: wrap;
	}
	.tok small {
		flex: 1;
		color: var(--muted);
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
	.icon:hover {
		background: var(--secondary);
		color: var(--text);
	}
</style>
