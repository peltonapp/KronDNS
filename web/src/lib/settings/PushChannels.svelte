<script lang="ts">
	// Extra ways to be alerted besides email: ntfy (self-hostable) and Pushover. Each person
	// adds their own; the secrets are stored encrypted and never shown again.
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import IconBell from '@tabler/icons-svelte/icons/bell-ringing';
	import IconSend from '@tabler/icons-svelte/icons/send';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Kind { id: string; label: string; help: string; fields: { key: string; label: string; secret: boolean; optional?: boolean; placeholder?: string }[] }
	interface Channel { id: number; kind: string; label: string; name: string; summary: string }

	let kinds = $state<Kind[]>([]);
	let channels = $state<Channel[] | null>(null);
	let msg = $state('');
	let err = $state('');
	let testing = $state<number | null>(null);

	const load = async () => (channels = await api<Channel[]>('/api/notifications/channels'));
	$effect(() => {
		load();
		api<Kind[]>('/api/notifications/kinds').then((k) => (kinds = k));
	});

	let open = $state(false);
	let kind = $state('ntfy');
	let name = $state('');
	let values = $state<Record<string, string>>({});
	let formErr = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);
	const spec = $derived(kinds.find((k) => k.id === kind));

	function start() {
		open = true;
		kind = kinds[0]?.id ?? 'ntfy';
		name = '';
		values = {};
		formErr = null;
	}
	async function add(e: Event) {
		e.preventDefault();
		busy = true;
		formErr = null;
		try {
			await api('/api/notifications/channels', { body: { kind, name: name || spec?.label, config: values } });
			open = false;
			msg = 'Added. Press the send icon to try it.';
			await load();
		} catch (x) {
			formErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}

	async function test(c: Channel) {
		testing = c.id;
		msg = err = '';
		try {
			await api(`/api/notifications/channels/${c.id}/test`, { method: 'POST' });
			msg = `A test alert was sent through ${c.name}.`;
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		} finally {
			testing = null;
		}
	}
	async function remove(c: Channel) {
		if (!(await confirmDialog({ title: `Remove “${c.name}”?`, message: 'Alerts stop going there.', confirmLabel: 'Remove', danger: true }))) return;
		await api(`/api/notifications/channels/${c.id}`, { method: 'DELETE' });
		await load();
	}
</script>

<section>
	<div class="about">
		<h2>Push notifications</h2>
		<p>Get the same alerts on your phone. <strong>ntfy</strong> can be run on your own server; Pushover is a paid service.</p>
	</div>
	<div class="controls">
		{#if channels && channels.length}
			<ul class="chs">
				{#each channels as c (c.id)}
					<li>
						<IconBell size={20} />
						<div>
							<strong>{c.name}</strong>
							<small>{c.label}{c.summary ? ` · ${c.summary}` : ''}</small>
						</div>
						<button class="icon" aria-label="Send a test alert through {c.name}" title="Send a test" disabled={testing !== null} onclick={() => test(c)}><IconSend size={18} /></button>
						<button class="icon bad" aria-label="Remove {c.name}" onclick={() => remove(c)}><IconTrash size={18} /></button>
					</li>
				{/each}
			</ul>
		{/if}
		<div class="row"><Button type="button" variant="secondary" onclick={start}>Add a channel</Button></div>
		<Status text={err || msg} tone={err ? 'err' : 'ok'} />
	</div>
</section>

<Modal {open} title="Add a push channel" onclose={() => (open = false)}>
	<form id="addch" onsubmit={add}>
		<Field label="Service">
			<Select bind:value={kind} label="Service" onselect={() => (values = {})} options={kinds.map((k) => ({ value: k.id, label: k.label }))} />
		</Field>
		{#if spec}<p class="help">{spec.help}</p>{/if}
		<Field label="Name" hint="So you can tell them apart, e.g. “My phone”." error={formErr?.field === 'name' ? formErr.msg : ''}>
			<input class="input" bind:value={name} maxlength="64" placeholder={spec?.label} />
		</Field>
		{#each spec?.fields ?? [] as f (f.key)}
			<Field label={f.label + (f.optional ? ' (optional)' : '')}>
				<input class="input mono" type={f.secret ? 'password' : 'text'} bind:value={values[f.key]} placeholder={f.placeholder} autocomplete="off" required={!f.optional} />
			</Field>
		{/each}
		<Status tone="err" text={formErr && formErr.field !== 'name' ? formErr.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (open = false)}>Cancel</Button>
		<Button type="submit" form="addch" disabled={busy}>{busy ? 'Saving…' : 'Add'}</Button>
	{/snippet}
</Modal>

<style>
	.chs {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.chs li {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.7rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--card);
	}
	.chs div {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	small {
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.help {
		margin: 0;
		font-size: 0.9rem;
		color: var(--muted);
	}
	form {
		display: grid;
		gap: 0.75rem;
	}
	.icon {
		display: grid;
		place-items: center;
		padding: 0.4rem;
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
	.icon.bad:hover {
		color: var(--danger);
	}
	.icon:disabled {
		opacity: 0.4;
		cursor: default;
	}
</style>
