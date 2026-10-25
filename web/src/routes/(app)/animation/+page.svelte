<script lang="ts">
	// The welcome animation again, for anyone who likes it. Nothing is saved: the
	// real welcome (shown once after the first sign-in) is tracked separately.
	import { goto } from '$app/navigation';
	import { api } from '#lib/api';
	import Dashboard from '../+page.svelte';
	import Welcome from '#lib/Welcome.svelte';

	let { data } = $props();
	let name = $state<string | null>(null);
	$effect(() => {
		api<{ instanceName: string }>('/api/about')
			.then((a) => (name = a.instanceName))
			.catch(() => (name = 'KronDNS'));
	});
</script>

<svelte:head><title>Welcome animation · KronDNS</title></svelte:head>

<!-- The dashboard waits underneath, so the exit fades into it like the real welcome. -->
<Dashboard {data} />
{#if name}
	<Welcome title="Welcome to {name}" onDone={() => goto('/', { replaceState: true })} />
{/if}
