<script lang="ts">
	import '@fontsource-variable/plus-jakarta-sans';
	import '@fontsource-variable/jetbrains-mono';
	import '../app.css';
	import ConfirmHost from '$lib/ConfirmHost.svelte';
	let { children } = $props();
</script>

{@render children()}
<ConfirmHost />
