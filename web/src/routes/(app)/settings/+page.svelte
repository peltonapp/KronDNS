<script lang="ts">
	import type { User } from '#lib/api';
	import ProfileTab from '#lib/settings/ProfileTab.svelte';
	import SecurityTab from '#lib/settings/SecurityTab.svelte';
	import InstanceTab from '#lib/settings/InstanceTab.svelte';
	import NotificationsTab from '#lib/settings/NotificationsTab.svelte';
	import BackupsTab from '#lib/settings/BackupsTab.svelte';
	import AboutTab from '#lib/settings/AboutTab.svelte';
	import DetectionTab from '#lib/settings/DetectionTab.svelte';
	import EmailTab from '#lib/settings/EmailTab.svelte';
	import { fade } from 'svelte/transition';
	import '#lib/settings.css';

	let { data } = $props();
	const user = $derived(data.user as User);

	// --- tabs ------------------------------------------------------------
	type Tab = 'profile' | 'security' | 'notifications' | 'instance' | 'detection' | 'email' | 'backups' | 'about';
	const ALL: Tab[] = ['profile', 'security', 'notifications', 'instance', 'detection', 'email', 'backups', 'about'];
	const isAdmin = $derived(user.role === 'admin');
	const tabs = $derived<{ id: Tab; label: string }[]>([
		{ id: 'profile', label: 'Profile' },
		{ id: 'security', label: 'Security' },
		{ id: 'notifications', label: 'Notifications' },
		...(isAdmin
			? [
					{ id: 'instance' as Tab, label: 'Instance' },
					{ id: 'detection' as Tab, label: 'IP detection' },
					{ id: 'email' as Tab, label: 'Email' },
					{ id: 'backups' as Tab, label: 'Backups' }
				]
			: []),
		{ id: 'about', label: 'About' }
	]);
	const fromHash = () => {
		const h = (typeof location === 'undefined' ? '' : location.hash.slice(1)) as Tab;
		return ALL.includes(h) ? h : 'profile';
	};
	let tab = $state<Tab>(fromHash());
	// Back, forward and links to #email and the like change the tab too.
	function onHash() {
		tab = fromHash();
	}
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
</script>

<svelte:window onhashchange={onHash} />

<div class="set">
<h1>Settings</h1>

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
			<ProfileTab {user} />
		{:else if tab === 'security'}
			<SecurityTab {user} />
		{:else if tab === 'instance' && isAdmin}
			<InstanceTab />
		{:else if tab === 'detection' && isAdmin}
			<DetectionTab />
		{:else if tab === 'email' && isAdmin}
			<EmailTab userEmail={user.email ?? ''} />
		{:else if tab === 'notifications'}
			<NotificationsTab />
		{:else if tab === 'backups' && isAdmin}
			<BackupsTab />
		{:else if tab === 'about'}
			<AboutTab />
		{/if}
	</div>
{/key}

</div>

<style>
	h1 {
		margin: 0 0 1rem;
	}
	.tabs {
		display: flex;
		gap: 0.25rem;
		margin-bottom: 0.5rem;
		border-bottom: 1px solid var(--border);
		overflow-x: auto;
		scrollbar-width: none;
	}
	.tabs button {
		flex: none;
		padding: 0.7rem 1rem;
		border: 0;
		border-bottom: 3px solid transparent;
		margin-bottom: -1px;
		background: transparent;
		color: var(--muted);
		font: 600 0.95rem var(--font-ui);
		cursor: pointer;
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
	@media (max-width: 400px) {
		.tabs {
			gap: 0;
		}
		.tabs button {
			padding: 0.7rem 0.7rem;
			font-size: 0.9rem;
		}
	}
</style>
