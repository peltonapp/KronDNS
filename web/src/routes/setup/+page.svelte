<script lang="ts">
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto, invalidateAll } from '$app/navigation';
	import { fly } from 'svelte/transition';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Field from '#lib/Field.svelte';
	import Loader from '#lib/Loader.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import GravatarPreview from '#lib/GravatarPreview.svelte';
	import { cleanUsername, formatSetupCode } from '#lib/format';
	import Logo from '#lib/Logo.svelte';
	import FluidField from '#lib/FluidField.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import Select from '#lib/Select.svelte';

	let { data } = $props();

	type StepId =
		| 'code' | 'username' | 'displayName' | 'email' | 'password' | 'avatar'
		| 'instanceName' | 'publicUrl' | 'smtp' | 'smtpServer' | 'smtpAuth' | 'smtpFrom'
		| 'https' | 'stun' | 'updates' | 'backups' | 'review';

	const titles: Record<StepId, string> = {
		code: 'Enter your setup code',
		username: 'Pick a username',
		displayName: 'What should we call you?',
		email: 'Your email',
		password: 'Choose a password',
		avatar: 'Gravatar',
		instanceName: 'Name this instance',
		publicUrl: 'Public URL',
		smtp: 'Send email?',
		smtpServer: 'Mail server',
		smtpAuth: 'Mail login',
		smtpFrom: 'Sender address',
		https: 'IP echo endpoints',
		stun: 'STUN servers',
		updates: 'Update checks',
		backups: 'Backups',
		review: 'All set?'
	};
	// Which step owns which server-side field error.
	const fieldStep: Record<string, StepId> = {
		username: 'username', email: 'email', displayName: 'displayName', password: 'password',
		gravatar: 'avatar', instanceName: 'instanceName', publicUrl: 'publicUrl',
		smtp: 'smtpFrom', ipSources: 'https'
	};

	let email = $state('');
	let useSmtp = $state(false);

	// The path adapts: Gravatar only makes sense with an email, mail steps only with SMTP on.
	const steps = $derived.by(() => {
		const s: StepId[] = ['code', 'username', 'displayName', 'email', 'password'];
		if (email.trim()) s.push('avatar');
		s.push('instanceName', 'publicUrl', 'smtp');
		if (useSmtp) s.push('smtpServer', 'smtpAuth', 'smtpFrom');
		s.push('https', 'stun', 'updates', 'backups', 'review');
		return s;
	});

	let step = $state<StepId>('code');
	const idx = $derived(steps.indexOf(step));
	// The background is on for the whole wizard and fades out slowly on the final overview.
	const fluid = $derived(step === 'review' ? 0 : 1);
	let dir = $state(1);
	let error = $state('');
	let errorField = $state('');
	let busy = $state(false);

	let code = $state('');
	let username = $state('');
	let displayName = $state('');
	let password = $state('');
	let confirm = $state('');
	let gravatar = $state(false);
	let instanceName = $state('KronDNS');
	let publicUrl = $state(typeof location === 'undefined' ? '' : location.origin);
	let smtp = $state({ host: '', port: 587, security: 'starttls', username: '', password: '', from: '' });
	let stun = $state((data.defaults?.ipSources.stun ?? []).join('\n'));
	let https = $state((data.defaults?.ipSources.https ?? []).join('\n'));
	let updateCheck = $state(false);
	let backups = $state(true);

	const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
	const dur = reduced ? 0 : 260;

	const lines = (s: string) => s.split('\n').map((l) => l.trim()).filter(Boolean);

	function fail(msg: string, field = '') {
		error = msg;
		errorField = field;
		return false;
	}
	function go(to: StepId, d: number) {
		error = '';
		errorField = '';
		dir = d;
		step = to;
	}
	const focusFirst = (node: HTMLElement) => {
		node.querySelector<HTMLElement>('input:not([disabled]), textarea, select')?.focus({ preventScroll: true });
	};

	// Cheap client checks for quick feedback; the server is the source of truth.
	function localCheck(): boolean {
		switch (step) {
			case 'username':
				return /^[a-z0-9_]{3,32}$/.test(username) || fail('3-32 characters: a-z, 0-9 and _ only', 'username');
			case 'email':
				return !email || /^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email) || fail('Enter a valid email address', 'email');
			case 'password':
				if (password.length < 10) return fail('Use at least 10 characters', 'password');
				return password === confirm || fail('Passwords do not match', 'confirm');
			case 'instanceName':
				return !!instanceName.trim() || fail('Give the instance a name', 'instanceName');
			case 'publicUrl':
				try {
					const u = new URL(publicUrl);
					if (u.protocol === 'http:' || u.protocol === 'https:') return true;
				} catch {}
				return fail('Enter a full URL, e.g. https://dns.example.com', 'publicUrl');
			case 'smtpServer':
				return !!smtp.host.trim() || fail('Enter the mail server host', 'smtpServer');
			case 'smtpFrom':
				return /^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(smtp.from) || fail('Enter a valid sender address', 'smtp');
			case 'https':
				return lines(https).length > 0 || fail('Keep at least one HTTPS echo endpoint', 'ipSources');
		}
		return true;
	}

	async function verify() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/verify', { body: { code } });
			go('username', 1);
		} catch (e) {
			fail(e instanceof ApiError ? e.message : 'Could not reach the server');
		} finally {
			busy = false;
		}
	}

	function next() {
		if (step === 'code') return verify();
		if (!localCheck()) return;
		if (step === 'email' && !email.trim()) gravatar = false;
		go(steps[idx + 1], 1);
	}
	const back = () => go(steps[idx - 1], -1);

	async function finish() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/complete', {
				body: {
					username, email: email.trim(), displayName, password, gravatar: gravatar && !!email.trim(),
					instanceName, publicUrl, updateCheck, backups,
					smtp: useSmtp ? { ...smtp, port: Number(smtp.port) } : null,
					ipSources: { stun: lines(stun), https: lines(https) }
				}
			});
			await invalidateAll();
			await goto('/');
		} catch (e) {
			if (e instanceof ApiError) {
				const target = e.field && fieldStep[e.field];
				if (target && steps.includes(target)) {
					go(target, -1);
					fail(e.message, e.field);
				} else fail(e.message);
			} else fail('Could not reach the server');
		} finally {
			busy = false;
		}
	}

	const err = (...fields: string[]) => (fields.includes(errorField) ? error : '');
</script>

<FluidField level={fluid} fadeSeconds={2.6} />

<main>
	<Card>
		<div class="shellcard">
			<div class="head">
				<Logo size={40} />
				<span class="eyebrow">Step {idx + 1} of {steps.length}</span>
			</div>
			<div class="bar" aria-hidden="true"><span style="width: {((idx + 1) / steps.length) * 100}%"></span></div>

			<form
				onsubmit={(e) => {
					e.preventDefault();
					if (step === 'review') finish();
					else next();
				}}
				onkeydown={(e) => {
					// Enter adds a line in the multi-line steps; Ctrl/Cmd+Enter continues.
					if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) e.currentTarget.requestSubmit();
				}}
			>
				<!-- Every step lives in the same grid cell, so the card never changes size
				     and the outgoing and incoming steps overlap while they slide. -->
				<div class="stage">
					{#key step}
						<div
							class="slide"
							use:focusFirst
							in:fly={{ x: dir * 56, duration: dur }}
							out:fly={{ x: dir * -56, duration: dur }}
						>
							<h1>{titles[step]}</h1>

							{#if step === 'code'}
								<p class="lead">
									Enter the code printed by the install script, or find it with
									<code>docker compose logs krondns | grep "SETUP CODE"</code>.
								</p>
								<Field label="Setup code" error={err('')}>
									<input class="input mono code" value={code} oninput={(e) => { code = formatSetupCode(e.currentTarget.value); e.currentTarget.value = code; }} placeholder="XXXX-XXXX" maxlength="9" autocomplete="off" autocapitalize="characters" spellcheck="false" />
								</Field>
							{:else if step === 'username'}
								<p class="lead">You'll use this to sign in. Lowercase letters, digits and underscores only.</p>
								<Field label="Username" error={err('username')}>
									<input class="input mono" value={username} oninput={(e) => { username = cleanUsername(e.currentTarget.value); e.currentTarget.value = username; }} maxlength="32" autocomplete="username" autocapitalize="none" spellcheck="false" />
								</Field>
							{:else if step === 'displayName'}
								<p class="lead">Shown in the interface. Optional, we'll use your username otherwise.</p>
								<Field label="Display name" error={err('displayName')}>
									<input class="input" bind:value={displayName} placeholder={username} />
								</Field>
							{:else if step === 'email'}
								<p class="lead">Optional. Used for password reset and, if you choose, your Gravatar.</p>
								<Field label="Email" error={err('email')}>
									<input class="input" type="email" bind:value={email} autocomplete="email" />
								</Field>
							{:else if step === 'password'}
								<Field label="Password" error={err('password')}>
									<PasswordInput bind:value={password} autocomplete="new-password" showLength />
								</Field>
								<Field label="Confirm password" error={err('confirm')}>
									<PasswordInput bind:value={confirm} autocomplete="new-password" />
								</Field>
								<PasswordMeter {password} userInputs={[username, email]} />
							{:else if step === 'avatar'}
								<p class="lead">
									KronDNS fetches your Gravatar on the server and caches it, so your browser never contacts Gravatar.
									They only see this server's IP and a hash of your email. You can change this in settings.
								</p>
								<Toggle bind:checked={gravatar} label="Gravatar" />
								{#if gravatar}<GravatarPreview {email} name={displayName || username} />{/if}
							{:else if step === 'instanceName'}
								<p class="lead">Shown in the interface and in emails.</p>
								<Field label="Instance name" error={err('instanceName')}>
									<input class="input" bind:value={instanceName} />
								</Field>
							{:else if step === 'publicUrl'}
								<p class="lead">Where people reach this instance. Used for invite links and the update URLs shown to clients.</p>
								<Field label="Public URL" error={err('publicUrl')}>
									<input class="input mono" bind:value={publicUrl} />
								</Field>
							{:else if step === 'smtp'}
								<p class="lead">Needed to email invites and password resets. Skip it and use invite links and admin-created accounts instead.</p>
								<Toggle bind:checked={useSmtp} label="Email" onText="Set up now" offText="Skip" />
							{:else if step === 'smtpServer'}
								<Field label="SMTP host" error={err('smtpServer')}>
									<input class="input mono" bind:value={smtp.host} />
								</Field>
								<div class="two">
									<Field label="Port"><input class="input" type="number" bind:value={smtp.port} min="1" max="65535" /></Field>
									<Field label="Security">
										<Select bind:value={smtp.security} label="Security" options={[
											{ value: 'starttls', label: 'STARTTLS' },
											{ value: 'tls', label: 'TLS' },
											{ value: 'none', label: 'None' }
										]} />
									</Field>
								</div>
							{:else if step === 'smtpAuth'}
								<p class="lead">Leave empty if the server needs no login. The password is stored encrypted.</p>
								<Field label="Username"><input class="input" bind:value={smtp.username} autocomplete="off" /></Field>
								<Field label="Password"><PasswordInput bind:value={smtp.password} autocomplete="new-password" /></Field>
							{:else if step === 'smtpFrom'}
								<Field label="From address" error={err('smtp')}>
									<input class="input" type="email" bind:value={smtp.from} />
								</Field>
							{:else if step === 'https'}
								<p class="lead">An echo endpoint is a web service that replies with the IP address it sees you connecting from. KronDNS asks several and only trusts an address when at least two agree. They learn only this server's public IP. The defaults are fine. One URL per line.</p>
								<Field label="HTTPS endpoints" error={err('ipSources')}>
									<textarea class="input" rows="4" bind:value={https}></textarea>
								</Field>
							{:else if step === 'stun'}
								<p class="lead">STUN is a small UDP protocol, originally for video calls, where a public server tells you the address your traffic comes from. It is a second, independent opinion and needs outbound UDP, so leave it empty if unsure. host:port, one per line.</p>
								<Field label="STUN servers">
									<textarea class="input" rows="4" bind:value={stun}></textarea>
								</Field>
							{:else if step === 'updates'}
								<p class="lead">Let KronDNS check GitHub for new releases once a day? Only the version number is requested. You can always check by hand under Settings, About.</p>
								<Toggle bind:checked={updateCheck} label="Update checks" />
							{:else if step === 'backups'}
								<p class="lead">
									Back up KronDNS every night at 03:00 (server time) and keep the last 14? A backup holds your users, hosts, tokens and settings.
									Provider credentials in it are encrypted with your <code>KRONDNS_SECRET_KEY</code>, which is <strong>not</strong> in the backup, so store that key somewhere safe too.
								</p>
								<Toggle bind:checked={backups} label="Daily backups" />
							{:else if busy}
								<Loader text="Setting up…" />
							{:else}
								<dl>
									<dt>Admin</dt><dd>{displayName || username}{email ? ` · ${email}` : ''}</dd>
									<dt>Gravatar</dt><dd>{gravatar ? 'Enabled' : 'Disabled'}</dd>
									<dt>Instance</dt><dd>{instanceName}</dd>
									<dt>URL</dt><dd class="mono">{publicUrl}</dd>
																		<dt>Email</dt><dd>{useSmtp ? smtp.host : 'Not set up'}</dd>
									<dt>IP sources</dt><dd>{lines(https).length} HTTPS · {lines(stun).length} STUN</dd>
									<dt>Update checks</dt><dd>{updateCheck ? 'Enabled' : 'Disabled'}</dd>
									<dt>Backups</dt><dd>{backups ? 'Daily at 03:00' : 'Off'}</dd>
								</dl>
								{#if error}<p class="err" role="alert">{error}</p>{/if}
							{/if}
						</div>
					{/key}
				</div>

				<div class="nav">
					{#if idx > 1}<Button type="button" variant="secondary" onclick={back} disabled={busy}>Back</Button>{/if}
					<Button type="submit" disabled={busy}>
						{step === 'review' ? 'Finish setup' : step === 'code' ? 'Verify code' : step === 'smtp' && !useSmtp ? 'Skip' : 'Next'}
					</Button>
				</div>
			</form>
		</div>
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
		overflow-x: hidden;
	}
	main :global(.card) {
		width: min(100%, 32rem);
	}
	/* Fixed height: the card is the same size on every step. */
	.shellcard {
		display: grid;
		grid-template-rows: auto auto 1fr;
		gap: 1rem;
		height: min(35rem, calc(100vh - 6rem));
		min-height: 26rem;
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.eyebrow {
		color: var(--muted);
		font-size: 0.85rem;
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
		transition: width 260ms ease;
	}
	form {
		display: grid;
		grid-template-rows: 1fr auto;
		gap: 1rem;
		min-height: 0;
	}
	.stage {
		display: grid;
		overflow: hidden;
		min-height: 0;
		/* room for focus rings: the scroll container (.slide) would otherwise clip them */
		margin: -8px;
		padding: 8px;
	}
	.slide {
		margin: -4px;
		padding: 4px;
		grid-area: 1 / 1;
		display: grid;
		align-content: start;
		gap: 1rem;
		min-width: 0;
		overflow-y: auto;
	}
	h1 {
		margin: 0;
		font-size: 1.5rem;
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
