<script lang="ts">
	// A line for "Saved." / error messages that always occupies its space, so showing or
	// clearing a message never moves what is below it. It is a live region, so screen
	// readers announce changes to its text.
	let { text = '', tone = 'ok' }: { text?: string; tone?: 'ok' | 'err' } = $props();
</script>

<p class="status {tone}" role={tone === 'err' ? 'alert' : 'status'}>{text}</p>

<style>
	.status {
		margin: 0;
		min-height: 1.4em;
		font-size: 0.9rem;
		font-weight: 600;
		line-height: 1.4;
		overflow-wrap: anywhere;
	}
	.ok {
		color: var(--muted);
	}
	.err {
		color: var(--danger);
	}
</style>
