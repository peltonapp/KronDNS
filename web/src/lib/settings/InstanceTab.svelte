<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Status from '#lib/Status.svelte';
	import Select from '#lib/Select.svelte';

	// --- instance (admin) ------------------------------------------------
	let inst = $state({ name: '', publicUrl: '', updateCheck: false });
	let instMsg = $state('');
	let instErr = $state<{ field?: string; msg: string } | null>(null);
	let instLoaded = $state(false);

	$effect(() => {
		if (instLoaded) return;
		api<typeof inst>('/api/settings/instance').then((v) => {
			inst = v;
			instLoaded = true;
		});
	});

	async function saveInstance(e: Event) {
		e.preventDefault();
		instMsg = '';
		instErr = null;
		try {
			inst = await api('/api/settings/instance', { method: 'PUT', body: inst });
			instMsg = 'Saved';
		} catch (err) {
			instErr = err instanceof ApiError ? { field: err.field, msg: err.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- sign-in protection ----------------------------------------------
	const CAPTCHA = [
		{ value: 'off', label: 'Off' },
		{ value: 'suspicious', label: 'After failed attempts' },
		{ value: 'always', label: 'Every sign-in' }
	];
	let captcha = $state('off');
	let captchaMsg = $state('');
	$effect(() => {
		api<{ captcha: string }>('/api/settings/signin').then((r) => (captcha = r.captcha));
	});
	async function saveCaptcha(v: string | number) {
		captchaMsg = '';
		try {
			await api('/api/settings/signin', { method: 'PUT', body: { captcha: String(v) } });
			captchaMsg = 'Saved';
		} catch (x) {
			captchaMsg = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}

	// --- how requests arrive ---------------------------------------------
	interface Conn { seenAs: string; peer: string; forwarded: boolean; trusted: boolean }
	let conn = $state<Conn | null>(null);
	$effect(() => {
		api<Conn>('/api/settings/connection').then((r) => (conn = r), () => {});
	});
	const proxyHint = $derived(
		!conn ? '' : conn.seenAs !== conn.peer ? 'Working: the real client address is read from the proxy.'
		: conn.forwarded ? `The request carries forwarding headers, but ${conn.peer} is not a trusted proxy. Set KRONDNS_TRUSTED_PROXIES to include it.`
		: 'No forwarding headers seen. Without a reverse proxy this is right; behind one, make it send X-Forwarded-For.'
	);

	// --- audit log retention ---------------------------------------------
	const KEEP = [
		{ value: '30', label: '30 days' },
		{ value: '90', label: '90 days' },
		{ value: '180', label: '6 months' },
		{ value: '365', label: '1 year' },
		{ value: '730', label: '2 years' },
		{ value: '1825', label: '5 years' },
		{ value: '0', label: 'Forever' }
	];
	let keep = $state('365');
	let keepMsg = $state('');
	$effect(() => {
		api<{ keepDays: number }>('/api/settings/audit').then((r) => (keep = String(r.keepDays)));
	});
	async function saveKeep(v: string | number) {
		keepMsg = '';
		try {
			await api('/api/settings/audit', { method: 'PUT', body: { keepDays: Number(v) } });
			keepMsg = Number(v) === 0 ? 'Saved. Entries are kept forever.' : 'Saved. Older entries are removed daily.';
		} catch (x) {
			keepMsg = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
</script>

<form onsubmit={saveInstance}>
		<section>
			<div class="about">
				<h2>General</h2>
				<p>Shown in the interface and used for invite links and client URLs.</p>
			</div>
			<div class="controls">
				<Field label="Instance name" error={instErr?.field === 'name' ? instErr.msg : ''}>
					<input class="input" bind:value={inst.name} />
				</Field>
				<Field label="Public URL" error={instErr?.field === 'publicUrl' ? instErr.msg : ''}>
					<input class="input mono" bind:value={inst.publicUrl} />
				</Field>
				<div class="row">
					<Button type="submit">Save instance</Button>
					<Status text={instMsg} />
				</div>
			</div>
		</section>
	</form>

<section>
	<div class="about">
		<h2>Audit log</h2>
		<p>How long the record of who did what is kept. The log itself is under Audit log in the menu.</p>
	</div>
	<div class="controls">
		<Field label="Keep entries for">
			<Select bind:value={keep} label="Keep entries for" options={KEEP} compact onselect={saveKeep} />
		</Field>
		<Status text={keepMsg} />
	</div>
</section>

<section>
	<div class="about">
		<h2>Sign-in protection</h2>
		<p>
			Failed sign-ins are always limited per address and per account, and an account that is being guessed at is slowed down,
			never locked. The check below is optional: the browser solves a small puzzle (about a second of work) before the password
			is tried. It costs a script a little for every guess; it does not tell humans from bots.
		</p>
	</div>
	<div class="controls">
		<Field label="Ask for the check">
			<Select bind:value={captcha} label="Ask for the check" options={CAPTCHA} compact onselect={saveCaptcha} />
		</Field>
		<Status text={captchaMsg} />
	</div>
</section>

<section>
	<div class="about">
		<h2>Behind a reverse proxy</h2>
		<p>
			Sessions, the audit log and the limits above use the client's address. Behind nginx, Caddy or Traefik that is only known
			if the proxy forwards it and KronDNS trusts the proxy (<code>KRONDNS_TRUSTED_PROXIES</code>).
		</p>
	</div>
	<div class="controls">
		{#if conn}
			<p class="conn">
				This page reached KronDNS from <code>{conn.peer}</code> and is counted as <code>{conn.seenAs}</code>.
			</p>
			<p class="conn">{proxyHint}</p>
		{/if}
	</div>
</section>
