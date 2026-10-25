<script lang="ts">
	import Pager from '#lib/Pager.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import Status from '#lib/Status.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto, invalidateAll } from '$app/navigation';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import IconDevices from '@tabler/icons-svelte/icons/device-desktop';
	import { api, ApiError, type User } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import GravatarPreview from '#lib/GravatarPreview.svelte';
	import Modal from '#lib/Modal.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import NotificationsTab from '#lib/settings/NotificationsTab.svelte';
	import BackupsTab from '#lib/settings/BackupsTab.svelte';
	import ThemePicker from '#lib/ThemePicker.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import { fade } from 'svelte/transition';
	import '#lib/settings.css';
	import AboutTab from '#lib/settings/AboutTab.svelte';
	import DetectionTab from '#lib/settings/DetectionTab.svelte';
	import EmailTab from '#lib/settings/EmailTab.svelte';

	const slist = new ServerList<Sess, string>('sessions', '/api/sessions', { sort: 'recent' });

	let { data } = $props();
	const user = $derived(data.user as User);

	// --- tabs ------------------------------------------------------------
	type Tab = 'profile' | 'security' | 'notifications' | 'instance' | 'detection' | 'email' | 'backups' | 'about';
	const ALL: Tab[] = ['profile', 'security', 'notifications', 'instance', 'detection', 'email', 'backups', 'about'];
	const isAdmin = $derived(user.role === 'admin');
	const tabs = $derived<{ id: Tab; label: string }[]>([
		{ id: 'profile', label: 'Profile' },
		{ id: 'security', label: 'Security' },
		{ id: 'notifications', label: 'Notifications' },
		...(isAdmin
			? [
					{ id: 'instance' as Tab, label: 'Instance' },
					{ id: 'detection' as Tab, label: 'IP detection' },
					{ id: 'email' as Tab, label: 'Email' },
					{ id: 'backups' as Tab, label: 'Backups' }
				]
			: []),
		{ id: 'about', label: 'About' }
	]);
	const fromHash = () => {
		const h = (typeof location === 'undefined' ? '' : location.hash.slice(1)) as Tab;
		return ALL.includes(h) ? h : 'profile';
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
	let theme = $state<'auto' | 'light' | 'dark'>('auto');
	let profileMsg = $state('');
	let profileErr = $state<{ field?: string; msg: string } | null>(null);

	$effect(() => {
		displayName = user.displayName;
		email = user.email ?? '';
		gravatar = user.avatarSource === 'gravatar';
		theme = user.theme;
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
	const loadSessions = () => slist.load();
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

<div class="set">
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
			<section>
				<div class="about">
					<h2>Appearance</h2>
					<p>Auto follows the light or dark setting of your device. Saved to your account, so it follows you to other browsers.</p>
				</div>
				<div class="controls">
					<ThemePicker bind:value={theme} />
				</div>
			</section>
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
						<Status tone="err" text={(profileErr && (!profileErr.field || profileErr.field === 'gravatar')) ? profileErr.msg : ''} />
					</div>
				</section>
				<div class="actions">
					<Button type="submit">Save profile</Button>
					<Status text={profileMsg} />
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
					</div>
					<Status text={pwMsg} />
				</div>
			</section>
			<section>
				<div class="about">
					<h2>Sessions</h2>
					<p>Devices that are signed in to your account. Sign out any you don't recognise.</p>
				</div>
				<div class="controls wide">
					<Status tone="err" text={slist.error} />
					{#if slist.total > 10 || slist.applied}<SearchBox bind:value={slist.q} placeholder="Search by browser or address" label="Search sessions" />{/if}
					<ul class="sessions">
						{#each slist.items ?? [] as x (x.id)}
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
					<Pager pg={slist.pg} total={slist.total} noun="sessions" />
					<div class="row">
						<Button variant="secondary" onclick={revokeOthers} disabled={slist.total < 2 && !slist.applied}>Sign out other devices</Button>
						<Button variant="danger" onclick={revokeAll}>Sign out everywhere</Button>
					</div>
				</div>
			</section>
		{:else if tab === 'instance' && isAdmin}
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
				<div class="actions">
					<Button type="submit">Save instance</Button>
					<Status text={instMsg} />
				</div>
			</form>

		{:else if tab === 'detection' && isAdmin}
			<DetectionTab />
		{:else if tab === 'email' && isAdmin}
			<EmailTab userEmail={user.email ?? ''} />
		{:else if tab === 'notifications'}
			<NotificationsTab />
		{:else if tab === 'backups' && isAdmin}
			<BackupsTab />
		{:else if tab === 'about'}
			<AboutTab />
		{/if}
	</div>
{/key}

<Modal open={pwOpen} title="Change password" onclose={() => (pwOpen = false)}>
	<form id="pwform" onsubmit={changePassword}>
		<Field label="Current password" error={pwErr?.field === 'current' ? pwErr.msg : ''}>
			<PasswordInput bind:value={current} autocomplete="current-password" required />
		</Field>
		<Field label="New password" error={pwErr?.field === 'new' ? pwErr.msg : ''}>
			<PasswordInput bind:value={next} autocomplete="new-password" required showLength />
		</Field>
		<PasswordMeter password={next} userInputs={[user.username, user.email ?? '', user.displayName]} />
		<Field label="Confirm new password" error={pwErr?.field === 'confirm' ? pwErr.msg : ''}>
			<PasswordInput bind:value={confirm} autocomplete="new-password" required />
		</Field>
		<Status tone="err" text={(pwErr && !pwErr.field) ? pwErr.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (pwOpen = false)}>Cancel</Button>
		<Button type="submit" form="pwform">Change password</Button>
	{/snippet}
</Modal>
</div>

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
