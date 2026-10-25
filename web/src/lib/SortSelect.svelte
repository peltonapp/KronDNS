<script lang="ts">
	import Select, { type Option } from './Select.svelte';

	// A compact "Sort by" control whose choice is remembered per page.
	let { key, options, value = $bindable('') }: { key: string; options: Option[]; value?: string } = $props();

	$effect(() => {
		if (value && options.some((o) => o.value === value)) return; // a remembered order that no longer exists falls back
		let saved = '';
		try {
			saved = localStorage.getItem(`krondns.sort.${key}`) ?? '';
		} catch {}
		value = options.some((o) => o.value === saved) ? saved : String(options[0].value);
	});
	function remember(v: string | number) {
		try {
			localStorage.setItem(`krondns.sort.${key}`, String(v));
		} catch {}
	}
</script>

<div class="sort">
	<span>Sort by</span>
	<Select bind:value {options} compact label="Sort by" onselect={remember} />
</div>

<style>
	.sort {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--muted);
		font-size: 0.88rem;
		font-weight: 600;
	}
	.sort :global(.select) {
		min-width: 11rem;
	}
</style>
