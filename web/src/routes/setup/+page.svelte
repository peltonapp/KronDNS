<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { api, ApiError } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Field from '$lib/Field.svelte';
	import Loader from '$lib/Loader.svelte';
	import Logo from '$lib/Logo.svelte';
	import Welcome from '$lib/Welcome.svelte';

	let { data } = $props();

	const steps = ['code', 'account', 'avatar', 'instance', 'signup', 'smtp', 'ip', 'updates', 'review'] as const;
	type Step = (typeof steps)[number];
	const titles: Record<Step, string> = {
		code: 'Setup code',
		account: 'Admin account',
		avatar: 'Profile picture',
		instance: 'This instance',
		signup: 'Who can join',
		smtp: 'Email (optional)',
		ip: 'IP detection',
		updates: 'Updates',
		review: 'Review'
	};
	// Which step owns which server-side field error.
	const fieldStep: Record<string, Step> = {
		username: 'account', email: 'account', displayName: 'account', password: 'account',
		gravatar: 'avatar', instanceName: 'instance', publicUrl: 'instance', signupMode: 'signup',
		smtp: 'smtp', ipSources: 'ip'
	};

	let step = $state<Step>('code');
	let idx = $derived(steps.indexOf(step));
	let error = $state('');
	let errorField = $state('');
	let busy = $state(false);

	let code = $state('');
	let username = $state('');
	let displayName = $state('');
	let email = $state('');
	let password = $state('');
	let confirm = $state('');
	let gravatar = $state(false);
	let instanceName = $state('KronDNS');
	let publicUrl = $state(typeof location === 'undefined' ? '' : location.origin);
	let signupMode = $state<'invite' | 'closed'>('invite');
	let useSmtp = $state(false);
	let smtp = $state({ host: '', port: 587, security: 'starttls', username: '', password: '', from: '' });
	let stun = $state((data.defaults?.ipSources.stun ?? []).join('\n'));
	let https = $state((data.defaults?.ipSources.https ?? []).join('\n'));
	let updateCheck = $state(false);

	let welcome = $state(false);

	const strength = $derived(
		password.length === 0 ? '' : password.length < 10 ? 'Too short' : password.length < 14 ? 'OK' : 'Good'
	);
	const lines = (s: string) => s.split('\n').map((l) => l.trim()).filter(Boolean);

	function fail(msg: string, field = '') {
		error = msg;
		errorField = field;
	}
	function go(to: Step) {
		error = '';
		errorField = '';
		step = to;
	}

	// Cheap client checks for quick feedback; the server is the source of truth.
	function localCheck(): boolean {
		if (step === 'account') {
			if (!/^[A-Za-z0-9][A-Za-z0-9._-]{2,31}$/.test(username))
				return fail('3-32 characters: letters, digits, dot, dash, underscore', 'username'), false;
			if (email && !/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email)) return fail('Enter a valid email address', 'email'), false;
			if (password.length < 10) return fail('Use at least 10 characters', 'password'), false;
			if (password !== confirm) return fail('Passwords do not match', 'confirm'), false;
		}
		if (step === 'instance') {
			if (!instanceName.trim()) return fail('Give the instance a name', 'instanceName'), false;
			try {
				const u = new URL(publicUrl);
				if (u.protocol !== 'http:' && u.protocol !== 'https:') throw 0;
			} catch {
				return fail('Enter a full URL, e.g. https://dns.example.com', 'publicUrl'), false;
			}
		}
		if (step === 'smtp' && useSmtp) {
			if (!smtp.host || !smtp.from) return fail('Host and from address are required', 'smtp'), false;
		}
		if (step === 'ip' && lines(https).length === 0) return fail('Keep at least one HTTPS echo endpoint', 'ipSources'), false;
		return true;
	}

	async function verify() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/verify', { body: { code } });
			go('account');
		} catch (e) {
			fail(e instanceof ApiError ? e.message : 'Could not reach the server');
		} finally {
			busy = false;
		}
	}

	function next() {
		if (step === 'code') return verify();
		if (!localCheck()) return;
		if (step === 'account' && !email) gravatar = false;
		go(steps[idx + 1]);
	}

	async function finish() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/complete', {
				body: {
					username, email, displayName, password, gravatar,
					instanceName, publicUrl, signupMode, updateCheck,
					smtp: useSmtp ? { ...smtp, port: Number(smtp.port) } : null,
					ipSources: { stun: lines(stun), https: lines(https) }
				}
			});
			welcome = true;
		} catch (e) {
			if (e instanceof ApiError) {
				if (e.field && fieldStep[e.field]) {
					go(fieldStep[e.field]);
					fail(e.message, e.field);
				} else fail(e.message);
			} else fail('Could not reach the server');
		} finally {
			busy = false;
		}
	}

	async function done() {
		await invalidateAll();
		await goto('/');
	}
</script>

{#if welcome}
	<Welcome title="Welcome to {instanceName}" onDone={done} />
{/if}

<main>
	<Card>
		<div class="head">
			<Logo size={44} />
			<div>
				<p class="eyebrow">Step {idx + 1} of {steps.length}</p>
				<h1>{titles[step]}</h1>
			</div>
		</div>
		<div class="bar" aria-hidden="true"><span style="width: {((idx + 1) / steps.length) * 100}%"></span></div>

		<form onsubmit={(e) => { e.preventDefault(); step === 'review' ? finish() : next(); }}>
			{#if step === 'code'}
				<p class="lead">
					To make sure only you can claim this instance, enter the code printed by the install script, or find it
					with <code>docker compose logs krondns | grep "setup code"</code>.
				</p>
				<Field label="Setup code" error={errorField === '' ? error : ''}>
					<input class="input mono code" bind:value={code} placeholder="XXXX-XXXX" autocomplete="off" autocapitalize="characters" spellcheck="false" required />
				</Field>
			{:else if step === 'account'}
				<Field label="Username" error={errorField === 'username' ? error : ''} hint="Used to sign in.">
					<input class="input" bind:value={username} autocomplete="username" required />
				</Field>
				<Field label="Display name (optional)" error={errorField === 'displayName' ? error : ''}>
					<input class="input" bind:value={displayName} placeholder={username} />
				</Field>
				<Field label="Email (optional)" error={errorField === 'email' ? error : ''} hint="Used for password reset and, if you opt in, Gravatar.">
					<input class="input" type="email" bind:value={email} autocomplete="email" />
				</Field>
				<Field label="Password" error={errorField === 'password' ? error : ''} hint={strength ? `${strength} · at least 10 characters, longer is better` : 'At least 10 characters. A long passphrase works well.'}>
					<input class="input" type="password" bind:value={password} autocomplete="new-password" required />
				</Field>
				<Field label="Confirm password" error={errorField === 'confirm' ? error : ''}>
					<input class="input" type="password" bind:value={confirm} autocomplete="new-password" required />
				</Field>
			{:else if step === 'avatar'}
				<p class="lead">
					Show your Gravatar as your profile picture? KronDNS fetches it on the server and caches it, so your
					browser never contacts Gravatar. Gravatar only sees this server's IP address and a hash of your email.
					You can change this later in settings.
				</p>
				<label class="choice" class:off={!email}>
					<input type="checkbox" bind:checked={gravatar} disabled={!email} />
					<span><strong>Use Gravatar</strong>{#if !email}<br /><small>Add an email address on the previous step to enable this.</small>{/if}</span>
				</label>
				{#if error && errorField === 'gravatar'}<p class="err" role="alert">{error}</p>{/if}
			{:else if step === 'instance'}
				<Field label="Instance name" error={errorField === 'instanceName' ? error : ''}>
					<input class="input" bind:value={instanceName} required />
				</Field>
				<Field label="Public URL" error={errorField === 'publicUrl' ? error : ''} hint="Used for invite links and the update URLs shown to clients.">
					<input class="input mono" bind:value={publicUrl} required />
				</Field>
			{:else if step === 'signup'}
				<p class="lead">How do other people get an account? You can always create accounts yourself.</p>
				<label class="choice">
					<input type="radio" bind:group={signupMode} value="invite" />
					<span><strong>Invite-only</strong><br /><small>Send an invite by email, or copy the invite link and share it yourself.</small></span>
				</label>
				<label class="choice">
					<input type="radio" bind:group={signupMode} value="closed" />
					<span><strong>Closed</strong><br /><small>Nobody can sign up. You create every account.</small></span>
				</label>
			{:else if step === 'smtp'}
				<p class="lead">Needed to email invites and password resets. Skip it and use invite links and admin-created accounts instead.</p>
				<label class="choice">
					<input type="checkbox" bind:checked={useSmtp} />
					<span><strong>Configure email now</strong></span>
				</label>
				{#if useSmtp}
					<Field label="SMTP host"><input class="input mono" bind:value={smtp.host} /></Field>
					<div class="two">
						<Field label="Port"><input class="input" type="number" bind:value={smtp.port} min="1" max="65535" /></Field>
						<Field label="Security">
							<select class="input" bind:value={smtp.security}>
								<option value="starttls">STARTTLS</option>
								<option value="tls">TLS</option>
								<option value="none">None</option>
							</select>
						</Field>
					</div>
					<Field label="Username"><input class="input" bind:value={smtp.username} autocomplete="off" /></Field>
					<Field label="Password" hint="Stored encrypted."><input class="input" type="password" bind:value={smtp.password} autocomplete="new-password" /></Field>
					<Field label="From address" error={errorField === 'smtp' ? error : ''}><input class="input" type="email" bind:value={smtp.from} /></Field>
				{/if}
			{:else if step === 'ip'}
				<p class="lead">Your public IP is confirmed by several independent sources and accepted when they agree. The defaults are fine; add your own to avoid third parties.</p>
				<Field label="HTTPS echo endpoints (one per line)" error={errorField === 'ipSources' ? error : ''}>
					<textarea class="input" rows="4" bind:value={https}></textarea>
				</Field>
				<Field label="STUN servers (host:port, one per line)" hint="Optional. Needs outbound UDP.">
					<textarea class="input" rows="3" bind:value={stun}></textarea>
				</Field>
			{:else if step === 'updates'}
				<p class="lead">Allow KronDNS to check GitHub for new releases? Without it, the update button stays disabled. Only the version number is requested.</p>
				<label class="choice">
					<input type="checkbox" bind:checked={updateCheck} />
					<span><strong>Check for updates</strong></span>
				</label>
			{:else}
				<dl>
					<dt>Admin</dt><dd>{displayName || username} ({username}){email ? ` · ${email}` : ''}</dd>
					<dt>Profile picture</dt><dd>{gravatar ? 'Gravatar (via server)' : 'Initials'}</dd>
					<dt>Instance</dt><dd>{instanceName} · <span class="mono">{publicUrl}</span></dd>
					<dt>Signup</dt><dd>{signupMode === 'invite' ? 'Invite-only' : 'Closed'}</dd>
					<dt>Email</dt><dd>{useSmtp ? smtp.host : 'Not configured'}</dd>
					<dt>IP detection</dt><dd>{lines(https).length} HTTPS · {lines(stun).length} STUN</dd>
					<dt>Update check</dt><dd>{updateCheck ? 'On' : 'Off'}</dd>
				</dl>
				{#if error}<p class="err" role="alert">{error}</p>{/if}
			{/if}

			{#if busy && step === 'review'}
				<Loader text="Setting up…" />
			{:else}
				<div class="nav">
					{#if idx > 1}<Button type="button" variant="secondary" onclick={() => go(steps[idx - 1])}>Back</Button>{/if}
					<Button type="submit" disabled={busy}>
						{step === 'review' ? 'Finish setup' : step === 'code' ? 'Verify code' : step === 'smtp' && !useSmtp ? 'Skip' : 'Next'}
					</Button>
				</div>
			{/if}
		</form>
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
		width: min(100%, 32rem);
		display: grid;
		gap: 1rem;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 0.9rem;
	}
	h1 {
		margin: 0;
		font-size: 1.4rem;
	}
	.eyebrow {
		margin: 0;
		color: var(--muted);
		font-size: 0.8rem;
	}
	.bar {
		height: 0.5rem;
		border-radius: 1rem;
		background: var(--bg);
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--primary);
		border-radius: 1rem;
		transition: width 200ms ease;
	}
	form {
		display: grid;
		gap: 1rem;
	}
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.code {
		font-size: 1.4rem;
		letter-spacing: 0.15em;
		text-transform: uppercase;
		text-align: center;
	}
	.choice {
		display: flex;
		gap: 0.75rem;
		align-items: flex-start;
		padding: 0.8rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
		cursor: pointer;
	}
	.choice.off {
		opacity: 0.6;
		cursor: not-allowed;
	}
	.choice small {
		color: var(--muted);
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
	}
	dl {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: 0.4rem 1rem;
		margin: 0;
	}
	dt {
		color: var(--muted);
	}
	dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.nav {
		display: flex;
		gap: 0.75rem;
		justify-content: flex-end;
		padding-bottom: 4px;
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
