<script lang="ts">
	// The body of one wizard step. The form lives in the page; this only edits it.
	import PasswordInput from '#lib/PasswordInput.svelte';
	import Field from '#lib/Field.svelte';
	import Loader from '#lib/Loader.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import GravatarPreview from '#lib/GravatarPreview.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import Select from '#lib/Select.svelte';
	import { cleanUsername, formatSetupCode } from '#lib/format';
	import { lines, type Form, type StepId } from './steps';

	let {
		step,
		f = $bindable(),
		err,
		busy,
		error
	}: {
		step: StepId;
		f: Form;
		/** The server's or the browser's complaint, when it belongs to one of these fields. */
		err: (...fields: string[]) => string;
		busy: boolean;
		error: string;
	} = $props();
</script>

	{#if step === 'code'}
		<p class="lead">
			Enter the code printed by the install script, or find it with
			<code>docker compose logs krondns | grep "SETUP CODE"</code>.
		</p>
		<Field label="Setup code" error={err('')}>
			<input class="input mono code" value={f.code} oninput={(e) => { f.code = formatSetupCode(e.currentTarget.value); e.currentTarget.value = f.code; }} placeholder="XXXX-XXXX" maxlength="9" autocomplete="off" autocapitalize="characters" spellcheck="false" />
		</Field>
	{:else if step === 'username'}
		<p class="lead">You'll use this to sign in. Lowercase letters, digits and underscores only.</p>
		<Field label="Username" error={err('username')}>
			<input class="input mono" value={f.username} oninput={(e) => { f.username = cleanUsername(e.currentTarget.value); e.currentTarget.value = f.username; }} maxlength="32" autocomplete="username" autocapitalize="none" spellcheck="false" />
		</Field>
	{:else if step === 'displayName'}
		<p class="lead">Shown in the interface. Optional, we'll use your username otherwise.</p>
		<Field label="Display name" error={err('displayName')}>
			<input class="input" bind:value={f.displayName} placeholder={f.username} />
		</Field>
	{:else if step === 'email'}
		<p class="lead">Optional. Used for password reset and, if you choose, your Gravatar.</p>
		<Field label="Email" error={err('email')}>
			<input class="input" type="email" bind:value={f.email} autocomplete="email" />
		</Field>
	{:else if step === 'password'}
		<Field label="Password" error={err('password')}>
			<PasswordInput bind:value={f.password} autocomplete="new-password" showLength />
		</Field>
		<Field label="Confirm password" error={err('confirm')}>
			<PasswordInput bind:value={f.confirm} autocomplete="new-password" />
		</Field>
		<PasswordMeter password={f.password} userInputs={[f.username, f.email]} />
	{:else if step === 'avatar'}
		<p class="lead">
			KronDNS fetches your Gravatar on the server and caches it, so your browser never contacts Gravatar.
			They only see this server's IP and a hash of your email. You can change this in settings.
		</p>
		<Toggle bind:checked={f.gravatar} label="Gravatar" />
		{#if f.gravatar}<GravatarPreview email={f.email} name={f.displayName || f.username} />{/if}
	{:else if step === 'instanceName'}
		<p class="lead">Shown in the interface and in emails.</p>
		<Field label="Instance name" error={err('instanceName')}>
			<input class="input" bind:value={f.instanceName} />
		</Field>
	{:else if step === 'publicUrl'}
		<p class="lead">Where people reach this instance. Used for invite links and the update URLs shown to clients.</p>
		<Field label="Public URL" error={err('publicUrl')}>
			<input class="input mono" bind:value={f.publicUrl} />
		</Field>
	{:else if step === 'smtp'}
		<p class="lead">Needed to email invites and password resets. Skip it and use invite links and admin-created accounts instead.</p>
		<Toggle bind:checked={f.useSmtp} label="Email" onText="Set up now" offText="Skip" />
	{:else if step === 'smtpServer'}
		<Field label="SMTP host" error={err('smtpServer')}>
			<input class="input mono" bind:value={f.smtp.host} />
		</Field>
		<div class="two">
			<Field label="Port"><input class="input" type="number" bind:value={f.smtp.port} min="1" max="65535" /></Field>
			<Field label="Security">
				<Select bind:value={f.smtp.security} label="Security" options={[
					{ value: 'starttls', label: 'STARTTLS' },
					{ value: 'tls', label: 'TLS' },
					{ value: 'none', label: 'None' }
				]} />
			</Field>
		</div>
	{:else if step === 'smtpAuth'}
		<p class="lead">Leave empty if the server needs no login. The password is stored encrypted.</p>
		<Field label="Username"><input class="input" bind:value={f.smtp.username} autocomplete="off" /></Field>
		<Field label="Password"><PasswordInput bind:value={f.smtp.password} autocomplete="new-password" /></Field>
	{:else if step === 'smtpFrom'}
		<Field label="From address" error={err('smtp')}>
			<input class="input" type="email" bind:value={f.smtp.from} />
		</Field>
	{:else if step === 'https'}
		<p class="lead">An echo endpoint is a web service that replies with the IP address it sees you connecting from. KronDNS asks several and only trusts an address when at least two agree. They learn only this server's public IP. The defaults are fine. One URL per line.</p>
		<Field label="HTTPS endpoints" error={err('ipSources')}>
			<textarea class="input" rows="4" bind:value={f.https}></textarea>
		</Field>
	{:else if step === 'stun'}
		<p class="lead">STUN is a small UDP protocol, originally for video calls, where a public server tells you the address your traffic comes from. It is a second, independent opinion and needs outbound UDP, so leave it empty if unsure. host:port, one per line.</p>
		<Field label="STUN servers">
			<textarea class="input" rows="4" bind:value={f.stun}></textarea>
		</Field>
	{:else if step === 'updates'}
		<p class="lead">Let KronDNS check GitHub for new releases once a day? Only the version number is requested. You can always check by hand under Settings, About.</p>
		<Toggle bind:checked={f.updateCheck} label="Update checks" />
	{:else if step === 'backups'}
		<p class="lead">
			Back up KronDNS every night at 03:00 (server time) and keep the last 14? A backup holds your users, hosts, tokens and settings.
			Provider credentials in it are encrypted with your <code>KRONDNS_SECRET_KEY</code>, which is <strong>not</strong> in the backup, so store that key somewhere safe too.
		</p>
		<Toggle bind:checked={f.backups} label="Daily backups" />
	{:else if busy}
		<Loader text="Setting up…" />
	{:else}
		<dl>
			<dt>Admin</dt><dd>{f.displayName || f.username}{f.email ? ` · ${f.email}` : ''}</dd>
			<dt>Gravatar</dt><dd>{f.gravatar ? 'Enabled' : 'Disabled'}</dd>
			<dt>Instance</dt><dd>{f.instanceName}</dd>
			<dt>URL</dt><dd class="mono">{f.publicUrl}</dd>
					<dt>Email</dt><dd>{f.useSmtp ? f.smtp.host : 'Not set up'}</dd>
			<dt>IP sources</dt><dd>{lines(f.https).length} HTTPS · {lines(f.stun).length} STUN</dd>
			<dt>Update checks</dt><dd>{f.updateCheck ? 'Enabled' : 'Disabled'}</dd>
			<dt>Backups</dt><dd>{f.backups ? 'Daily at 03:00' : 'Off'}</dd>
		</dl>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
	{/if}

<style>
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
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
