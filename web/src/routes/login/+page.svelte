<script lang="ts">
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto, invalidateAll } from '$app/navigation';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Field from '#lib/Field.svelte';
	import Logo from '#lib/Logo.svelte';

	let login = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);

	async function submit(e: Event) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await api('/api/auth/login', { body: { login, password } });
			await invalidateAll();
			await goto('/');
		} catch (err) {
			error = err instanceof ApiError ? err.message : 'Could not reach the server';
		} finally {
			busy = false;
		}
	}
</script>

<main>
	<Card>
		<form onsubmit={submit}>
			<div class="head"><Logo size={48} /><h1>Sign in</h1></div>
			<Field label="Username or email">
				<input class="input" bind:value={login} autocomplete="username" required />
			</Field>
			<Field label="Password" {error}>
				<PasswordInput bind:value={password} autocomplete="current-password" required />
			</Field>
			<Button type="submit" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</Button>
		</form>
	</Card>
</main>

<style>
	main {
		display: grid;
		place-items: center;
		min-height: 100vh;
		padding: 1.5rem;
	}
	main :global(.card) {
		width: min(100%, 24rem);
	}
	form {
		display: grid;
		gap: 1rem;
	}
	.head {
		display: flex;
		align-items: center;
		gap: 0.75rem;
	}
	h1 {
		margin: 0;
	}
</style>
