<script lang="ts">
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Select from '#lib/Select.svelte';

	let { userEmail = '' }: { userEmail?: string } = $props();

	interface Cfg { configured: boolean; host?: string; port?: number; security?: string; username?: string; from?: string; hasPassword?: boolean }
	let cfg = $state<Cfg | null>(null);
	let f = $state({ host: '', port: 587, security: 'starttls', username: '', password: '', from: '' });
	let err = $state<{ field?: string; msg: string } | null>(null);
	let msg = $state('');
	let to = $state(userEmail);
	let testMsg = $state<{ ok: boolean; text: string } | null>(null);
	let testing = $state(false);

	async function load() {
		cfg = await api<Cfg>('/api/settings/email');
		if (cfg.configured) f = { host: cfg.host ?? '', port: cfg.port ?? 587, security: cfg.security ?? 'starttls', username: cfg.username ?? '', password: '', from: cfg.from ?? '' };
	}
	$effect(() => {
		load();
	});

	async function save(e: Event) {
		e.preventDefault();
		err = null;
		msg = '';
		try {
			await api('/api/settings/email', { method: 'PUT', body: { ...f, port: Number(f.port) } });
			f.password = '';
			msg = 'Saved';
			await load();
		} catch (x) {
			err = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}
	async function remove() {
		if (!(await confirmDialog({ title: 'Turn email off?', message: 'Invites can no longer be emailed. The saved mail password is erased.', confirmLabel: 'Turn off', danger: true }))) return;
		await api('/api/settings/email', { method: 'DELETE' });
		f = { host: '', port: 587, security: 'starttls', username: '', password: '', from: '' };
		await load();
	}
	async function test() {
		testing = true;
		testMsg = null;
		try {
			await api('/api/settings/email/test', { body: { to } });
			testMsg = { ok: true, text: `Sent to ${to}. Check the inbox (and spam).` };
		} catch (x) {
			testMsg = { ok: false, text: x instanceof ApiError ? x.message : 'Could not reach the server' };
		} finally {
			testing = false;
		}
	}
</script>

<form onsubmit={save}>
	<section>
		<div class="about">
			<h2>Mail server</h2>
			<p>Used to email invites. Common setups: port 587 with STARTTLS, or port 465 with TLS. "None" sends in plain text, so only use it on a trusted network.</p>
		</div>
		<div class="controls">
			<Field label="SMTP host" error={err?.field === 'host' ? err.msg : ''}>
				<input class="input mono" bind:value={f.host} placeholder="smtp.example.com" required />
			</Field>
			<div class="two">
				<Field label="Port" error={err?.field === 'port' ? err.msg : ''}>
					<input class="input" type="number" min="1" max="65535" bind:value={f.port} />
				</Field>
				<Field label="Security" error={err?.field === 'security' ? err.msg : ''}>
					<Select bind:value={f.security} label="Security" options={[
						{ value: 'starttls', label: 'STARTTLS' },
						{ value: 'tls', label: 'TLS' },
						{ value: 'none', label: 'None' }
					]} />
				</Field>
			</div>
			<Field label="Username" hint="Leave empty if the server needs no login.">
				<input class="input" bind:value={f.username} autocomplete="off" />
			</Field>
			<Field label="Password" hint={cfg?.hasPassword ? 'A password is saved. Leave empty to keep it.' : 'Stored encrypted.'}>
				<PasswordInput bind:value={f.password} autocomplete="new-password" placeholder={cfg?.hasPassword ? '••••••••' : ''} />
			</Field>
			<Field label="From address" error={err?.field === 'from' ? err.msg : ''}>
				<input class="input" type="email" bind:value={f.from} placeholder="krondns@example.com" required />
			</Field>
			{#if err && !err.field}<p class="err" role="alert">{err.msg}</p>{/if}
			<div class="row">
				<Button type="submit">Save email settings</Button>
				{#if cfg?.configured}<Button type="button" variant="secondary" onclick={remove}>Turn email off</Button>{/if}
				{#if msg}<span class="ok" role="status">{msg}</span>{/if}
			</div>
		</div>
	</section>
</form>


	{#if cfg?.configured}
		<section>
			<div class="about">
				<h2>Send a test</h2>
				<p>Sends one message through the saved settings so you know invites will arrive.</p>
			</div>
			<div class="controls">
				<Field label="Send to">
					<input class="input" type="email" bind:value={to} />
				</Field>
				<div class="row">
					<Button type="button" onclick={test} disabled={testing || !to}>{testing ? 'Sending…' : 'Send test email'}</Button>
				</div>
				{#if testMsg}<p class={testMsg.ok ? 'ok' : 'err'} role="status">{testMsg.text}</p>{/if}
			</div>
		</section>
	{/if}


<style>
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
	}
</style>
