<script lang="ts">
	import { afterNavigate, invalidateAll } from '$app/navigation';
	import { api } from '#lib/api';
	import { applyTheme } from '#lib/theme';
	import Welcome from '#lib/Welcome.svelte';
	import Logo from '#lib/Logo.svelte';
	import Sidebar from '#lib/Sidebar.svelte';
	import IconMenu from '@tabler/icons-svelte/icons/menu-2';
	import IconClose from '@tabler/icons-svelte/icons/x';

	let { data, children } = $props();
	let open = $state(false);
	afterNavigate(() => (open = false));

	// The account's theme follows it across devices; this also refreshes this browser's copy.
	$effect(() => {
		if (data.user) applyTheme(data.user.theme);
	});

	// Admins get a dot on Settings when the last update check found a newer release.
	let updateAvailable = $state(false);
	$effect(() => {
		if (data.user?.role !== 'admin') return;
		api<{ updateAvailable: boolean }>('/api/update')
			.then((u) => (updateAvailable = u.updateAvailable))
			.catch(() => {});
	});

	// The welcome plays once per account: the server remembers that it was seen.
	let welcomed = $state(false);
	function markWelcomeSeen() {
		void api('/api/welcome/seen', { method: 'POST' }).catch(() => {});
	}
	async function finishWelcome() {
		welcomed = true;
		await invalidateAll();
	}
</script>

{#if data.user?.welcome && !welcomed}
	<Welcome title="Welcome to {data.instanceName}" onSeen={markWelcomeSeen} onDone={finishWelcome} />
{/if}

<div class="shell" class:open>
	<div class="topbar">
		<button onclick={() => (open = !open)} aria-label={open ? 'Close menu' : 'Open menu'} aria-expanded={open}>
			{#if open}<IconClose size={22} />{:else}<IconMenu size={22} />{/if}
		</button>
		<Logo size={28} /><strong>KronDNS</strong>
	</div>

	<div class="side"><Sidebar user={data.user!} {updateAvailable} onNavigate={() => (open = false)} /></div>
	{#if open}<button class="scrim" aria-label="Close menu" onclick={() => (open = false)}></button>{/if}

	<div class="content">{@render children()}</div>
</div>

<style>
	.shell {
		display: grid;
		grid-template-columns: 15rem 1fr;
		min-height: 100vh;
	}
	.side {
		position: sticky;
		top: 0;
		height: 100vh;
	}
	.content {
		min-width: 0;
		padding: 2rem 2.25rem 3rem;
	}
	.topbar,
	.scrim {
		display: none;
	}

	@media (max-width: 800px) {
		.shell {
			grid-template-columns: 1fr;
		}
		.topbar {
			display: flex;
			align-items: center;
			gap: 0.6rem;
			position: sticky;
			top: 0;
			z-index: 20;
			padding: 0.7rem 1rem;
			background: var(--card);
			border-bottom: 1px solid var(--border);
		}
		.topbar button {
			display: grid;
			place-items: center;
			padding: 0.35rem;
			border: 0;
			border-radius: 0.5rem;
			background: transparent;
			color: var(--text);
			cursor: pointer;
		}
		.side {
			position: fixed;
			z-index: 30;
			inset: 0 auto 0 0;
			width: 16rem;
			transform: translateX(-100%);
			transition: transform 200ms ease;
		}
		.open .side {
			transform: none;
		}
		.scrim {
			display: block;
			position: fixed;
			inset: 0;
			z-index: 25;
			border: 0;
			background: hsl(0 0% 0% / 0.45);
		}
		.content {
			padding: 1.25rem 1rem 2.5rem;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.side {
			transition: none;
		}
	}
</style>
