<script lang="ts">
	let {
		checked = $bindable(false),
		label,
		description,
		onText = 'Enabled',
		offText = 'Disabled',
		disabled = false
	}: {
		checked?: boolean;
		label: string;
		description?: string;
		onText?: string;
		offText?: string;
		disabled?: boolean;
	} = $props();

	const id = `t${Math.random().toString(36).slice(2, 9)}`;
</script>

<div class="toggle" class:disabled>
	<div class="text">
		<span id="{id}-l" class="label">{label}</span>
		{#if description}<small id="{id}-d">{description}</small>{/if}
	</div>
	<span class="state" aria-hidden="true">{checked ? onText : offText}</span>
	<button
		type="button"
		role="switch"
		class="switch"
		aria-checked={checked}
		aria-labelledby="{id}-l"
		aria-describedby={description ? `${id}-d` : undefined}
		{disabled}
		onclick={() => (checked = !checked)}
	>
		<span class="knob"></span>
	</button>
</div>

<style>
	.toggle {
		display: flex;
		align-items: center;
		gap: 0.9rem;
		padding: 0.8rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
	}
	.toggle.disabled {
		opacity: 0.6;
	}
	.text {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.label {
		font-weight: 700;
	}
	small {
		color: var(--muted);
	}
	.state {
		font-size: 0.82rem;
		font-weight: 700;
		color: var(--muted);
		min-width: 4.2rem;
		text-align: right;
	}
	.switch {
		position: relative;
		flex: none;
		width: 3rem;
		height: 1.75rem;
		padding: 0;
		border: 0;
		border-radius: 1rem;
		background: var(--secondary);
		box-shadow:
			inset 0 2px 0 hsl(0 0% 0% / 0.15),
			0 2px 0 var(--lip);
		cursor: pointer;
		transition: background 140ms ease;
	}
	.switch[aria-checked='true'] {
		background: var(--primary);
		box-shadow:
			inset 0 2px 0 hsl(0 0% 0% / 0.2),
			0 2px 0 var(--primary-lip);
	}
	.knob {
		position: absolute;
		top: 0.2rem;
		left: 0.2rem;
		width: 1.35rem;
		height: 1.35rem;
		border-radius: 50%;
		background: white;
		box-shadow: 0 2px 0 hsl(0 0% 0% / 0.25);
		transition: transform 140ms ease;
	}
	.switch[aria-checked='true'] .knob {
		transform: translateX(1.25rem);
	}
	.switch:focus-visible {
		outline: 3px solid var(--primary);
		outline-offset: 3px;
	}
	.switch:disabled {
		cursor: not-allowed;
	}
	@media (prefers-reduced-motion: reduce) {
		.switch,
		.knob {
			transition: none;
		}
	}
</style>
