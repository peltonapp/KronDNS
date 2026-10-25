<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { confirmDialog } from '$lib/dialog.svelte';
	import Badge from '$lib/Badge.svelte';
	import IconDevices from '@tabler/icons-svelte/icons/device-desktop';
	import { api, ApiError, type User } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Field from '$lib/Field.svelte';
	import GravatarPreview from '$lib/GravatarPreview.svelte';
	import Modal from '$lib/Modal.svelte';
	import Toggle from '$lib/Toggle.svelte';
	import { fade } from 'svelte/transition';

	let { data } = $props();
	const user = $derived(data.user as User);

	// --- tabs ------------------------------------------------------------
	type Tab = 'profile' | 'security' | 'instance';
	const tabs = $derived<{ id: Tab; label: string }[]>([
		{ id: 'profile', label: 'Profile' },
		{ id: 'security', label: 'Security' },
		...(user.role === 'admin' ? [{ id: 'instance' as Tab, label: 'Instance' }] : [])
	]);
	const fromHash = () => {
		const h = (typeof location === 'undefined' ? '' : location.hash.slice(1)) as Tab;
		return ['profile', 'security', 'instance'].includes(h) ? h : 'profile';
	};
	let tab = $state<Tab>(fromHash());
	function select(t: Tab) {
		tab = t;
		history.replaceState(null, '', `#${t}`);
	}
	function onTabKey(e: KeyboardEvent) {
		const i = tabs.findIndex((t) => t.id === tab);
		const n = e.key === 'ArrowRight' ? i + 1 : e.key === 'ArrowLeft' ? i - 1 : null;
		if (n === null) return;
		e.preventDefault();
		select(tabs[(n + tabs.length) % tabs.length].id);
		(e.currentTarget as HTMLElement).querySelector<HTMLElement>('[aria-selected=true]')?.focus();
	}
	const dur = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 150;

	// --- profile ---------------------------------------------------------
	let displayName = $state('');
	let email = $state('');
	let gravatar = $state(false);
	let profileMsg = $state('');
	let profileErr = $state<{ field?: string; msg: string } | null>(null);

	$effect(() => {
		displayName = user.displayName;
		email = user.email ?? '';
		gravatar = user.avatarSource === 'gravatar';
	});

	async function saveProfile(e: Event) {
		e.preventDefault();
		profileMsg = '';
		profileErr = null;
		try {
			await api('/api/profile', { method: 'PATCH', body: { displayName, email, gravatar: gravatar && !!email } });
			await invalidateAll();
			profileMsg = 'Saved';
		} catch (err) {
			profileErr = err instanceof ApiError ? { field: err.field, msg: err.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- password --------------------------------------------------------
	let current = $state('');
	let next = $state('');
	let confirm = $state('');
	let pwMsg = $state('');
	let pwOpen = $state(false);
	let pwErr = $state<{ field?: string; msg: string } | null>(null);

	async function changePassword(e: Event) {
		e.preventDefault();
		pwMsg = '';
		pwErr = null;
		if (next !== confirm) {
			pwErr = { field: 'confirm', msg: 'Passwords do not match' };
			return;
		}
		try {
			await api('/api/profile/password', { body: { current, new: next } });
			current = next = confirm = '';
			pwOpen = false;
			pwMsg = 'Password changed. Other devices were signed out.';
		} catch (err) {
			pwErr = err instanceof ApiError ? { field: err.field, msg: err.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- sessions --------------------------------------------------------
	interface Sess { id: string; userAgent: string; ip: string; createdAt: string; lastSeenAt: string; current: boolean }
	let sessions = $state<Sess[]>([]);
	let sessErr = $state('');

	async function loadSessions() {
		try {
			sessions = await api<Sess[]>('/api/sessions');
			sessErr = '';
		} catch (e) {
			sessErr = e instanceof ApiError ? e.message : 'Could not load sessions';
		}
	}
	$effect(() => {
		if (tab === 'security') loadSessions();
	});

	// A readable label from the user agent, without pulling in a parser library.
	function device(ua: string): string {
		const os = /Windows/.test(ua) ? 'Windows' : /Android/.test(ua) ? 'Android' : /iPhone|iPad/.test(ua) ? 'iOS' : /Mac OS/.test(ua) ? 'macOS' : /Linux/.test(ua) ? 'Linux' : 'Unknown OS';
		const br = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : ua ? 'Browser' : 'Unknown browser';
		return `${br} on ${os}`;
	}
	function ago(iso: string): string {
		const sec = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
		if (sec < 90) return 'just now';
		if (sec < 3600) return `${Math.round(sec / 60)} min ago`;
		if (sec < 86400) return `${Math.round(sec / 3600)} h ago`;
		return `${Math.round(sec / 86400)} d ago`;
	}

	async function revokeSession(x: Sess) {
		const ok = await confirmDialog({
			title: x.current ? 'Sign out of this device?' : 'Sign out that device?',
			message: x.current ? 'You will need to sign in again.' : `${device(x.userAgent)} (${x.ip}) will be signed out immediately.`,
			confirmLabel: 'Sign out', danger: true
		});
		if (!ok) return;
		await api(`/api/sessions/${x.id}`, { method: 'DELETE' });
		if (x.current) {
			await invalidateAll();
			await goto('/login');
		} else await loadSessions();
	}
	async function revokeOthers() {
		if (!(await confirmDialog({ title: 'Sign out all other devices?', message: 'This device stays signed in.', confirmLabel: 'Sign out others', danger: true }))) return;
		await api('/api/sessions/revoke-others', { method: 'POST' });
		await loadSessions();
	}
	async function revokeAll() {
		if (!(await confirmDialog({ title: 'Sign out everywhere?', message: 'Every device, including this one, is signed out.', confirmLabel: 'Sign out everywhere', danger: true }))) return;
		await api('/api/sessions/revoke-all', { method: 'POST' });
		await invalidateAll();
		await goto('/login');
	}

	// --- instance (admin) ------------------------------------------------
	let inst = $state({ name: '', publicUrl: '', updateCheck: false });
	let instMsg = $state('');
	let instErr = $state<{ field?: string; msg: string } | null>(null);
	let instLoaded = $state(false);

	$effect(() => {
		if (user.role !== 'admin' || instLoaded) return;
		api<typeof inst>('/api/settings/instance').then((v) => {
			inst = v;
			instLoaded = true;
		});
	});

	// --- IP detection sources (admin) ------------------------------------
	let https = $state('');
	let stun = $state('');
	let defaults = $state<{ stun: string[]; https: string[] }>({ stun: [], https: [] });
	let ipMsg = $state('');
	let ipErr = $state('');
	const lines = (v: string) => v.split('\n').map((l) => l.trim()).filter(Boolean);

	$effect(() => {
		if (user.role !== 'admin' || tab !== 'instance') return;
		api<{ stun: string[]; https: string[]; defaults: { stun: string[]; https: string[] } }>('/api/settings/ip-sources').then((r) => {
			https = r.https.join('\n');
			stun = r.stun.join('\n');
			defaults = r.defaults;
		});
	});

	async function saveIpSources(e: Event) {
		e.preventDefault();
		ipMsg = ipErr = '';
		try {
			await api('/api/settings/ip-sources', { method: 'PUT', body: { https: lines(https), stun: lines(stun) } });
			ipMsg = 'Saved. Used from the next detection cycle.';
		} catch (x) {
			ipErr = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
	function resetIpSources() {
		https = defaults.https.join('\n');
		stun = defaults.stun.join('\n');
	}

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
</script>

<h1>Settings</h1>

<div class="tabs" role="tablist" aria-label="Settings sections" tabindex="-1" onkeydown={onTabKey}>
	{#each tabs as t}
		<button
			role="tab"
			id="tab-{t.id}"
			aria-selected={tab === t.id}
			aria-controls="panel-{t.id}"
			tabindex={tab === t.id ? 0 : -1}
			onclick={() => select(t.id)}>{t.label}</button
		>
	{/each}
</div>

{#key tab}
	<div class="panel" role="tabpanel" id="panel-{tab}" aria-labelledby="tab-{tab}" in:fade={{ duration: dur }}>
		{#if tab === 'profile'}
			<form onsubmit={saveProfile}>
				<section>
					<div class="about">
						<h2>Identity</h2>
						<p>How you appear in KronDNS and where we can reach you.</p>
					</div>
					<div class="controls">
						<Field label="Display name" error={profileErr?.field === 'displayName' ? profileErr.msg : ''}>
							<input class="input" bind:value={displayName} />
						</Field>
						<Field label="Email (optional)" error={profileErr?.field === 'email' ? profileErr.msg : ''} hint="Used for password reset.">
							<input class="input" type="email" bind:value={email} />
						</Field>
					</div>
				</section>
				<section>
					<div class="about">
						<h2>Profile picture</h2>
						<p>Without Gravatar you get a generated initials avatar.</p>
					</div>
					<div class="controls">
						<Toggle
							bind:checked={gravatar}
							label="Gravatar"
							description="Fetched and cached by this server. Gravatar sees the server's IP and a hash of your email, never your browser.{email ? '' : ' Add an email address first.'}"
							disabled={!email}
						/>
						{#if gravatar && email}<GravatarPreview {email} name={displayName} />{/if}
						{#if profileErr && (!profileErr.field || profileErr.field === 'gravatar')}<p class="err" role="alert">{profileErr.msg}</p>{/if}
					</div>
				</section>
				<div class="actions">
					<Button type="submit">Save profile</Button>
					{#if profileMsg}<span class="ok" role="status">{profileMsg}</span>{/if}
				</div>
			</form>
		{:else if tab === 'security'}
			<section>
				<div class="about">
					<h2>Password</h2>
					<p>Changing it signs out all your other devices.</p>
				</div>
				<div class="controls">
					<div class="row">
						<Button type="button" onclick={() => { pwOpen = true; pwErr = null; }}>Change password</Button>
						{#if pwMsg}<span class="ok" role="status">{pwMsg}</span>{/if}
					</div>
				</div>
			</section>
			<section>
				<div class="about">
					<h2>Sessions</h2>
					<p>Devices that are signed in to your account. Sign out any you don't recognise.</p>
				</div>
				<div class="controls wide">
					{#if sessErr}<p class="err" role="alert">{sessErr}</p>{/if}
					<ul class="sessions">
						{#each sessions as x (x.id)}
							<li>
								<IconDevices size={22} />
								<div class="sinfo">
									<strong>{device(x.userAgent)} {#if x.current}<Badge tone="ok">this device</Badge>{/if}</strong>
									<small>{x.ip || 'unknown IP'} · active {ago(x.lastSeenAt)} · signed in {ago(x.createdAt)}</small>
								</div>
								<Button variant="secondary" onclick={() => revokeSession(x)}>Sign out</Button>
							</li>
						{/each}
					</ul>
					<div class="row">
						<Button variant="secondary" onclick={revokeOthers} disabled={sessions.length < 2}>Sign out other devices</Button>
						<Button variant="danger" onclick={revokeAll}>Sign out everywhere</Button>
					</div>
				</div>
			</section>
		{:else if tab === 'instance' && user.role === 'admin'}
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
					</div>
				</section>
				<section>
					<div class="about">
						<h2>Updates</h2>
						<p>Only the version number is requested.</p>
					</div>
					<div class="controls">
						<Toggle bind:checked={inst.updateCheck} label="Update checks" description="Check GitHub for new releases." />
						{#if instErr && !instErr.field}<p class="err" role="alert">{instErr.msg}</p>{/if}
					</div>
				</section>
				<div class="actions">
					<Button type="submit">Save instance</Button>
					{#if instMsg}<span class="ok" role="status">{instMsg}</span>{/if}
				</div>
			</form>

			<form onsubmit={saveIpSources}>
				<section>
					<div class="about">
						<h2>IP detection</h2>
						<p>
							Only used by hosts set to <em>auto-detect</em>. KronDNS finds this server's public address by asking
							several independent sources, and trusts an address only when <strong>at least two agree</strong>, so one
							broken or dishonest service cannot change your DNS.
						</p>
						<p>
							<strong>HTTPS echo endpoints</strong> are web services that reply with the IP address they see you
							connecting from. They learn only this server's public IP.
						</p>
						<p>
							<strong>STUN</strong> is a small UDP protocol, originally built for video calls, where a public server
							tells you the address your traffic comes from. It is fast, needs no HTTP, and gives a second kind of
							opinion. It needs outbound UDP, so leave it empty if your network blocks that.
						</p>
						<p>You can run your own echo endpoint to avoid third parties entirely.</p>
					</div>
					<div class="controls">
						<Field label="HTTPS echo endpoints" hint="One https:// URL per line. At least one." error={ipErr}>
							<textarea class="input" rows="5" bind:value={https} spellcheck="false"></textarea>
						</Field>
						<Field label="STUN servers" hint="host:port, one per line. Optional.">
							<textarea class="input" rows="4" bind:value={stun} spellcheck="false"></textarea>
						</Field>
						<div class="row">
							<Button type="submit">Save sources</Button>
							<Button type="button" variant="secondary" onclick={resetIpSources}>Reset to defaults</Button>
							{#if ipMsg}<span class="ok" role="status">{ipMsg}</span>{/if}
						</div>
					</div>
				</section>
			</form>
		{/if}
	</div>
{/key}

<Modal open={pwOpen} title="Change password" onclose={() => (pwOpen = false)}>
	<form id="pwform" onsubmit={changePassword}>
		<Field label="Current password" error={pwErr?.field === 'current' ? pwErr.msg : ''}>
			<input class="input" type="password" bind:value={current} autocomplete="current-password" required />
		</Field>
		<Field label="New password" hint="At least 10 characters." error={pwErr?.field === 'new' ? pwErr.msg : ''}>
			<input class="input" type="password" bind:value={next} autocomplete="new-password" required />
		</Field>
		<Field label="Confirm new password" error={pwErr?.field === 'confirm' ? pwErr.msg : ''}>
			<input class="input" type="password" bind:value={confirm} autocomplete="new-password" required />
		</Field>
		{#if pwErr && !pwErr.field}<p class="err" role="alert">{pwErr.msg}</p>{/if}
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (pwOpen = false)}>Cancel</Button>
		<Button type="submit" form="pwform">Change password</Button>
	{/snippet}
</Modal>

<style>
	h1 {
		margin: 0 0 1rem;
	}
	.tabs {
		display: flex;
		gap: 0.25rem;
		margin-bottom: 0.5rem;
		border-bottom: 1px solid var(--border);
		overflow-x: auto;
		scrollbar-width: none;
	}
	.tabs button {
		flex: none;
		padding: 0.7rem 1rem;
		border: 0;
		border-bottom: 3px solid transparent;
		margin-bottom: -1px;
		background: transparent;
		color: var(--muted);
		font: 600 0.95rem var(--font-ui);
		cursor: pointer;
	}
	.tabs button:hover {
		color: var(--text);
	}
	.tabs button[aria-selected='true'] {
		color: var(--text);
		border-bottom-color: var(--primary);
	}
	.tabs button:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: -2px;
		border-radius: 0.4rem;
	}
	/* Sections span the page: description on the left, controls on the right. */
	section {
		display: grid;
		grid-template-columns: minmax(12rem, 1fr) minmax(0, 2fr);
		gap: 1.5rem 3rem;
		padding: 1.75rem 0;
		border-bottom: 1px solid var(--border);
	}
	.about h2 {
		margin: 0 0 0.35rem;
		font-size: 1.05rem;
	}
	.about p + p {
		margin-top: 0.7rem;
	}
	.about p {
		margin: 0;
		color: var(--muted);
		font-size: 0.9rem;
	}
	.controls {
		display: grid;
		gap: 1rem;
		max-width: 36rem;
		align-content: start;
	}
	.controls.wide {
		max-width: 44rem;
	}
	.sessions {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.sessions li {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.75rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--card);
	}
	.sinfo {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.sinfo small {
		color: var(--muted);
	}
	@media (max-width: 560px) {
		.sessions li {
			flex-wrap: wrap;
		}
	}
	.actions {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 1.5rem 0 0.5rem;
	}
	.ok {
		color: var(--muted);
		font-weight: 600;
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
	@media (max-width: 800px) {
		section {
			grid-template-columns: 1fr;
			gap: 1rem;
			padding: 1.25rem 0;
		}
	}
	@media (max-width: 400px) {
		.tabs {
			gap: 0;
		}
		.tabs button {
			padding: 0.7rem 0.7rem;
			font-size: 0.9rem;
		}
	}
</style>
