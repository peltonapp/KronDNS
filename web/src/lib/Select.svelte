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
	// Set on opening: the first scroll puts the chosen row in the middle of the list.
	let centre = false;
	let pos = $state({ top: 0, bottom: 0, left: 0, width: 0, up: false, max: 256 });
	const GAP = 6;
	const EDGE = 8; // never closer than this to the window edge
	const ROW = 40; // a row, for guessing how tall the list will be before it exists

	const selected = $derived(options.find((o) => !o.action && o.value === value));
	const enabled = (i: number) => !options[i]?.disabled;

	// Opens towards the side with more room and is only ever as tall as that room, so the last
	// row can always be reached (the list is fixed, the page cannot be scrolled to it).
	function place() {
		const r = btn.getBoundingClientRect();
		const below = window.innerHeight - r.bottom - GAP - EDGE;
		const above = r.top - GAP - EDGE;
		const want = Math.min(options.length * ROW + 12, 256);
		const up = below < Math.min(want, 180) && above > below;
		pos = { top: r.bottom, bottom: r.top, left: r.left, width: r.width, up, max: Math.max(96, Math.min(256, up ? above : below)) };
	}
	function openList() {
		if (disabled) return;
		place();
		active = Math.max(0, options.findIndex((o) => !o.action && o.value === value));
		if (!enabled(active)) active = options.findIndex((_, i) => enabled(i));
		open = true;
		centre = true;
	}
	function close() {
		open = false;
		typed = ''; // a finished choice does not carry its letters into the next search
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
	// Type-ahead: letters typed in quick succession form a prefix; pressing the same letter again
	// steps through the options that start with it, like a native select.
	let typed = '';
	let typedAt = 0;
	const TYPING = 700;
	function search(ch: string) {
		const now = Date.now();
		typed = now - typedAt > TYPING ? ch : typed + ch;
		typedAt = now;
		const cycle = typed.length > 1 && [...typed].every((c) => c === typed[0]);
		const needle = cycle ? typed[0] : typed;
		const from = cycle || typed.length === 1 ? active + 1 : Math.max(active, 0);
		for (let n = 0; n < options.length; n++) {
			const i = (from + n + options.length) % options.length;
			if (enabled(i) && options[i].label.toLowerCase().startsWith(needle)) {
				active = i;
				return true;
			}
		}
		return false;
	}
	const typing = () => Date.now() - typedAt <= TYPING && typed !== '';
	const lastEnabled = () => options.findLastIndex((_, i) => enabled(i));
	function onKey(e: KeyboardEvent) {
		if (e.ctrlKey || e.metaKey || e.altKey) return;
		const letter = e.key.length === 1 && (e.key !== ' ' || typing());
		if (!open) {
			if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(e.key) && !letter) {
				e.preventDefault();
				openList();
			} else if (letter) {
				// typing on a closed select opens it on the first match
				e.preventDefault();
				openList();
				search(e.key.toLowerCase());
			}
			return;
		}
		if (letter) {
			e.preventDefault();
			search(e.key.toLowerCase());
			return;
		}
		switch (e.key) {
			case 'ArrowDown': e.preventDefault(); move(1); break;
			case 'ArrowUp': e.preventDefault(); move(-1); break;
			case 'PageDown': e.preventDefault(); active = Math.min(lastEnabled(), active + 6); if (!enabled(active)) move(-1); break;
			case 'PageUp': e.preventDefault(); active = Math.max(0, active - 6); if (!enabled(active)) move(1); break;
			case 'Home': e.preventDefault(); active = options.findIndex((_, i) => enabled(i)); break;
			case 'End': e.preventDefault(); active = lastEnabled(); break;
			case 'Enter': case ' ': e.preventDefault(); choose(active); break;
			case 'Escape': e.preventDefault(); e.stopPropagation(); close(); break; // do not close a dialog behind us
			case 'Tab': close(); break;
		}
	}

	$effect(() => {
		if (!open) return;
		const away = (e: PointerEvent) => {
			const t = e.target as Node;
			if (!btn.contains(t) && !document.getElementById(`${uid}-list`)?.contains(t)) close();
		};
		// The list follows its button while the page or a dialog scrolls or the window changes size
		// (on a phone the address bar alone resizes it). It closes only when the button is gone.
		let frame = 0;
		const follow = (e?: Event) => {
			if (e && document.getElementById(`${uid}-list`)?.contains(e.target as Node)) return; // the list scrolling itself
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(() => {
				const r = btn.getBoundingClientRect();
				if (r.bottom < 0 || r.top > window.innerHeight || !btn.isConnected) close();
				else place();
			});
		};
		window.addEventListener('pointerdown', away, true);
		window.addEventListener('resize', follow);
		window.addEventListener('scroll', follow, true);
		return () => {
			cancelAnimationFrame(frame);
			window.removeEventListener('pointerdown', away, true);
			window.removeEventListener('resize', follow);
			window.removeEventListener('scroll', follow, true);
		};
	});
	// Keep the active row visible by moving the list only, never the page or a dialog behind it.
	$effect(() => {
		if (!open || active < 0) return;
		const ul = document.getElementById(`${uid}-list`);
		const li = document.getElementById(`${uid}-o${active}`);
		if (!ul || !li) return;
		const top = li.offsetTop;
		const bottom = top + li.offsetHeight;
		if (centre) {
			centre = false;
			ul.scrollTop = Math.max(0, top - (ul.clientHeight - li.offsetHeight) / 2);
			// A wide list must not run off the right edge of the window.
			const over = ul.getBoundingClientRect().right - (window.innerWidth - EDGE);
			if (over > 0) pos.left = Math.max(EDGE, pos.left - over);
		} else if (top < ul.scrollTop) ul.scrollTop = Math.max(0, top - 4);
		else if (bottom > ul.scrollTop + ul.clientHeight) ul.scrollTop = bottom - ul.clientHeight + 4;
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
			class:up={pos.up}
			style="left:{pos.left}px; min-width:{pos.width}px; max-height:{pos.max}px; {pos.up ? `bottom:${window.innerHeight - pos.bottom + GAP}px` : `top:${pos.top + GAP}px`}"
			onpointerdown={(e) => e.preventDefault()}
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
					onpointermove={() => !o.disabled && active !== i && (active = i)}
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
		overflow-y: auto;
		scrollbar-width: thin;
		scrollbar-color: var(--lip) transparent;
		scrollbar-gutter: stable;
		overscroll-behavior: contain;
		background: var(--card);
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		box-shadow: 0 4px 0 var(--lip);
		animation: drop 120ms ease-out;
		transform-origin: top center;
	}
	.options.up {
		transform-origin: bottom center;
		animation-name: rise;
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
	@keyframes rise {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
	}
	@media (pointer: coarse) {
		.options li {
			padding-block: 0.8rem;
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
