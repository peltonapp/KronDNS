<script lang="ts">
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Loader from '#lib/Loader.svelte';
	import Logo from '#lib/Logo.svelte';
</script>

<main>
	<Card>
		<Logo size={64} />
		<h1>KronDNS</h1>
		<p>Dynamic DNS, self-hosted.</p>
		<div class="row">
			<Button>Primary</Button>
			<Button variant="secondary">Secondary</Button>
			<Button variant="danger">Danger</Button>
		</div>
		<Loader text="Checking IP…" />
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
		display: grid;
		gap: 0.75rem;
		justify-items: center;
		text-align: center;
	}
	h1 {
		margin: 0.5rem 0 0;
	}
	p {
		color: var(--muted);
		margin: 0;
	}
	.row {
		display: flex;
		gap: 0.75rem;
		flex-wrap: wrap;
		justify-content: center;
		margin-bottom: 1rem;
	}
</style>
