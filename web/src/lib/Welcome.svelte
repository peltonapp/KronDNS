<script lang="ts">
	// Full-screen welcome shown after the instance or an account is first created.
	// Skipped entirely for users who prefer reduced motion.
	import { onMount } from 'svelte';
	import Button from './Button.svelte';
	import Logo from './Logo.svelte';
	import ShaderAnimation from './ShaderAnimation.svelte';

	let { title, onDone }: { title: string; onDone: () => void } = $props();

	onMount(() => {
		if (matchMedia('(prefers-reduced-motion: reduce)').matches) {
			onDone();
			return;
		}
		const key = (e: KeyboardEvent) => e.key === 'Escape' && onDone();
		window.addEventListener('keydown', key);
		return () => window.removeEventListener('keydown', key);
	});
</script>

<div class="welcome" role="dialog" aria-label="Welcome">
	<ShaderAnimation />
	<div class="content">
		<Logo size={72} />
		<h1>{title}</h1>
		<Button onclick={onDone}>Continue</Button>
	</div>
</div>

<style>
	.welcome {
		position: fixed;
		inset: 0;
		z-index: 100;
		background: #000;
		animation: fade 600ms ease both;
	}
	.content {
		position: relative;
		z-index: 1;
		height: 100%;
		display: grid;
		place-content: center;
		justify-items: center;
		gap: 1.25rem;
		color: #fff;
		text-align: center;
	}
	h1 {
		margin: 0;
		font-size: clamp(1.75rem, 5vw, 3rem);
		text-shadow: 0 2px 0 rgb(0 0 0 / 0.6);
	}
	@keyframes fade {
		from {
			opacity: 0;
		}
	}
</style>
