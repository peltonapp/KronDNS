<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { api } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Logo from '$lib/Logo.svelte';

	let { data } = $props();

	async function logout() {
		await api('/api/auth/logout', { method: 'POST' });
		await invalidateAll();
		await goto('/login');
	}
</script>

<header>
	<div class="brand"><Logo size={36} /><strong>KronDNS</strong></div>
	<div class="user">
		<img src="/api/avatar/{data.user?.id}" alt="" width="36" height="36" />
		<span>{data.user?.displayName}</span>
		<Button variant="secondary" onclick={logout}>Sign out</Button>
	</div>
</header>

<main>
	<Card>
		<h1>Nothing here yet</h1>
		<p>Hosts and records will show up here once providers are connected.</p>
	</Card>
</main>

<style>
	header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		padding: 1rem 1.5rem;
		border-bottom: 1px solid var(--border);
		flex-wrap: wrap;
		gap: 0.75rem;
	}
	.brand,
	.user {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	img {
		border-radius: 50%;
	}
	main {
		padding: 2rem 1.5rem;
		max-width: 56rem;
		margin: 0 auto;
	}
	h1 {
		margin-top: 0;
	}
	p {
		color: var(--muted);
		margin-bottom: 0;
	}
</style>
