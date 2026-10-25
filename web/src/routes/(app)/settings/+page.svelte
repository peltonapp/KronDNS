<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { api, ApiError, type User } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Field from '$lib/Field.svelte';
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
			pwMsg = 'Password changed. Other devices were signed out.';
		} catch (err) {
			pwErr = err instanceof ApiError ? { field: err.field, msg: err.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- instance (admin) ------------------------------------------------
	let inst = $state({ name: '', publicUrl: '', signupMode: 'invite', updateCheck: false });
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

<h1>Settings</h1>

<Card>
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
					<Field label="Display name" error={profileErr?.field === 'displayName' ? profileErr.msg : ''}>
						<input class="input" bind:value={displayName} />
					</Field>
					<Field label="Email (optional)" error={profileErr?.field === 'email' ? profileErr.msg : ''}>
						<input class="input" type="email" bind:value={email} />
					</Field>
					<label class="choice" class:off={!email}>
						<input type="checkbox" bind:checked={gravatar} disabled={!email} />
						<span>
							<strong>Use Gravatar</strong><br />
							<small>Fetched and cached by this server. Gravatar sees the server's IP and a hash of your email, never your browser.</small>
						</span>
					</label>
					{#if profileErr && (!profileErr.field || profileErr.field === 'gravatar')}<p class="err" role="alert">{profileErr.msg}</p>{/if}
					<div class="row">
						<Button type="submit">Save profile</Button>
						{#if profileMsg}<span class="ok" role="status">{profileMsg}</span>{/if}
					</div>
				</form>
			{:else if tab === 'security'}
				<form onsubmit={changePassword}>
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
					<div class="row">
						<Button type="submit">Change password</Button>
						{#if pwMsg}<span class="ok" role="status">{pwMsg}</span>{/if}
					</div>
				</form>
			{:else if tab === 'instance' && user.role === 'admin'}
				<form onsubmit={saveInstance}>
					<Field label="Instance name" error={instErr?.field === 'name' ? instErr.msg : ''}>
						<input class="input" bind:value={inst.name} />
					</Field>
					<Field label="Public URL" error={instErr?.field === 'publicUrl' ? instErr.msg : ''}>
						<input class="input mono" bind:value={inst.publicUrl} />
					</Field>
					<label class="choice">
						<input type="radio" bind:group={inst.signupMode} value="invite" />
						<span><strong>Invite-only</strong><br /><small>Invite by email or share an invite link.</small></span>
					</label>
					<label class="choice">
						<input type="radio" bind:group={inst.signupMode} value="closed" />
						<span><strong>Closed</strong><br /><small>Only you create accounts.</small></span>
					</label>
					<label class="choice">
						<input type="checkbox" bind:checked={inst.updateCheck} />
						<span><strong>Check GitHub for new releases</strong></span>
					</label>
					{#if instErr && !instErr.field}<p class="err" role="alert">{instErr.msg}</p>{/if}
					<div class="row">
						<Button type="submit">Save instance</Button>
						{#if instMsg}<span class="ok" role="status">{instMsg}</span>{/if}
					</div>
				</form>
			{/if}
		</div>
	{/key}
</Card>

<style>
	h1 {
		margin: 0 0 1.5rem;
	}
	:global(.card):has(.tabs) {
		max-width: 40rem;
		padding-top: 0.75rem;
	}
	.tabs {
		display: flex;
		gap: 0.25rem;
		margin-bottom: 1.25rem;
		border-bottom: 1px solid var(--border);
		overflow-x: auto;
		scrollbar-width: none;
	}
	.tabs button {
		flex: none;
		padding: 0.6rem 0.9rem;
		border: 0;
		border-bottom: 3px solid transparent;
		margin-bottom: -1px;
		background: transparent;
		color: var(--muted);
		font: 600 0.95rem var(--font-ui);
		cursor: pointer;
	}
	@media (max-width: 400px) {
		.tabs {
			gap: 0;
		}
		.tabs button {
			padding: 0.6rem 0.55rem;
			font-size: 0.88rem;
		}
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
	form {
		display: grid;
		gap: 1rem;
	}
	.row {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding-bottom: 4px;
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
</style>
