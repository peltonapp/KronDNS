<script lang="ts">
	// Password change and the signed-in devices of this account.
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
	import Modal from '#lib/Modal.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import TwoFactor from '#lib/settings/TwoFactor.svelte';
	import Passkeys from '#lib/settings/Passkeys.svelte';
	import AuditList from '#lib/audit/AuditList.svelte';

	let { user }: { user: User } = $props();

	interface Sess { id: string; userAgent: string; ip: string; createdAt: string; lastSeenAt: string; current: boolean }
	const slist = new ServerList<Sess, string>('sessions', '/api/sessions', { sort: 'recent' });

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
</script>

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
	<Passkeys />
	<TwoFactor />
	<section>
		<div class="about">
			<h2>Account activity</h2>
			<p>Sign-ins to your account and changes to how you sign in. If something here is not you, change your password and sign out everywhere.</p>
		</div>
		<div class="controls wide">
			<AuditList path="/api/audit/mine" storageKey="myaudit" showActor={false} search={false} empty="Nothing recorded yet." />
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

<style>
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
</style>
