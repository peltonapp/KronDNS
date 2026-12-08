<script lang="ts">
	import { api, ApiError, type User } from '#lib/api';
	import { applyTheme, type Theme } from '#lib/theme';
	import Status from '#lib/Status.svelte';
	import IconDevice from '@tabler/icons-svelte/icons/device-desktop';
	import IconSun from '@tabler/icons-svelte/icons/sun';
	import IconMoon from '@tabler/icons-svelte/icons/moon';

	let { value = $bindable('auto') }: { value?: Theme } = $props();
	let err = $state('');

	const OPTIONS: { id: Theme; label: string; hint: string; icon: typeof IconSun }[] = [
		{ id: 'auto', label: 'Auto', hint: 'Follows your device', icon: IconDevice },
		{ id: 'light', label: 'Light', hint: 'Always light', icon: IconSun },
		{ id: 'dark', label: 'Dark', hint: 'Always dark', icon: IconMoon }
	];

	async function choose(t: Theme) {
		if (t === value) return;
		const before = value;
		value = t;
		applyTheme(t); // immediately, then save
		err = '';
		try {
			await api<User>('/api/profile/theme', { method: 'PUT', body: { theme: t } });
		} catch (x) {
			value = before;
			applyTheme(before);
			err = x instanceof ApiError ? x.message : 'Could not save the theme';
		}
	}
	function key(e: KeyboardEvent, i: number) {
		const d = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
		if (!d) return;
		e.preventDefault();
		const n = OPTIONS[(i + d + OPTIONS.length) % OPTIONS.length];
		void choose(n.id);
		(e.currentTarget as HTMLElement).parentElement?.querySelectorAll<HTMLElement>('[role=radio]')[OPTIONS.indexOf(n)]?.focus();
	}
</script>

<div class="picker" role="radiogroup" aria-label="Theme">
	{#each OPTIONS as o, i}
		<button
			type="button"
			role="radio"
			class="opt"
			class:on={value === o.id}
			aria-checked={value === o.id}
			tabindex={value === o.id ? 0 : -1}
			onclick={() => choose(o.id)}
			onkeydown={(e) => key(e, i)}
		>
			<o.icon size={22} />
			<strong>{o.label}</strong>
			<small>{o.hint}</small>
		</button>
	{/each}
</div>
<Status tone="err" text={err} />

<style>
	.picker {
		display: grid;
		grid-template-columns: repeat(3, 1fr);
		gap: 0.6rem;
	}
	.opt {
		display: grid;
		justify-items: center;
		gap: 0.2rem;
		padding: 0.85rem 0.5rem;
		border: 0;
		border-radius: 0.8rem;
		background: var(--card);
		color: var(--text);
		font: inherit;
		cursor: pointer;
		/* Like a button: a lip under the face that shrinks while pressed. */
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.25),
			0 3px 0 var(--lip);
		transition: transform 80ms ease, box-shadow 80ms ease, filter 120ms ease;
	}
	.opt small {
		color: var(--muted);
		font-size: 0.8rem;
		text-align: center;
	}
	.opt:hover:not(.on) {
		filter: brightness(1.06);
	}
	.opt:active {
		transform: translateY(2px);
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.15),
			0 1px 0 var(--lip);
	}
	.opt.on {
		background: var(--primary);
		color: white;
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.25),
			0 3px 0 var(--primary-lip);
	}
	.opt.on:active {
		box-shadow:
			inset 0 1px 0 hsl(0 0% 100% / 0.15),
			0 1px 0 var(--primary-lip);
	}
	.opt.on small {
		color: hsl(0 0% 100% / 0.85);
	}
	.opt:focus-visible {
		outline: 3px solid var(--primary);
		outline-offset: 3px;
	}
	@media (max-width: 420px) {
		.picker {
			grid-template-columns: 1fr;
		}
		.opt {
			grid-template-columns: auto 1fr;
			justify-items: start;
			align-items: center;
			column-gap: 0.75rem;
		}
		.opt small {
			grid-column: 2;
			text-align: left;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.opt {
			transition: none;
		}
	}
</style>
