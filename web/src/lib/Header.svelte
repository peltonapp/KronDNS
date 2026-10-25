<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type User } from '$lib/api';
	import Button from '$lib/Button.svelte';
	import Logo from '$lib/Logo.svelte';

	let { user }: { user: User } = $props();

	async function logout() {
		await api('/api/auth/logout', { method: 'POST' });
		await invalidateAll();
		await goto('/login');
	}
</script>

<header>
	<a class="brand" href="/"><Logo size={36} /><strong>KronDNS</strong></a>
	<nav>
		<a href="/" aria-current={page.url.pathname === '/' ? 'page' : undefined}>Dashboard</a>
		<a href="/settings" aria-current={page.url.pathname === '/settings' ? 'page' : undefined}>Settings</a>
	</nav>
	<div class="user">
		<img src="/api/avatar/{user.id}?v={user.avatarSource}" alt="" width="36" height="36" />
		<span>{user.displayName}</span>
		<Button variant="secondary" onclick={logout}>Sign out</Button>
	</div>
</header>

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
	.user,
	nav {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.brand {
		color: inherit;
		text-decoration: none;
	}
	nav {
		gap: 1.25rem;
	}
	nav a {
		color: var(--muted);
		text-decoration: none;
		font-weight: 600;
		padding-bottom: 2px;
		border-bottom: 3px solid transparent;
	}
	nav a[aria-current='page'] {
		color: var(--text);
		border-bottom-color: var(--primary);
	}
	img {
		border-radius: 50%;
	}
</style>
