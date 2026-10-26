<script lang="ts">
	// A line for "Saved." / error messages that always occupies its space, so showing or
	// clearing a message never moves what is below it. It is a live region, so screen
	// readers announce changes to its text.
	import Spinner from './Spinner.svelte';
	// busy puts a spinner in front, for "Updating…" while a request is under way.
	let { text = '', tone = 'ok', busy = false }: { text?: string; tone?: 'ok' | 'err'; busy?: boolean } = $props();
</script>

<p class="status {tone}" class:busy role={tone === 'err' ? 'alert' : 'status'}>{#if busy}<Spinner />{/if}{text}</p>

<style>
	.status {
		margin: 0;
		min-height: 1.4em;
		font-size: 0.9rem;
		font-weight: 600;
		line-height: 1.4;
		overflow-wrap: anywhere;
	}
	.busy {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.ok {
		color: var(--muted);
	}
	.err {
		color: var(--danger);
	}
</style>
