<script lang="ts">
	// Runs the update through the updater service and shows each stage with its own
	// progress bar. The app restarts in the middle, so the last stage polls until the
	// new version answers, then reloads the page.
	import Button from '#lib/Button.svelte';
	import Modal from '#lib/Modal.svelte';
	import IconCheck from '@tabler/icons-svelte/icons/check';
	import IconX from '@tabler/icons-svelte/icons/x';

	let { open, release, current, onclose }: { open: boolean; release: { tag: string; version: string }; current: string; onclose: () => void } = $props();

	type Step = 'backup' | 'download' | 'restart' | 'wait';
	type Status = 'pending' | 'active' | 'done' | 'failed';
	let phase = $state<'confirm' | 'running' | 'failed' | 'finished'>('confirm');
	let steps = $state<Record<Step, Status>>({ backup: 'pending', download: 'pending', restart: 'pending', wait: 'pending' });
	let percent = $state(0);
	let error = $state('');

	const LABELS: { id: Step; label: string; hint: string }[] = [
		{ id: 'backup', label: 'Back up your data', hint: 'A restore point, in case the new version misbehaves.' },
		{ id: 'download', label: 'Download the new version', hint: 'Pulling the image from the registry.' },
		{ id: 'restart', label: 'Restart KronDNS', hint: 'The page is unavailable for a moment.' },
		{ id: 'wait', label: 'Wait for the new version', hint: 'Checking that it came back up.' }
	];

	// The dialog cannot be dismissed while an update runs: closing it would hide the only
	// place that shows whether it worked.
	const close = () => {
		if (phase !== 'running') onclose();
	};
	$effect(() => {
		if (open) reset();
	});
	function reset() {
		phase = 'confirm';
		steps = { backup: 'pending', download: 'pending', restart: 'pending', wait: 'pending' };
		percent = 0;
		error = '';
	}

	function fail(msg: string) {
		error = msg;
		phase = 'failed';
		for (const k of Object.keys(steps) as Step[]) if (steps[k] === 'active') steps[k] = 'failed';
	}

	async function start() {
		phase = 'running';
		steps.backup = 'active';
		let resp: Response;
		try {
			resp = await fetch('/api/update/apply', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ tag: release.tag })
			});
		} catch {
			return fail('Could not reach KronDNS.');
		}
		if (!resp.ok || !resp.body) {
			const data = await resp.json().catch(() => ({}));
			return fail(data.error ?? `The update could not be started (${resp.status}).`);
		}

		// One JSON object per line: {stage: pull|recreate|done|error, percent?, message?}.
		let finished = false;
		try {
			const reader = resp.body.pipeThrough(new TextDecoderStream()).getReader();
			let buf = '';
			for (;;) {
				const { value, done } = await reader.read();
				if (value) buf += value;
				let nl: number;
				while ((nl = buf.indexOf('\n')) >= 0) {
					const line = buf.slice(0, nl).trim();
					buf = buf.slice(nl + 1);
					if (!line) continue;
					let ev: { stage: string; percent?: number; message?: string };
					try {
						ev = JSON.parse(line);
					} catch {
						continue;
					}
					if (ev.stage === 'backup') steps.backup = 'active';
					else if (ev.stage === 'backup-done') steps.backup = 'done';
					else if (ev.stage === 'pull') {
						steps.backup = 'done';
						steps.download = 'active';
						percent = Math.max(percent, ev.percent ?? 0);
					}
					else if (ev.stage === 'recreate') {
						percent = 100;
						steps.download = 'done';
						steps.restart = 'active';
					} else if (ev.stage === 'done') finished = true;
					else if (ev.stage === 'error') return fail(ev.message || 'The update failed.');
				}
				if (done) break;
			}
		} catch {
			// The connection is cut when this very container is replaced. That is expected
			// once the restart began; the polling below finds out whether it worked.
		}
		if (steps.download !== 'done' && steps.restart === 'pending') return fail('The updater stopped before the download finished.');
		steps.restart = 'done';
		steps.wait = 'active';
		void finished;
		await waitForVersion();
	}

	async function waitForVersion() {
		const deadline = Date.now() + 3 * 60_000;
		while (Date.now() < deadline) {
			await new Promise((r) => setTimeout(r, 1500));
			try {
				const r = await fetch('/api/about', { cache: 'no-store' });
				if (r.ok && (await r.json()).version === release.version) {
					steps.wait = 'done';
					phase = 'finished';
					setTimeout(() => location.reload(), 1200);
					return;
				}
			} catch {
				// still restarting
			}
		}
		fail('KronDNS did not come back with the new version within three minutes. Check the logs with “docker compose logs krondns”.');
	}
</script>

<Modal {open} title="Update to {release.tag}" onclose={close}>
	{#if phase === 'confirm'}
		<p class="lead">
			KronDNS {current} will be replaced by {release.version}. Your data and settings are kept. It restarts, so DNS updates
			pause for a short moment and this page reloads by itself.
		</p>
	{:else}
		<ol class="steps">
			{#each LABELS as s}
				{@const st = steps[s.id]}
				<li class={st}>
					<span class="mark" aria-hidden="true">
						{#if st === 'done'}<IconCheck size={16} stroke={3} />{:else if st === 'failed'}<IconX size={16} stroke={3} />{:else if st === 'active'}<span class="spin"></span>{/if}
					</span>
					<div class="what">
						<strong>{s.label}</strong>
						<small>{s.hint}</small>
						{#if st !== 'pending'}
							<div
								class="bar"
								class:indet={st === 'active' && s.id !== 'download'}
								role="progressbar"
								aria-label={s.label}
								aria-valuemin="0"
								aria-valuemax="100"
								aria-valuenow={s.id === 'download' ? Math.round(percent) : st === 'done' ? 100 : undefined}
							>
								<span style="width: {s.id === 'download' ? percent : st === 'done' ? 100 : 40}%"></span>
							</div>
						{/if}
					</div>
					{#if s.id === 'download' && st !== 'pending'}<span class="pct">{Math.round(st === 'done' ? 100 : percent)}%</span>{/if}
				</li>
			{/each}
		</ol>
		<p class="note" role="status">
			{#if phase === 'finished'}Updated to {release.version}. Reloading…{:else if phase === 'running'}Please keep this window open.{/if}
		</p>
		{#if phase === 'failed'}<p class="err" role="alert">{error}</p>{/if}
	{/if}

	{#snippet footer()}
		{#if phase === 'confirm'}
			<Button type="button" variant="secondary" onclick={onclose}>Cancel</Button>
			<Button type="button" onclick={start}>Update now</Button>
		{:else if phase === 'failed'}
			<Button type="button" variant="secondary" onclick={onclose}>Close</Button>
			<Button type="button" onclick={reset}>Try again</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.steps {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 1rem;
	}
	li {
		display: grid;
		grid-template-columns: 1.6rem 1fr auto;
		gap: 0.75rem;
		align-items: start;
	}
	.mark {
		display: grid;
		place-items: center;
		width: 1.6rem;
		height: 1.6rem;
		border-radius: 50%;
		border: 2px solid var(--border);
		color: white;
	}
	.done .mark {
		background: var(--ok-solid);
		border-color: var(--ok-solid);
	}
	.failed .mark {
		background: var(--danger);
		border-color: var(--danger);
	}
	.active .mark {
		border-color: var(--primary);
	}
	.pending {
		opacity: 0.55;
	}
	.spin {
		width: 0.8rem;
		height: 0.8rem;
		border-radius: 50%;
		border: 2px solid var(--primary);
		border-top-color: transparent;
		animation: spin 800ms linear infinite;
	}
	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
	.what {
		display: grid;
		gap: 0.15rem;
		min-width: 0;
	}
	.what small {
		color: var(--muted);
	}
	.pct {
		font: 600 0.85rem var(--font-mono);
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.bar {
		margin-top: 0.4rem;
		height: 0.55rem;
		border-radius: 0.3rem;
		background: var(--secondary);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		border-radius: 0.3rem;
		background: var(--primary);
		transition: width 250ms ease;
	}
	.done .bar span {
		background: var(--ok-solid);
	}
	.failed .bar span {
		background: var(--danger);
	}
	.bar.indet span {
		width: 35% !important;
		animation: slide 1.1s ease-in-out infinite alternate;
	}
	@keyframes slide {
		from {
			transform: translateX(0);
		}
		to {
			transform: translateX(185%);
		}
	}
	.note {
		margin: 1rem 0 0;
		min-height: 1.4em;
		color: var(--muted);
		font-weight: 600;
	}
	.err {
		margin: 0.25rem 0 0;
		color: var(--danger);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	@media (prefers-reduced-motion: reduce) {
		.spin,
		.bar.indet span {
			animation: none;
		}
		.bar span {
			transition: none;
		}
	}
</style>
