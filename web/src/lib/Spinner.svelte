<script lang="ts">
	// A small ring that turns while something is being done. It takes the colour of the text
	// around it. Under reduced motion it still turns, only slowly, because it is the only sign
	// that work is going on.
	let { size = '1em' }: { size?: string } = $props();
</script>

<span class="spin" style="--s:{size}" aria-hidden="true"></span>

<style>
	.spin {
		display: inline-block;
		flex: none;
		width: var(--s);
		height: var(--s);
		border: 2px solid currentColor;
		border-right-color: transparent;
		border-radius: 50%;
		animation: turn 700ms linear infinite;
	}
	@keyframes turn {
		to {
			transform: rotate(360deg);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.spin {
			animation-duration: 2s;
		}
	}
</style>
