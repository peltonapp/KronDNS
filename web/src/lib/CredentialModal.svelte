<script lang="ts">
	import Status from '#lib/Status.svelte';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import IconExternal from '@tabler/icons-svelte/icons/external-link';

	export interface Kind {
		id: string;
		label: string;
		fields: { key: string; label: string; secret: boolean; optional?: boolean; placeholder?: string }[];
		/** How to get these credentials, with an optional link that opens the provider's page. */
		help?: { text: string; url?: string; label?: string };
	}
	export interface Credential { id: number; kind: string; name: string }

	let {
		open,
		kinds,
		kindId = '',
		onclose,
		oncreated
	}: { open: boolean; kinds: Kind[]; kindId?: string; onclose: () => void; oncreated: (c: Credential) => void } = $props();

	let kind = $state('');
	let name = $state('');
	let values = $state<Record<string, string>>({});
	let busy = $state(false);
	let err = $state<{ field?: string; msg: string } | null>(null);

	// Start fresh every time the dialog opens.
	$effect(() => {
		if (open) {
			kind = kindId || kinds[0]?.id || '';
			name = '';
			values = {};
			err = null;
		}
	});
	const fields = $derived(kinds.find((k) => k.id === kind)?.fields ?? []);
	const help = $derived(kinds.find((k) => k.id === kind)?.help);

	async function submit(e: Event) {
		e.preventDefault();
		busy = true;
		err = null;
		try {
			const c = await api<Credential>('/api/providers', { body: { kind, name, credentials: values } });
			oncreated(c);
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}
</script>

<Modal {open} title="Create credential" {onclose}>
	<p class="lead">A credential lets KronDNS change DNS records in your account. It is checked where the provider allows it, and stored encrypted.</p>
	<form id="credform" onsubmit={submit}>
		<Field label="Provider">
			<Select bind:value={kind} label="Provider" onselect={() => (values = {})} options={kinds.map((k) => ({ value: k.id, label: k.label }))} />
		</Field>
		{#if help}
			<div class="help">
				<p>{help.text}</p>
				{#if help.url}
					<Button variant="secondary" href={help.url} external><IconExternal size={18} /> {help.label ?? 'Open'}</Button>
				{/if}
			</div>
		{/if}
		<Field label="Name" hint="A label for you, e.g. “Personal Cloudflare”." error={err?.field === 'name' ? err.msg : ''}>
			<input class="input" bind:value={name} required />
		</Field>
		{#each fields as f (f.key)}
			<Field label={f.label + (f.optional ? ' (optional)' : '')} error={err?.field === 'credentials' ? err.msg : ''}>
				<input class="input mono" type={f.secret ? 'password' : 'text'} bind:value={values[f.key]} placeholder={f.placeholder} autocomplete="off" required={!f.optional} />
			</Field>
		{/each}
		<Status tone="err" text={(err && !['name', 'credentials'].includes(err.field ?? '')) ? err.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={onclose} disabled={busy}>Cancel</Button>
		<Button type="submit" form="credform" disabled={busy}>{busy ? 'Checking…' : 'Verify and save'}</Button>
	{/snippet}
</Modal>

<style>
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.help {
		display: grid;
		justify-items: start;
		gap: 0.6rem;
		padding: 0.75rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
	}
	.help p {
		margin: 0;
		font-size: 0.9rem;
		color: var(--muted);
	}
</style>
