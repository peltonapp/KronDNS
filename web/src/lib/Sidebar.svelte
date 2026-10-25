<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type User } from '$lib/api';
	import Logo from '$lib/Logo.svelte';
	import IconDashboard from '@tabler/icons-svelte/icons/layout-dashboard';
	import IconSettings from '@tabler/icons-svelte/icons/settings';
	import IconWorld from '@tabler/icons-svelte/icons/world';
	import IconPlug from '@tabler/icons-svelte/icons/plug-connected';
	import IconUsers from '@tabler/icons-svelte/icons/users';
	import IconLogout from '@tabler/icons-svelte/icons/logout';

	let { user, onNavigate }: { user: User; onNavigate?: () => void } = $props();

	const all = [
		{ href: '/', label: 'Dashboard', icon: IconDashboard },
		{ href: '/hosts', label: 'Hosts', icon: IconWorld },
		{ href: '/providers', label: 'Credentials', icon: IconPlug },
		{ href: '/users', label: 'Users', icon: IconUsers, admin: true },
		{ href: '/settings', label: 'Settings', icon: IconSettings }
	];
	const items = $derived(all.filter((i) => !i.admin || user.role === 'admin'));
	const active = (href: string) => (href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href));

	async function logout() {
		await api('/api/auth/logout', { method: 'POST' });
		await invalidateAll();
		await goto('/login');
	}
</script>

<aside>
	<a class="brand" href="/" onclick={onNavigate}><Logo size={34} /><strong>KronDNS</strong></a>

	<nav aria-label="Main">
		{#each items as item}
			<a class="item" href={item.href} aria-current={active(item.href) ? 'page' : undefined} onclick={onNavigate}>
				<item.icon size={20} stroke={2} />
				<span>{item.label}</span>
			</a>
		{/each}
	</nav>

	<div class="me">
		<img src="/api/avatar/{user.id}?v={user.avatarSource}" alt="" width="36" height="36" />
		<div class="who">
			<strong>{user.displayName}</strong>
			<small>{user.role}</small>
		</div>
		<button class="out" onclick={logout} aria-label="Sign out" title="Sign out"><IconLogout size={20} /></button>
	</div>
</aside>

<style>
	aside {
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		height: 100%;
		padding: 1.25rem 1rem;
		background: var(--card);
		border-right: 1px solid var(--border);
	}
	.brand {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0 0.5rem;
		color: inherit;
		text-decoration: none;
		font-size: 1.1rem;
	}
	nav {
		display: grid;
		gap: 0.4rem;
		align-content: start;
		flex: 1;
	}
	.item {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.6rem 0.8rem;
		border-radius: 0.7rem;
		color: var(--muted);
		font-weight: 600;
		text-decoration: none;
		transition: background 120ms ease, color 120ms ease;
	}
	.item:hover {
		background: var(--secondary);
		color: var(--text);
	}
	/* Active item is a raised key, like the buttons. */
	.item[aria-current='page'] {
		background: var(--primary);
		color: white;
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.25),
			0 3px 0 var(--primary-lip);
	}
	.me {
		display: flex;
		align-items: center;
		gap: 0.65rem;
		padding: 0.6rem;
		border-radius: 0.8rem;
		background: var(--bg);
		border: 1px solid var(--border);
	}
	img {
		border-radius: 50%;
		flex: none;
	}
	.who {
		display: grid;
		min-width: 0;
		flex: 1;
	}
	.who strong {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.who small {
		color: var(--muted);
		text-transform: capitalize;
	}
	.out {
		display: grid;
		place-items: center;
		padding: 0.4rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.out:hover {
		background: var(--secondary);
		color: var(--danger);
	}
	.out:focus-visible,
	.item:focus-visible,
	.brand:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
	}
</style>
