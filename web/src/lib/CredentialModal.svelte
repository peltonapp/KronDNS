<script lang="ts">
	import Status from '#lib/Status.svelte';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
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
	interface Detail extends Credential { values: Record<string, string>; secrets: Record<string, boolean> }

	let {
		open,
		kinds,
		kindId = '',
		editId = null,
		onclose,
		oncreated,
		onsaved
	}: {
		open: boolean;
		kinds: Kind[];
		kindId?: string;
		/** Edit this credential instead of creating one. */
		editId?: number | null;
		onclose: () => void;
		oncreated?: (c: Credential) => void;
		onsaved?: (c: Credential) => void;
	} = $props();

	// These fields hold access to a DNS provider, not a sign-in for this site: browsers and password
	// managers are told to leave them alone (autocomplete is only a hint, so the managers get theirs too).
	const noFill = { autocomplete: 'off', 'data-1p-ignore': 'true', 'data-lpignore': 'true', 'data-bwignore': 'true', 'data-form-type': 'other' } as const;
	const noFillSecret = { ...noFill, autocomplete: 'new-password' } as const;

	// Every field starts as an empty string: a bound input cannot start out undefined.
	const blank = (id: string) => Object.fromEntries((kinds.find((k) => k.id === id)?.fields ?? []).map((f) => [f.key, '']));

	let kind = $state('');
	let name = $state('');
	let values = $state<Record<string, string>>({});
	let isSet = $state<Record<string, boolean>>({}); // secrets that already have a stored value (editing)
	let loading = $state(false);
	let busy = $state(false);
	let err = $state<{ field?: string; msg: string } | null>(null);
	const editing = $derived(editId !== null);

	// Start fresh every time the dialog opens; when editing, load what is stored first.
	$effect(() => {
		if (!open) return;
		err = null;
		isSet = {};
		if (editId === null) {
			const first = kindId || kinds[0]?.id || '';
			kind = first; // not read back: this effect must not depend on what the person picks next
			name = '';
			values = blank(first);
			return;
		}
		let stale = false;
		loading = true;
		api<Detail>(`/api/providers/${editId}`)
			.then((d) => {
				if (stale) return;
				kind = d.kind;
				name = d.name;
				values = { ...blank(d.kind), ...d.values };
				isSet = d.secrets;
			})
			.catch((x) => {
				if (!stale) err = { msg: x instanceof ApiError ? x.message : 'Could not load the credential' };
			})
			.finally(() => {
				if (!stale) loading = false;
			});
		return () => (stale = true);
	});
	const current = $derived(kinds.find((k) => k.id === kind));
	const fields = $derived(current?.fields ?? []);
	const help = $derived(current?.help);
	// Fields can appear after the values were set (the kinds load late): fill them in before they are drawn.
	$effect.pre(() => {
		for (const f of fields) if (values[f.key] === undefined) values[f.key] = '';
	});

	async function submit(e: Event) {
		e.preventDefault();
		busy = true;
		err = null;
		try {
			if (editing) {
				onsaved?.(await api<Credential>(`/api/providers/${editId}`, { method: 'PUT', body: { name, credentials: values } }));
			} else {
				oncreated?.(await api<Credential>('/api/providers', { body: { kind, name, credentials: values } }));
			}
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}
</script>

<Modal {open} title={editing ? 'Edit credential' : 'Create credential'} {onclose}>
	<p class="lead">
		{#if editing}
			Change the name or the details. A secret stays as it is unless you type a new one. Changed details are checked again where the provider allows it.
		{:else}
			A credential lets KronDNS change DNS records in your account. It is checked where the provider allows it, and stored encrypted.
		{/if}
	</p>
	<form id="credform" onsubmit={submit} autocomplete="off">
		<Field label="Provider">
			{#if editing}
				<input class="input" value={current?.label ?? kind} readonly disabled aria-label="Provider (cannot be changed)" {...noFill} />
			{:else}
				<Select bind:value={kind} label="Provider" onselect={() => (values = blank(kind))} options={kinds.map((k) => ({ value: k.id, label: k.label }))} />
			{/if}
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
			<input class="input" name="credential-label" bind:value={name} required disabled={loading} {...noFill} />
		</Field>
		{#each fields as f (f.key)}
			<Field label={f.label + (f.optional ? ' (optional)' : '')} error={err?.field === 'credentials' ? err.msg : ''}>
				{#if f.secret}
					<PasswordInput
						bind:value={values[f.key]}
						name="credential-{f.key}"
						noun="secret"
						placeholder={editing && isSet[f.key] ? 'Unchanged. Type to replace it.' : f.placeholder}
						required={!f.optional && !(editing && isSet[f.key])}
						{...noFillSecret}
					/>
				{:else}
					<input class="input mono" name="credential-{f.key}" type="text" bind:value={values[f.key]} placeholder={f.placeholder} required={!f.optional} disabled={loading} {...noFill} />
				{/if}
			</Field>
		{/each}
		<Status tone="err" text={(err && !['name', 'credentials'].includes(err.field ?? '')) ? err.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={onclose} disabled={busy}>Cancel</Button>
		<Button type="submit" form="credform" disabled={busy || loading}>{busy ? 'Checking…' : editing ? 'Save' : 'Verify and save'}</Button>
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
