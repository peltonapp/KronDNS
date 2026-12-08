<script lang="ts">
	import type { Snippet } from 'svelte';
	let {
		label,
		hint,
		error,
		children
	}: { label: string; hint?: string; error?: string; children: Snippet } = $props();
</script>

<label class="field">
	<span class="label">{label}</span>
	{@render children()}
	{#if error !== undefined}
		<!-- A field that can show an error keeps that line free, so an error never pushes things down. -->
		<span class="msg" class:error={!!error} role={error ? 'alert' : undefined}>{error || hint || ''}</span>
	{:else if hint}<span class="hint">{hint}</span>{/if}
</label>

<style>
	.field {
		display: grid;
		gap: 0.35rem;
		text-align: left;
	}
	.label {
		font-weight: 600;
		font-size: 0.9rem;
	}
	.msg {
		min-height: 1.25em;
		color: var(--muted);
		font-size: 0.82rem;
		line-height: 1.25;
	}
	.msg.error {
		color: var(--danger);
		font-weight: 600;
	}
	.hint {
		color: var(--muted);
		font-size: 0.82rem;
	}
</style>
