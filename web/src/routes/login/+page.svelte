<script lang="ts">
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto, invalidateAll } from '$app/navigation';
	import { api, ApiError } from '#lib/api';
	import { solveCaptcha } from '#lib/captcha';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Field from '#lib/Field.svelte';
	import Logo from '#lib/Logo.svelte';
	import { passkeysSupported, signInWithPasskey } from '#lib/webauthn';
	import IconKey from '@tabler/icons-svelte/icons/key';

	let login = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);
	// Set once the password was right and the account asks for a code as well.
	let ticket = $state('');
	let code = $state('');
	// Whether the sign-in asks for the proof-of-work check every time (Settings → Instance).
	let captcha = $state('off');
	let checking = $state(false);

	$effect(() => {
		api<{ captcha: string }>('/api/auth/options').then((r) => (captcha = r.captcha), () => {});
	});

	// Solves the check, which the server asks for always, or once a sign-in looks like guessing.
	async function withCheck() {
		checking = true;
		try {
			return await solveCaptcha(login);
		} finally {
			checking = false;
		}
	}

	async function done() {
		await invalidateAll();
		await goto('/');
	}

	async function submit(e: Event) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const send = (c = '') => api<{ twoFactor?: boolean; ticket?: string }>('/api/auth/login', { body: { login, password, captcha: c } });
			let r;
			try {
				r = await send(captcha === 'always' ? await withCheck() : '');
			} catch (err) {
				if (!(err instanceof ApiError && err.field === 'captcha')) throw err;
				r = await send(await withCheck());
			}
			if (r.twoFactor && r.ticket) ticket = r.ticket;
			else await done();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Could not reach the server';
		} finally {
			busy = false;
		}
	}

	async function second(e: Event) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api('/api/auth/login/2fa', { body: { ticket, code } });
			await done();
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Could not reach the server';
			if (err instanceof ApiError && err.status === 401 && /expired/.test(err.message)) back();
		} finally {
			busy = false;
		}
	}

	async function withPasskey() {
		busy = true;
		error = '';
		try {
			await signInWithPasskey();
			await done();
		} catch (err) {
			error = err instanceof Error ? err.message : 'Could not use the passkey';
		} finally {
			busy = false;
		}
	}

	function back() {
		ticket = '';
		code = '';
		password = '';
	}
</script>

<main>
	<Card>
		{#if !ticket}
			<form onsubmit={submit}>
				<div class="head"><Logo size={48} /><h1>Sign in</h1></div>
				<Field label="Username or email">
					<input class="input" bind:value={login} autocomplete="username" required />
				</Field>
				<Field label="Password" {error}>
					<PasswordInput bind:value={password} autocomplete="current-password" required />
				</Field>
				<Button type="submit" disabled={busy}>{checking ? 'Checking…' : busy ? 'Signing in…' : 'Sign in'}</Button>
				{#if passkeysSupported()}
					<div class="or"><span>or</span></div>
					<Button type="button" variant="secondary" onclick={withPasskey} disabled={busy}><IconKey size={18} /> Sign in with a passkey</Button>
				{/if}
			</form>
		{:else}
			<form onsubmit={second}>
				<div class="head"><Logo size={48} /><h1>Your code</h1></div>
				<p class="lead">Enter the 6-digit code from your authenticator app, or one of your recovery codes.</p>
				<Field label="Code" {error}>
					<input class="input mono" bind:value={code} autocomplete="one-time-code" inputmode="text" autocapitalize="none" spellcheck="false" required />
				</Field>
				<div class="row">
					<Button type="button" variant="secondary" onclick={back} disabled={busy}>Back</Button>
					<Button type="submit" disabled={busy}>{busy ? 'Checking…' : 'Sign in'}</Button>
				</div>
			</form>
		{/if}
	</Card>
</main>

<style>
	main {
		display: grid;
		place-items: center;
		min-height: 100vh;
		padding: 1.5rem;
	}
	main :global(.card) {
		width: min(100%, 24rem);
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
	}
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.or {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		color: var(--muted);
		font-size: 0.85rem;
	}
	.or::before,
	.or::after {
		content: '';
		flex: 1;
		height: 1px;
		background: var(--border);
	}
	.row {
		display: flex;
		gap: 0.6rem;
		justify-content: flex-end;
	}
</style>
