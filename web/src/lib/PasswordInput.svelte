<script lang="ts">
	// A password field with an eye to reveal what was typed and, when choosing a new
	// password, a live character count (counted in code points, like the server does).
	import IconEye from '@tabler/icons-svelte/icons/eye';
	import IconEyeOff from '@tabler/icons-svelte/icons/eye-off';

	let {
		value = $bindable(''),
		showLength = false,
		min = 10,
		...rest
	}: {
		value?: string;
		/** Show how many characters have been typed (for new passwords). */
		showLength?: boolean;
		min?: number;
		autocomplete?: 'new-password' | 'current-password';
		required?: boolean;
		placeholder?: string;
		name?: string;
	} = $props();

	let shown = $state(false);
	const count = $derived([...value].length);
</script>

<span class="wrap" class:counter={showLength}>
	<input class="input" type={shown ? 'text' : 'password'} bind:value spellcheck="false" autocapitalize="off" {...rest} />
	{#if showLength && count > 0}
		<span class="len" class:ok={count >= min} title="At least {min} characters">{count} {count === 1 ? 'char' : 'chars'}</span>
	{/if}
	<!-- mousedown is cancelled so the field keeps focus (and the caret) when toggling -->
	<button
		type="button"
		class="eye"
		aria-pressed={shown}
		aria-label={shown ? 'Hide password' : 'Show password'}
		title={shown ? 'Hide password' : 'Show password'}
		onmousedown={(e) => e.preventDefault()}
		onclick={() => (shown = !shown)}
	>
		{#if shown}<IconEyeOff size={18} />{:else}<IconEye size={18} />{/if}
	</button>
</span>

<style>
	.wrap {
		position: relative;
		display: block;
	}
	.input {
		padding-right: 2.75rem;
	}
	/* Room for the count is reserved from the start, so typing never reflows the field. */
	.counter .input {
		padding-right: 6.25rem;
	}
	.len {
		position: absolute;
		top: 50%;
		right: 2.6rem;
		transform: translateY(-50%);
		color: var(--muted);
		font: 600 0.78rem var(--font-mono);
		font-variant-numeric: tabular-nums;
		pointer-events: none;
	}
	.len.ok {
		color: hsl(150 60% 32%);
	}
	@media (prefers-color-scheme: dark) {
		:global(:root:not([data-theme='light'])) .len.ok {
			color: hsl(150 55% 55%);
		}
	}
	.eye {
		position: absolute;
		top: 50%;
		right: 0.35rem;
		transform: translateY(-50%);
		display: grid;
		place-items: center;
		padding: 0.4rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.eye:hover {
		background: var(--secondary);
		color: var(--text);
	}
	.eye:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 1px;
	}
</style>
