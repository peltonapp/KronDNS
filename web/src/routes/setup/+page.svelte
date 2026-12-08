<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { fly } from 'svelte/transition';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Logo from '#lib/Logo.svelte';
	import FluidField from '#lib/FluidField.svelte';
	import SetupStep from '#lib/setup/SetupStep.svelte';
	import { check, fieldStep, lines, stepsFor, titles, type Form, type StepId } from '#lib/setup/steps';

	let { data } = $props();

	let f = $state<Form>({
		code: '', username: '', displayName: '', email: '', password: '', confirm: '', gravatar: false,
		instanceName: 'KronDNS', publicUrl: typeof location === 'undefined' ? '' : location.origin,
		useSmtp: false, smtp: { host: '', port: 587, security: 'starttls', username: '', password: '', from: '' },
		stun: (data.defaults?.ipSources.stun ?? []).join('\n'),
		https: (data.defaults?.ipSources.https ?? []).join('\n'),
		updateCheck: false, backups: true
	});

	const steps = $derived(stepsFor(f));
	let step = $state<StepId>('code');
	const idx = $derived(steps.indexOf(step));
	// The background is on for the whole wizard and fades out slowly on the final overview.
	const fluid = $derived(step === 'review' ? 0 : 1);
	let dir = $state(1);
	let error = $state('');
	let errorField = $state('');
	let busy = $state(false);

	const reduced = typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches;
	const dur = reduced ? 0 : 260;

	function fail(msg: string, field = '') {
		error = msg;
		errorField = field;
	}
	function go(to: StepId, d: number) {
		error = '';
		errorField = '';
		dir = d;
		step = to;
	}
	const focusFirst = (node: HTMLElement) => {
		node.querySelector<HTMLElement>('input:not([disabled]), textarea, select')?.focus({ preventScroll: true });
	};

	async function verify() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/verify', { body: { code: f.code } });
			go('username', 1);
		} catch (e) {
			fail(e instanceof ApiError ? e.message : 'Could not reach the server');
		} finally {
			busy = false;
		}
	}

	function next() {
		if (step === 'code') return verify();
		const problem = check(step, f);
		if (problem) return fail(problem.msg, problem.field);
		if (step === 'email' && !f.email.trim()) f.gravatar = false;
		go(steps[idx + 1], 1);
	}
	const back = () => go(steps[idx - 1], -1);

	async function finish() {
		busy = true;
		error = '';
		try {
			await api('/api/setup/complete', {
				body: {
					username: f.username, email: f.email.trim(), displayName: f.displayName, password: f.password,
					gravatar: f.gravatar && !!f.email.trim(), instanceName: f.instanceName, publicUrl: f.publicUrl,
					updateCheck: f.updateCheck, backups: f.backups,
					smtp: f.useSmtp ? { ...f.smtp, port: Number(f.smtp.port) } : null,
					ipSources: { stun: lines(f.stun), https: lines(f.https) }
				}
			});
			await invalidateAll();
			await goto('/');
		} catch (e) {
			if (e instanceof ApiError) {
				const target = e.field && fieldStep[e.field];
				if (target && steps.includes(target)) {
					go(target, -1);
					fail(e.message, e.field);
				} else fail(e.message);
			} else fail('Could not reach the server');
		} finally {
			busy = false;
		}
	}

	const err = (...fields: string[]) => (fields.includes(errorField) ? error : '');
</script>

<FluidField level={fluid} fadeSeconds={2.6} />

<main>
	<Card>
		<div class="shellcard">
			<div class="head">
				<Logo size={40} />
				<span class="eyebrow">Step {idx + 1} of {steps.length}</span>
			</div>
			<div class="bar" aria-hidden="true"><span style="width: {((idx + 1) / steps.length) * 100}%"></span></div>

			<form
				onsubmit={(e) => {
					e.preventDefault();
					if (step === 'review') finish();
					else next();
				}}
				onkeydown={(e) => {
					// Enter adds a line in the multi-line steps; Ctrl/Cmd+Enter continues.
					if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) e.currentTarget.requestSubmit();
				}}
			>
				<!-- Every step lives in the same grid cell, so the card never changes size
				     and the outgoing and incoming steps overlap while they slide. -->
				<div class="stage">
					{#key step}
						<div
							class="slide"
							use:focusFirst
							in:fly={{ x: dir * 56, duration: dur }}
							out:fly={{ x: dir * -56, duration: dur }}
						>
							<h1>{titles[step]}</h1>

							<SetupStep {step} bind:f {err} {busy} {error} />
						</div>
					{/key}
				</div>

				<div class="nav">
					{#if idx > 1}<Button type="button" variant="secondary" onclick={back} disabled={busy}>Back</Button>{/if}
					<Button type="submit" disabled={busy}>
						{step === 'review' ? 'Finish setup' : step === 'code' ? 'Verify code' : step === 'smtp' && !f.useSmtp ? 'Skip' : 'Next'}
					</Button>
				</div>
			</form>
		</div>
	</Card>
</main>

<style>
	main {
		position: relative;
		z-index: 1;
		display: grid;
		place-items: center;
		min-height: 100vh;
		padding: 1.5rem;
		overflow-x: hidden;
	}
	main :global(.card) {
		width: min(100%, 32rem);
	}
	/* Fixed height: the card is the same size on every step. */
	.shellcard {
		display: grid;
		grid-template-rows: auto auto 1fr;
		gap: 1rem;
		height: min(35rem, calc(100vh - 6rem));
		min-height: 26rem;
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}
	.eyebrow {
		color: var(--muted);
		font-size: 0.85rem;
	}
	.bar {
		height: 0.5rem;
		border-radius: 1rem;
		background: var(--bg);
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		background: var(--primary);
		border-radius: 1rem;
		transition: width 260ms ease;
	}
	form {
		display: grid;
		grid-template-rows: 1fr auto;
		gap: 1rem;
		min-height: 0;
	}
	.stage {
		display: grid;
		overflow: hidden;
		min-height: 0;
		/* room for focus rings: the scroll container (.slide) would otherwise clip them */
		margin: -8px;
		padding: 8px;
	}
	.slide {
		margin: -4px;
		padding: 4px;
		grid-area: 1 / 1;
		display: grid;
		align-content: start;
		gap: 1rem;
		min-width: 0;
		overflow-y: auto;
	}
	h1 {
		margin: 0;
		font-size: 1.5rem;
	}
	.nav {
		display: flex;
		gap: 0.75rem;
		justify-content: flex-end;
		padding-bottom: 4px;
	}
</style>
