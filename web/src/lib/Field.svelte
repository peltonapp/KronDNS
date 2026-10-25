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
	{#if error}<span class="error" role="alert">{error}</span>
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
	.hint {
		color: var(--muted);
		font-size: 0.82rem;
	}
	.error {
		color: var(--danger);
		font-size: 0.82rem;
		font-weight: 600;
	}
</style>
