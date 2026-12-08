<script lang="ts">
	// Two-factor sign-in with an authenticator app: turn on (scan, confirm with a code, keep
	// the recovery codes), make new recovery codes, turn off. Each change asks for the password.
	import { api, ApiError } from '#lib/api';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
	import Status from '#lib/Status.svelte';

	type Mode = 'on' | 'off' | 'recovery';
	let status = $state<{ enabled: boolean; recoveryCodes: number } | null>(null);
	let msg = $state('');

	let open = $state<Mode | null>(null);
	let password = $state('');
	let code = $state('');
	let err = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);
	// Steps of turning it on: password, then scan and confirm, then keep the codes.
	let setup = $state<{ secret: string; qr: string } | null>(null);
	let codes = $state<string[] | null>(null);

	const load = async () => (status = await api('/api/profile/totp'));
	$effect(() => {
		load();
	});

	function start(mode: Mode) {
		open = mode;
		password = code = '';
		err = null;
		setup = null;
		codes = null;
	}
	const close = () => {
		open = null;
		setup = null;
		codes = null;
		password = code = '';
	};

	async function submit(e: Event) {
		e.preventDefault();
		err = null;
		busy = true;
		try {
			if (open === 'on' && !setup) {
				setup = await api('/api/profile/totp/setup', { body: { password } });
				password = '';
			} else if (open === 'on') {
				codes = (await api<{ recoveryCodes: string[] }>('/api/profile/totp/enable', { body: { code } })).recoveryCodes;
				msg = 'Two-factor sign-in is on.';
			} else if (open === 'recovery') {
				codes = (await api<{ recoveryCodes: string[] }>('/api/profile/totp/recovery', { body: { password } })).recoveryCodes;
				password = '';
			} else if (open === 'off') {
				await api('/api/profile/totp/disable', { body: { password } });
				msg = 'Two-factor sign-in is off.';
				close();
			}
			await load();
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}

	const title = $derived(
		codes ? 'Recovery codes' : open === 'on' ? (setup ? 'Scan and confirm' : 'Turn on two-factor sign-in') : open === 'off' ? 'Turn off two-factor sign-in' : 'New recovery codes'
	);
	const needsPassword = $derived(open === 'off' || open === 'recovery' || (open === 'on' && !setup));
</script>

<section>
	<div class="about">
		<h2>Two-factor sign-in</h2>
		<p>Besides the password, signing in asks for a 6-digit code from an authenticator app on your phone.</p>
	</div>
	<div class="controls">
		{#if status}
			<div class="state">
				<Badge tone={status.enabled ? 'ok' : 'neutral'}>{status.enabled ? 'on' : 'off'}</Badge>
				{#if status.enabled}<small>{status.recoveryCodes} recovery code{status.recoveryCodes === 1 ? '' : 's'} left</small>{/if}
			</div>
			<div class="row">
				{#if status.enabled}
					<Button type="button" variant="secondary" onclick={() => start('recovery')}>New recovery codes</Button>
					<Button type="button" variant="danger" onclick={() => start('off')}>Turn off</Button>
				{:else}
					<Button type="button" onclick={() => start('on')}>Turn on</Button>
				{/if}
			</div>
		{/if}
		<Status text={msg} />
	</div>
</section>

<Modal open={open !== null} {title} onclose={close}>
	{#if codes}
		<p class="lead"><strong>Keep these somewhere safe. They are shown only now.</strong> Each works once if you lose your phone.</p>
		<ul class="codes">{#each codes as c}<li class="mono">{c}</li>{/each}</ul>
		<CopyButton variant="button" text={codes.join('\n')} label="Copy all" />
	{:else}
		<form id="tf" onsubmit={submit}>
			{#if setup}
				<p class="lead">Scan this with an authenticator app (Aegis, 2FAS, Google Authenticator, 1Password…), then enter the code it shows.</p>
				<div class="qr"><img src={setup.qr} alt="QR code for the authenticator app" width="200" height="200" /></div>
				<p class="lead">Or type this key in: <code class="mono">{setup.secret}</code> <CopyButton text={setup.secret} label="Copy key" /></p>
				<Field label="Code from the app" error={err?.field === 'code' ? err.msg : ''}>
					<input class="input mono" bind:value={code} inputmode="numeric" autocomplete="one-time-code" maxlength="7" required />
				</Field>
			{:else if open === 'off'}
				<p class="lead">Signing in will need only the password again.</p>
			{:else if open === 'recovery'}
				<p class="lead">The old codes stop working.</p>
			{/if}
			{#if needsPassword}
				<Field label="Your password" error={err?.field === 'password' ? err.msg : ''}>
					<PasswordInput bind:value={password} autocomplete="current-password" required />
				</Field>
			{/if}
			<Status tone="err" text={err && err.field !== 'password' && err.field !== 'code' ? err.msg : ''} />
		</form>
	{/if}
	{#snippet footer()}
		{#if codes}
			<Button onclick={close}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={close}>Cancel</Button>
			<Button type="submit" form="tf" variant={open === 'off' ? 'danger' : 'primary'} disabled={busy}>
				{open === 'off' ? 'Turn off' : setup ? 'Confirm' : 'Continue'}
			</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	.state {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	small {
		color: var(--muted);
	}
	.lead {
		margin: 0 0 0.75rem;
		color: var(--muted);
	}
	.lead strong {
		color: var(--text);
	}
	form {
		display: grid;
		gap: 0.75rem;
	}
	.qr {
		display: grid;
		place-items: center;
	}
	.qr img {
		border-radius: 0.5rem;
		border: 1px solid var(--border);
	}
	.codes {
		list-style: none;
		margin: 0 0 0.75rem;
		padding: 0.75rem;
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.4rem 1rem;
		background: var(--bg);
		border: 1px solid var(--border);
		border-radius: 0.6rem;
		font-size: 0.95rem;
	}
</style>
