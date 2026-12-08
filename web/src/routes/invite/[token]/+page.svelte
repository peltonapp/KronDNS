<script lang="ts">
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto, invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '#lib/api';
	import { cleanUsername } from '#lib/format';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Field from '#lib/Field.svelte';
	import Loader from '#lib/Loader.svelte';
	import Logo from '#lib/Logo.svelte';
	import FluidField from '#lib/FluidField.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';

	const token = page.params.token;

	let phase = $state<'checking' | 'ok' | 'invalid'>('checking');
	let instanceName = $state('KronDNS');
	let lockedEmail = $state('');
	let username = $state('');
	let displayName = $state('');
	let email = $state('');
	let password = $state('');
	let confirm = $state('');
	let err = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);

	$effect(() => {
		api<{ email: string; instanceName: string }>(`/api/invites/${token}/check`)
			.then((r) => {
				instanceName = r.instanceName;
				lockedEmail = r.email;
				email = r.email;
				phase = 'ok';
			})
			.catch(() => (phase = 'invalid'));
	});

	async function submit(e: Event) {
		e.preventDefault();
		err = null;
		if (password !== confirm) {
			err = { field: 'confirm', msg: 'Passwords do not match' };
			return;
		}
		busy = true;
		try {
			await api(`/api/invites/${token}/accept`, { body: { username, displayName, email, password } });
			await invalidateAll();
			await goto('/');
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}
</script>

<FluidField level={1} />

<main>
	<Card>
		{#if phase === 'checking'}
			<Loader text="Checking your invite…" />
		{:else if phase === 'invalid'}
			<div class="head"><Logo size={44} /><h1>Invite not valid</h1></div>
			<p class="lead">This invite link is wrong, already used, or expired. Ask the person who invited you for a new one.</p>
		{:else}
			<form onsubmit={submit}>
				<div class="head"><Logo size={44} /><h1>Join {instanceName}</h1></div>
				<p class="lead">Choose how you'll sign in.</p>
				<Field label="Username" hint="a-z, 0-9 and _" error={err?.field === 'username' ? err.msg : ''}>
					<input class="input mono" value={username} oninput={(e) => { username = cleanUsername(e.currentTarget.value); e.currentTarget.value = username; }} maxlength="32" autocomplete="username" autocapitalize="none" spellcheck="false" required />
				</Field>
				<Field label="Display name (optional)" error={err?.field === 'displayName' ? err.msg : ''}>
					<input class="input" bind:value={displayName} />
				</Field>
				<Field label="Email (optional)" hint={lockedEmail ? 'Set by your invite.' : ''} error={err?.field === 'email' ? err.msg : ''}>
					<input class="input" type="email" bind:value={email} readonly={!!lockedEmail} />
				</Field>
				<Field label="Password" error={err?.field === 'password' ? err.msg : ''}>
					<PasswordInput bind:value={password} autocomplete="new-password" required showLength />
				</Field>
				<Field label="Confirm password" error={err?.field === 'confirm' ? err.msg : ''}>
					<PasswordInput bind:value={confirm} autocomplete="new-password" required />
				</Field>
				<PasswordMeter {password} userInputs={[username, email]} />
				{#if err && !err.field}<p class="error" role="alert">{err.msg}</p>{/if}
				<div class="nav"><Button type="submit" disabled={busy}>{busy ? 'Creating…' : 'Create account'}</Button></div>
			</form>
		{/if}
	</Card>
</main>

<style>
	main {
		position: relative;
		z-index: 1;
		display: grid;
		place-items: center;
		min-height: 100vh;
		padding: 1.5rem;
	}
	main :global(.card) {
		width: min(100%, 28rem);
	}
	form {
		display: grid;
		gap: 1rem;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 0.75rem;
	}
	h1 {
		margin: 0;
		font-size: 1.4rem;
	}
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.nav {
		display: flex;
		justify-content: flex-end;
		padding-bottom: 4px;
	}
	.error {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
