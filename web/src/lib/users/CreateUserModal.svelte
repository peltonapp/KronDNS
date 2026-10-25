<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import { cleanUsername } from '#lib/format';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';

	let { open, onclose, oncreated }: { open: boolean; onclose: () => void; oncreated: () => void | Promise<void> } = $props();

	const blank = () => ({ username: '', displayName: '', email: '', password: '', role: 'user' });
	let nu = $state(blank());
	let nuErr = $state<{ field?: string; msg: string } | null>(null);

	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			nu = blank();
			nuErr = null;
		}
		wasOpen = open;
	});

	async function createUser(e: Event) {
		e.preventDefault();
		nuErr = null;
		try {
			await api('/api/users', { body: nu });
			onclose();
			await oncreated();
		} catch (x) {
			nuErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}
</script>

<Modal {open} title="Create user" {onclose}>
	<form id="newuser" onsubmit={createUser}>
		<Field label="Username" hint="a-z, 0-9 and _" error={nuErr?.field === 'username' ? nuErr.msg : ''}>
			<input class="input mono" value={nu.username} oninput={(e) => { nu.username = cleanUsername(e.currentTarget.value); e.currentTarget.value = nu.username; }} maxlength="32" autocapitalize="none" spellcheck="false" required />
		</Field>
		<Field label="Display name (optional)" error={nuErr?.field === 'displayName' ? nuErr.msg : ''}>
			<input class="input" bind:value={nu.displayName} />
		</Field>
		<Field label="Email (optional)" error={nuErr?.field === 'email' ? nuErr.msg : ''}>
			<input class="input" type="email" bind:value={nu.email} />
		</Field>
		<Field label="Password" hint="They can change it later." error={nuErr?.field === 'password' ? nuErr.msg : ''}>
			<PasswordInput bind:value={nu.password} autocomplete="new-password" required showLength />
		</Field>
		<PasswordMeter password={nu.password} userInputs={[nu.username, nu.email, nu.displayName]} />
		<Field label="Role">
			<Select bind:value={nu.role} label="Role" options={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Admin' }]} />
		</Field>
		<Status tone="err" text={(nuErr && !nuErr.field) ? nuErr.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={onclose}>Cancel</Button>
		<Button type="submit" form="newuser">Create user</Button>
	{/snippet}
</Modal>

<style>
	form {
		display: grid;
		gap: 1rem;
	}
</style>
