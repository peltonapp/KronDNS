<script lang="ts">
	// A checkbox that reports Shift (for range selection) and can be half-checked.
	let {
		checked = false,
		indeterminate = false,
		label,
		onclick
	}: { checked?: boolean; indeterminate?: boolean; label: string; onclick?: (e: MouseEvent) => void } = $props();
	let el: HTMLInputElement;
	$effect(() => {
		el.indeterminate = indeterminate && !checked;
	});
</script>

<!-- Shift-click would otherwise also select the text between the two rows. -->
<input
	bind:this={el}
	type="checkbox"
	class="chk"
	{checked}
	aria-label={label}
	onmousedown={(e) => e.shiftKey && e.preventDefault()}
	{onclick}
/>

<style>
	.chk {
		appearance: none;
		flex: none;
		width: 1.2rem;
		height: 1.2rem;
		margin: 0;
		/* --lip is a shadow colour, nearly the page colour in dark mode: use the text colour, softened. */
		border: 2px solid color-mix(in srgb, var(--text) 45%, var(--bg));
		border-radius: 0.35rem;
		background: var(--card);
		cursor: pointer;
		display: inline-grid;
		place-content: center;
		transition: background 100ms ease, border-color 100ms ease;
	}
	.chk:hover {
		border-color: var(--primary);
	}
	.chk:checked,
	.chk:indeterminate {
		background: var(--primary);
		border-color: var(--primary-lip);
		box-shadow: 0 2px 0 var(--primary-lip);
	}
	.chk:checked::after {
		content: '';
		width: 0.62rem;
		height: 0.34rem;
		border: solid white;
		border-width: 0 0 2.5px 2.5px;
		transform: translateY(-1px) rotate(-45deg);
	}
	.chk:indeterminate::after {
		content: '';
		width: 0.6rem;
		height: 0;
		border-top: 2.5px solid white;
	}
	.chk:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 2px;
	}
	@media (prefers-reduced-motion: reduce) {
		.chk {
			transition: none;
		}
	}
</style>
