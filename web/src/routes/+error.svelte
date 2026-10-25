<script lang="ts">
	import { page } from '$app/state';
	import Button from '$lib/Button.svelte';
	import Card from '$lib/Card.svelte';
	import Logo from '$lib/Logo.svelte';

	const copy: Record<number, string> = {
		404: "This record doesn't exist in our zone.",
		403: "You don't have permission to see this."
	};
</script>

<main>
	<Card>
		<Logo size={56} />
		<p class="code mono">{page.status}</p>
		<h1>{page.status === 404 ? 'Not found' : 'Something went wrong'}</h1>
		<p class="msg">{copy[page.status] ?? page.error?.message ?? 'Unexpected error.'}</p>
		<Button href="/">Back to dashboard</Button>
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
		max-width: 28rem;
		text-align: center;
		display: grid;
		gap: 0.5rem;
		justify-items: center;
	}
	.code {
		margin: 0;
		font-size: 3.5rem;
		font-weight: 800;
		color: var(--primary);
	}
	h1 {
		margin: 0;
	}
	.msg {
		color: var(--muted);
		margin: 0 0 1rem;
	}
</style>
