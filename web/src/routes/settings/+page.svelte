<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { api, ApiError, type User } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Field from '$lib/Field.svelte';
	import Header from '$lib/Header.svelte';

	let { data } = $props();
	const user = $derived(data.user as User);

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

<Header user={data.user!} />

<main>
	<h1>Settings</h1>

	<Card>
		<h2>Profile</h2>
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
			{#if profileErr && !profileErr.field}<p class="err" role="alert">{profileErr.msg}</p>{/if}
			{#if profileErr?.field === 'gravatar'}<p class="err" role="alert">{profileErr.msg}</p>{/if}
			<div class="row">
				<Button type="submit">Save profile</Button>
				{#if profileMsg}<span class="ok" role="status">{profileMsg}</span>{/if}
			</div>
		</form>
	</Card>

	<Card>
		<h2>Password</h2>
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
	</Card>

	{#if user.role === 'admin'}
		<Card>
			<h2>Instance</h2>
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
		</Card>
	{/if}
</main>

<style>
	main {
		display: grid;
		gap: 1.5rem;
		padding: 2rem 1.5rem 3rem;
		max-width: 40rem;
		margin: 0 auto;
	}
	main :global(.card) {
		display: grid;
		gap: 1rem;
	}
	h1,
	h2 {
		margin: 0;
	}
	h2 {
		font-size: 1.15rem;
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
