<script lang="ts">
	import Card from '$lib/Card.svelte';
	import Header from '$lib/Header.svelte';

	let { data } = $props();
</script>

<Header user={data.user!} />

<main>
	<Card>
		<h1>Nothing here yet</h1>
		<p>Hosts and records will show up here once providers are connected.</p>
	</Card>
</main>

<style>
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
