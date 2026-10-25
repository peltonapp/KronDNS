<script lang="ts">
	// Passkeys: sign in with a fingerprint, face or device PIN instead of typing a password.
	import { api, ApiError } from '#lib/api';
	import { ago } from '#lib/time';
	import { passkeysSupported, registerPasskey } from '#lib/webauthn';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
	import Status from '#lib/Status.svelte';
	import IconKey from '@tabler/icons-svelte/icons/key';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Key { id: number; name: string; createdAt: string; lastUsedAt?: string }
	let keys = $state<Key[] | null>(null);
	let msg = $state('');

	let open = $state(false);
	let name = $state('');
	let password = $state('');
	let formErr = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);
	const supported = passkeysSupported();

	const load = async () => (keys = await api<Key[]>('/api/profile/passkeys'));
	$effect(() => {
		load();
	});

	function start() {
		open = true;
		name = '';
		password = '';
		formErr = null;
	}
	async function add(e: Event) {
		e.preventDefault();
		busy = true;
		formErr = null;
		try {
			await registerPasskey(password, name.trim());
			open = false;
			msg = 'Passkey added.';
			await load();
		} catch (x) {
			formErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: x instanceof Error ? x.message : 'Could not add the passkey' };
		} finally {
			busy = false;
		}
	}

	// Removing one asks for the password in the same dialog as the confirmation.
	let removing = $state<Key | null>(null);
	let rmPassword = $state('');
	let rmErr = $state('');
	async function remove(e: Event) {
		e.preventDefault();
		rmErr = '';
		try {
			await api(`/api/profile/passkeys/${removing!.id}/remove`, { body: { password: rmPassword } });
			removing = null;
			rmPassword = '';
			msg = 'Passkey removed.';
			await load();
		} catch (x) {
			rmErr = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
</script>

<section>
	<div class="about">
		<h2>Passkeys</h2>
		<p>Sign in with the unlock of your phone or computer, or a security key. A passkey replaces both the password and the code, and cannot be phished.</p>
		<p>Passkeys belong to this address. If you change the public URL to another host name, they stop working.</p>
	</div>
	<div class="controls">
		{#if !supported}<p class="note">This browser cannot use passkeys here. Passkeys need HTTPS (or localhost).</p>{/if}
		{#if keys && keys.length}
			<ul class="keys">
				{#each keys as k (k.id)}
					<li>
						<IconKey size={20} />
						<div>
							<strong>{k.name}</strong>
							<small>added {ago(k.createdAt)} · {k.lastUsedAt ? `last used ${ago(k.lastUsedAt)}` : 'never used'}</small>
						</div>
						<button class="icon" aria-label="Remove {k.name}" onclick={() => { removing = k; rmPassword = ''; rmErr = ''; }}><IconTrash size={18} /></button>
					</li>
				{/each}
			</ul>
		{/if}
		<div class="row"><Button type="button" onclick={start} disabled={!supported}>Add a passkey</Button></div>
		<Status text={msg} />
	</div>
</section>

<Modal {open} title="Add a passkey" onclose={() => (open = false)}>
	<form id="addkey" onsubmit={add}>
		<Field label="Name" hint="So you can tell them apart, e.g. “Laptop” or “YubiKey”.">
			<input class="input" bind:value={name} maxlength="64" placeholder="Passkey" />
		</Field>
		<Field label="Your password" error={formErr?.field === 'password' ? formErr.msg : ''}>
			<PasswordInput bind:value={password} autocomplete="current-password" required />
		</Field>
		<Status tone="err" text={formErr && formErr.field !== 'password' ? formErr.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (open = false)}>Cancel</Button>
		<Button type="submit" form="addkey" disabled={busy}>{busy ? 'Waiting for your device…' : 'Continue'}</Button>
	{/snippet}
</Modal>

<Modal open={removing !== null} title={removing ? `Remove “${removing.name}”?` : ''} onclose={() => (removing = null)}>
	<form id="rmkey" onsubmit={remove}>
		<p class="lead">You will not be able to sign in with it any more.</p>
		<Field label="Your password" error={rmErr}>
			<PasswordInput bind:value={rmPassword} autocomplete="current-password" required />
		</Field>
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (removing = null)}>Cancel</Button>
		<Button type="submit" form="rmkey" variant="danger">Remove</Button>
	{/snippet}
</Modal>

<style>
	.note {
		margin: 0;
		color: var(--muted);
	}
	.keys {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.keys li {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.7rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--card);
	}
	.keys div {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	small {
		color: var(--muted);
	}
	.lead {
		margin: 0 0 0.75rem;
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
	.icon:hover {
		background: var(--secondary);
		color: var(--danger);
	}
</style>
