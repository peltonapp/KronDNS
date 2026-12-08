<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import Toggle from '#lib/Toggle.svelte';

	let { open, onclose, oncreated }: { open: boolean; onclose: () => void; oncreated: () => void | Promise<void> } = $props();

	let inv = $state({ email: '', role: 'user', sendEmail: false });
	let invErr = $state<{ field?: string; msg: string } | null>(null);
	let result = $state<{ link: string; emailed: boolean; emailError?: string } | null>(null);
	let emailReady = $state<boolean | null>(null); // null while we check

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			inv = { email: '', role: 'user', sendEmail: false };
			invErr = null;
			result = null;
			emailReady = null;
			api<{ configured: boolean }>('/api/settings/email').then((r) => (emailReady = r.configured)).catch(() => (emailReady = false));
		}
		wasOpen = open;
	});

	async function createInvite(e: Event) {
		e.preventDefault();
		invErr = null;
		try {
			result = await api('/api/invites', { body: { ...inv, sendEmail: inv.sendEmail && !!inv.email && emailReady === true } });
			await oncreated();
		} catch (x) {
			invErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}
</script>

<Modal {open} title={result ? 'Invite ready' : 'Invite someone'} {onclose}>
	{#if result}
		<p class="lead">Share this link. It works once and expires in 7 days. <strong>It is shown only now.</strong></p>
		<div class="link"><code>{result.link}</code></div>
		{#if result.emailed}<p class="ok">Email sent to {inv.email}.</p>{/if}
		<Status tone="err" text={result.emailError ? `Email not sent: ${result.emailError}` : ''} />
	{:else}
		<form id="invite" onsubmit={createInvite}>
			<Field label="Email (optional)" hint="Locks the invite to this address, and lets us email it." error={invErr?.field === 'email' ? invErr.msg : ''}>
				<input class="input" type="email" bind:value={inv.email} />
			</Field>
			<Field label="Role">
				<Select bind:value={inv.role} label="Role" options={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Admin' }]} />
			</Field>
			<Toggle
				bind:checked={inv.sendEmail}
				label="Send by email"
				description={emailReady === false ? "Email isn't set up on this instance yet." : !inv.email ? 'Enter an email address above to send the invite there.' : 'We email the link to the address above.'}
				onText="Send"
				offText="Don't send"
				disabled={!inv.email || emailReady !== true}
			/>
			{#if emailReady === false}<p class="hint">Set it up under <a href="/settings#email" onclick={onclose}>Settings → Email</a>, or just copy the link after creating the invite.</p>{/if}
			<Status tone="err" text={(invErr && !invErr.field) ? invErr.msg : ''} />
		</form>
	{/if}
	{#snippet footer()}
		{#if result}
			<CopyButton variant="button" text={result.link} label="Copy link" />
			<Button onclick={onclose}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={onclose}>Cancel</Button>
			<Button type="submit" form="invite">Create invite</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	form {
		display: grid;
		gap: 1rem;
	}
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.lead strong {
		color: var(--text);
	}
	.link {
		padding: 0.7rem;
		border-radius: 0.6rem;
		background: var(--bg);
		border: 1px solid var(--border);
	}
	.link code {
		font-family: var(--font-mono);
		font-size: 0.85rem;
		overflow-wrap: anywhere;
	}
	.hint {
		margin: 0;
		color: var(--muted);
		font-size: 0.88rem;
	}
	.hint a {
		color: var(--primary);
		font-weight: 600;
	}
	.ok {
		margin: 0;
		color: var(--muted);
		font-weight: 600;
	}
</style>
