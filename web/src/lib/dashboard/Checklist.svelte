<script lang="ts">
	// The first-steps card: credential, host, first update. It disappears once everything
	// is done; if the last step completes while you watch, it says so for a moment first.
	// It can also be closed, and that is remembered in this browser for this account.
	import { page } from '$app/state';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import IconCheck from '@tabler/icons-svelte/icons/check';
	import IconX from '@tabler/icons-svelte/icons/x';

	let { credentials, hosts, recordsOk }: { credentials: number; hosts: number; recordsOk: number } = $props();

	const steps = $derived([
		{ done: credentials > 0, title: 'Create a credential', text: 'Give KronDNS access to your DNS provider. It is checked right away and stored encrypted.', action: 'Create credential', href: '/providers?add=1' },
		{ done: hosts > 0, title: 'Add your first host', text: 'Enter the domain and choose where its address comes from.', action: 'Add host', href: '/hosts?add=1' },
		{ done: recordsOk > 0, title: 'See the first update land', text: 'Once an address is known, KronDNS writes the record. This step completes by itself.', action: '', href: '' }
	]);
	const doneCount = $derived(steps.filter((x) => x.done).length);
	const allDone = $derived(doneCount === steps.length);
	const firstOpen = $derived(steps.findIndex((x) => !x.done));

	const key = $derived(`krondns.checklist.closed.${page.data.user?.id ?? 0}`);
	let closed = $state(false);
	$effect(() => {
		try {
			closed = localStorage.getItem(key) === '1';
		} catch {
			// private mode: the card simply stays until the page is left
		}
	});
	function setClosed(v: boolean) {
		closed = v;
		try {
			if (v) localStorage.setItem(key, '1');
			else localStorage.removeItem(key);
		} catch {
			// not remembered, still closed for now
		}
	}

	let sawIncomplete = $state(false);
	let celebrate = $state(false);
	$effect(() => {
		if (!allDone) sawIncomplete = true;
		else if (sawIncomplete && !celebrate) {
			celebrate = true;
			setTimeout(() => (celebrate = false), 7000);
			sawIncomplete = false;
		}
	});
</script>

{#if closed && !allDone}
	<p class="reopen"><button type="button" onclick={() => setClosed(false)}>Show the setup steps again</button></p>
{:else if !allDone || celebrate}
	<div class="gap"><Card>
		<div class="chk">
			<div class="chk-head">
				<h2>{allDone ? "You're all set" : "Let's get your first domain online"}</h2>
				<span class="count">{doneCount} of {steps.length}</span>
				<button type="button" class="x" aria-label="Close the setup steps" title="Close" onclick={() => setClosed(true)}><IconX size={18} /></button>
			</div>
			<div class="prog" role="progressbar" aria-label="Setup progress" aria-valuemin="0" aria-valuemax={steps.length} aria-valuenow={doneCount}>
				<span style="width: {(doneCount / steps.length) * 100}%"></span>
			</div>
			<ol class="steps">
				{#each steps as st, i}
					<li class:done={st.done} class:current={i === firstOpen}>
						<span class="dot" aria-hidden="true">{#if st.done}<IconCheck size={16} stroke={3} />{:else}{i + 1}{/if}</span>
						<div class="stxt">
							<strong>{st.title}</strong>
							<small>{st.done ? 'Done' : st.text}</small>
						</div>
						{#if !st.done && st.action}
							<Button variant={i === firstOpen ? 'primary' : 'secondary'} href={st.href}>{st.action}</Button>
						{:else if !st.done}
							<span class="wait">{firstOpen === i ? 'Waiting…' : ''}</span>
						{/if}
					</li>
				{/each}
			</ol>
		</div>
	</Card></div>
{/if}

<style>
	.gap {
		margin-bottom: 1rem;
	}
	h2 {
		margin: 0 0 0.25rem;
		font-size: 1.1rem;
	}
	.chk {
		display: grid;
		gap: 0.9rem;
	}
	.chk-head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		gap: 1rem;
	}
	.chk-head h2 {
		margin: 0;
	}
	.chk-head .count {
		margin-left: auto;
	}
	.x {
		display: grid;
		place-items: center;
		align-self: center;
		padding: 0.3rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.x:hover {
		background: var(--secondary);
		color: var(--text);
	}
	.reopen {
		margin: 0;
		font-size: 0.85rem;
	}
	.reopen button {
		padding: 0;
		border: 0;
		background: none;
		color: var(--muted);
		text-decoration: underline;
		text-underline-offset: 3px;
		cursor: pointer;
		font: inherit;
	}
	.reopen button:hover {
		color: var(--text);
	}
	.count {
		color: var(--muted);
		font-weight: 700;
		font-size: 0.9rem;
	}
	.prog {
		height: 0.6rem;
		border-radius: 1rem;
		background: var(--bg);
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
		overflow: hidden;
	}
	.prog span {
		display: block;
		height: 100%;
		border-radius: 1rem;
		background: var(--primary);
		transition: width 500ms cubic-bezier(0.4, 0, 0.2, 1);
	}
	.steps {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 0.9rem;
		padding: 0.75rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--bg);
		flex-wrap: wrap;
		transition: opacity 200ms ease;
	}
	.steps li:not(.done):not(.current) {
		opacity: 0.75;
	}
	.steps li.current {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.dot {
		display: grid;
		place-items: center;
		flex: none;
		width: 1.8rem;
		height: 1.8rem;
		border-radius: 50%;
		border: 2px solid var(--border);
		font-weight: 800;
		font-size: 0.85rem;
		color: var(--muted);
		transition: background 250ms ease, border-color 250ms ease;
	}
	li.current .dot {
		border-color: var(--primary);
		color: var(--primary);
	}
	li.done .dot {
		background: var(--ok-solid);
		border-color: var(--ok-solid);
		color: white;
	}
	.stxt {
		display: grid;
		flex: 1;
		min-width: 12rem;
	}
	.stxt small {
		color: var(--muted);
	}
	li.done .stxt strong {
		text-decoration: line-through;
		text-decoration-color: var(--muted);
	}
	.wait {
		color: var(--muted);
		font-weight: 600;
		font-size: 0.9rem;
	}
	@media (prefers-reduced-motion: reduce) {
		.prog span,
		.dot,
		.steps li {
			transition: none;
		}
	}
</style>
