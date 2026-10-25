<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type User } from '#lib/api';
	import Logo from '#lib/Logo.svelte';
	import IconDashboard from '@tabler/icons-svelte/icons/layout-dashboard';
	import IconSettings from '@tabler/icons-svelte/icons/settings';
	import IconWorld from '@tabler/icons-svelte/icons/world';
	import IconPlug from '@tabler/icons-svelte/icons/plug-connected';
	import IconKey from '@tabler/icons-svelte/icons/key';
	import IconUsers from '@tabler/icons-svelte/icons/users';
	import IconHistory from '@tabler/icons-svelte/icons/history';
	import IconLogout from '@tabler/icons-svelte/icons/logout';

	let { user, onNavigate, updateAvailable = false }: { user: User; onNavigate?: () => void; updateAvailable?: boolean } = $props();

	const all = [
		{ href: '/', label: 'Dashboard', icon: IconDashboard },
		{ href: '/hosts', label: 'Hosts', icon: IconWorld },
		{ href: '/providers', label: 'Credentials', icon: IconPlug },
		{ href: '/tokens', label: 'Tokens', icon: IconKey },
		{ href: '/users', label: 'Users', icon: IconUsers, admin: true },
		{ href: '/audit', label: 'Audit log', icon: IconHistory, admin: true },
		{ href: '/settings', label: 'Settings', icon: IconSettings }
	];
	const items = $derived(all.filter((i) => !i.admin || user.role === 'admin'));
	const active = (href: string) => (href === '/' ? page.url.pathname === '/' : page.url.pathname.startsWith(href));

	// A raised key slides between the items instead of the highlight jumping.
	let nav: HTMLElement;
	let logo: Logo | undefined;
	let pill = $state({ top: 0, height: 0, show: false, animate: false });
	let placed = false; // plain variable: reading it must not make the effect depend on `pill`
	const activeIndex = $derived(items.findIndex((i) => active(i.href)));

	function placePill(animate: boolean) {
		const el = nav?.querySelectorAll<HTMLElement>('.item')[activeIndex];
		if (!el) {
			pill = { top: 0, height: 0, show: false, animate: false };
			placed = false;
			return;
		}
		pill = { top: el.offsetTop, height: el.offsetHeight, show: true, animate };
		placed = true;
	}
	$effect(() => {
		void activeIndex;
		void items.length;
		// The first placement must not slide in from the top; later ones do.
		placePill(placed);
	});
	$effect(() => {
		const ro = new ResizeObserver(() => placePill(false));
		ro.observe(nav);
		return () => ro.disconnect();
	});

	async function logout() {
		await api('/api/auth/logout', { method: 'POST' });
		await invalidateAll();
		await goto('/login');
	}
</script>

<aside>
	<a class="brand" href="/" onclick={onNavigate} onpointerenter={() => logo?.play()} onfocus={() => logo?.play()}>
		<Logo bind:this={logo} size={34} hover={false} /><strong>KronDNS</strong>
	</a>

	<nav aria-label="Main" bind:this={nav}>
		<span class="pill" class:animate={pill.animate} style="transform: translateY({pill.top}px); height: {pill.height}px; opacity: {pill.show ? 1 : 0}" aria-hidden="true"></span>
		{#each items as item}
			<a class="item" href={item.href} aria-current={active(item.href) ? 'page' : undefined} onclick={onNavigate}>
				<item.icon size={20} stroke={2} />
				<span>{item.label}</span>
				{#if item.href === '/settings' && updateAvailable}<span class="dot" role="img" aria-label="Update available" title="Update available"></span>{/if}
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
		position: relative;
		display: grid;
		gap: 0.4rem;
		align-content: start;
		flex: 1;
	}
	/* The raised key behind the active item. */
	.pill {
		position: absolute;
		left: 0;
		right: 0;
		top: 0;
		border-radius: 0.7rem;
		background: var(--primary);
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.25),
			0 3px 0 var(--primary-lip);
		pointer-events: none;
	}
	.pill.animate {
		transition:
			transform 320ms cubic-bezier(0.34, 1.35, 0.5, 1),
			height 200ms ease,
			opacity 150ms ease;
	}
	.item {
		position: relative;
		z-index: 1;
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.6rem 0.8rem;
		border-radius: 0.7rem;
		color: var(--muted);
		font-weight: 600;
		text-decoration: none;
		transition: color 160ms ease, background 160ms ease, transform 120ms ease;
	}
	.item :global(svg) {
		flex: none;
		transition: transform 200ms cubic-bezier(0.34, 1.56, 0.64, 1);
	}
	.item:hover:not([aria-current='page']) {
		background: var(--secondary);
		color: var(--text);
		transform: translateX(2px);
	}
	.item:hover :global(svg) {
		transform: scale(1.15);
	}
	.item:active {
		transform: translateY(1px) scale(0.99);
	}
	.item[aria-current='page'] {
		color: white;
	}
	/* Marks Settings when a newer version exists. */
	.dot {
		width: 0.55rem;
		height: 0.55rem;
		margin-left: auto;
		border-radius: 50%;
		background: hsl(40 92% 50%);
	}
	.item[aria-current='page'] :global(svg) {
		transform: scale(1.08);
	}
	@media (prefers-reduced-motion: reduce) {
		.pill.animate,
		.item,
		.item :global(svg) {
			transition: none;
		}
		.item:hover :global(svg),
		.item:hover:not([aria-current='page']),
		.item:active {
			transform: none;
		}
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
