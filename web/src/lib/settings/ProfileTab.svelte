<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { api, ApiError, type User } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import GravatarPreview from '#lib/GravatarPreview.svelte';
	import Status from '#lib/Status.svelte';
	import ThemePicker from '#lib/ThemePicker.svelte';
	import Toggle from '#lib/Toggle.svelte';

	let { user }: { user: User } = $props();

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
</script>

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
