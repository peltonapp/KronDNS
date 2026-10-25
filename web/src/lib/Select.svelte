<script lang="ts" module>
	export interface Option {
		value: string | number;
		label: string;
		disabled?: boolean;
		/** An action row (e.g. "Create credential…"): it triggers onselect but never becomes the value. */
		action?: boolean;
	}
</script>

<script lang="ts">
	import IconCheck from '@tabler/icons-svelte/icons/check';
	import IconChevron from '@tabler/icons-svelte/icons/chevron-down';

	let {
		value = $bindable<string | number>(''),
		options,
		placeholder = 'Choose…',
		label,
		disabled = false,
		compact = false,
		onselect
	}: {
		value?: string | number;
		options: Option[];
		placeholder?: string;
		label?: string;
		disabled?: boolean;
		compact?: boolean;
		onselect?: (v: string | number) => void;
	} = $props();

	const uid = `s${Math.random().toString(36).slice(2, 9)}`;
	let open = $state(false);
	let active = $state(-1);
	let btn: HTMLButtonElement;
	let pos = $state({ top: 0, left: 0, width: 0, up: false });

	const selected = $derived(options.find((o) => !o.action && o.value === value));
	const enabled = (i: number) => !options[i]?.disabled;

	function place() {
		const r = btn.getBoundingClientRect();
		const room = window.innerHeight - r.bottom;
		const up = room < 220 && r.top > room;
		pos = { top: up ? r.top : r.bottom, left: r.left, width: r.width, up };
	}
	function openList() {
		if (disabled) return;
		place();
		active = Math.max(0, options.findIndex((o) => !o.action && o.value === value));
		if (!enabled(active)) active = options.findIndex((_, i) => enabled(i));
		open = true;
	}
	function close() {
		open = false;
	}
	function choose(i: number) {
		const o = options[i];
		if (!o || o.disabled) return;
		if (!o.action) value = o.value;
		onselect?.(o.value);
		close();
		btn.focus();
	}
	function move(dir: 1 | -1) {
		let i = active;
		for (let n = 0; n < options.length; n++) {
			i = (i + dir + options.length) % options.length;
			if (enabled(i)) break;
		}
		active = i;
	}
	let typed = '';
	let typedAt = 0;
	function onKey(e: KeyboardEvent) {
		if (!open) {
			if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key)) {
				e.preventDefault();
				openList();
			}
			return;
		}
		switch (e.key) {
			case 'ArrowDown': e.preventDefault(); move(1); break;
			case 'ArrowUp': e.preventDefault(); move(-1); break;
			case 'Home': e.preventDefault(); active = options.findIndex((_, i) => enabled(i)); break;
			case 'Enter': case ' ': e.preventDefault(); choose(active); break;
			case 'Escape': e.preventDefault(); e.stopPropagation(); close(); break; // do not close a dialog behind us
			case 'Tab': close(); break;
			default:
				if (e.key.length === 1) {
					const now = Date.now();
					typed = now - typedAt > 700 ? e.key.toLowerCase() : typed + e.key.toLowerCase();
					typedAt = now;
					const i = options.findIndex((o) => !o.disabled && o.label.toLowerCase().startsWith(typed));
					if (i >= 0) active = i;
				}
		}
	}

	$effect(() => {
		if (!open) return;
		const away = (e: PointerEvent) => {
			const t = e.target as Node;
			if (!btn.contains(t) && !document.getElementById(`${uid}-list`)?.contains(t)) close();
		};
		const reflow = () => close();
		window.addEventListener('pointerdown', away, true);
		window.addEventListener('resize', reflow);
		window.addEventListener('scroll', reflow, true);
		return () => {
			window.removeEventListener('pointerdown', away, true);
			window.removeEventListener('resize', reflow);
			window.removeEventListener('scroll', reflow, true);
		};
	});
	$effect(() => {
		if (open && active >= 0) document.getElementById(`${uid}-o${active}`)?.scrollIntoView({ block: 'nearest' });
	});
</script>

<div class="select" class:compact>
	<button
		bind:this={btn}
		type="button"
		class="trigger"
		role="combobox"
		aria-haspopup="listbox"
		aria-expanded={open}
		aria-controls="{uid}-list"
		aria-label={label}
		aria-activedescendant={open && active >= 0 ? `${uid}-o${active}` : undefined}
		{disabled}
		onclick={() => (open ? close() : openList())}
		onkeydown={onKey}
	>
		<span class:ph={!selected}>{selected?.label ?? placeholder}</span>
		<IconChevron size={18} class="chev" />
	</button>

	{#if open}
		<ul
			id="{uid}-list"
			role="listbox"
			class="options"
			style="left:{pos.left}px; min-width:{pos.width}px; {pos.up ? `bottom:${window.innerHeight - pos.top + 6}px` : `top:${pos.top + 6}px`}"
		>
			{#each options as o, i}
				<li
					id="{uid}-o{i}"
					role="option"
					aria-selected={!o.action && o.value === value}
					aria-disabled={o.disabled}
					class:active={i === active}
					class:action={o.action}
					class:off={o.disabled}
					onpointerenter={() => !o.disabled && (active = i)}
					onclick={() => choose(i)}
				>
					<span>{o.label}</span>
					{#if !o.action && o.value === value}<IconCheck size={16} />{/if}
				</li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	.select {
		position: relative;
		min-width: 0;
	}
	.trigger {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		width: 100%;
		padding: 0.65rem 0.85rem;
		border: 1px solid var(--border);
		border-radius: 0.65rem;
		background: var(--bg);
		color: var(--text);
		font: 500 0.95rem var(--font-ui);
		text-align: left;
		cursor: pointer;
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.08);
	}
	.compact .trigger {
		padding: 0.4rem 0.7rem;
		font-size: 0.88rem;
	}
	.trigger:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 1px;
	}
	.trigger:disabled {
		opacity: 0.55;
		cursor: not-allowed;
	}
	.trigger span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.ph {
		color: var(--muted);
	}
	.trigger :global(.chev) {
		flex: none;
		color: var(--muted);
		transition: transform 140ms ease;
	}
	.trigger[aria-expanded='true'] :global(.chev) {
		transform: rotate(180deg);
	}
	.options {
		position: fixed;
		width: max-content;
		max-width: min(24rem, calc(100vw - 2rem));
		z-index: 1000;
		margin: 0;
		padding: 0.3rem;
		list-style: none;
		max-height: 16rem;
		overflow-y: auto;
		scrollbar-width: thin;
		scrollbar-color: var(--lip) transparent;
		scrollbar-gutter: stable;
		background: var(--card);
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		box-shadow: 0 4px 0 var(--lip);
		animation: drop 120ms ease-out;
	}
	.options li > span {
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.options li {
		white-space: nowrap;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.55rem 0.7rem;
		border-radius: 0.5rem;
		cursor: pointer;
	}
	.options li.active {
		background: var(--secondary);
	}
	.options li[aria-selected='true'] {
		font-weight: 700;
	}
	.options li.off {
		color: var(--muted);
		cursor: not-allowed;
	}
	.options li.action {
		margin-top: 0.3rem;
		border-top: 1px solid var(--border);
		border-radius: 0 0 0.5rem 0.5rem;
		color: var(--primary);
		font-weight: 700;
	}
	@keyframes drop {
		from {
			opacity: 0;
			transform: translateY(-4px);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.options {
			animation: none;
		}
		.trigger :global(.chev) {
			transition: none;
		}
	}
</style>
