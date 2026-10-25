<script lang="ts">
	// "Check for updates", what the check found, the update button, and the switch for
	// the daily automatic check. Admins only: the API refuses everyone else and the block
	// then stays out of the way.
	import { api, ApiError } from '#lib/api';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Status from '#lib/Status.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import IconRefresh from '@tabler/icons-svelte/icons/refresh';
	import IconDownload from '@tabler/icons-svelte/icons/download';
	import UpdateModal from './UpdateModal.svelte';

	interface Release { tag: string; version: string; url: string; notes: string; publishedAt: string }
	interface Info {
		current: string;
		dev: boolean;
		latest: Release | null;
		updateAvailable: boolean;
		checkedAt: string | null;
		error?: string;
		canUpdate: boolean;
		autoCheck: boolean;
	}

	let info = $state<Info | null>(null);
	let hidden = $state(false);
	let checking = $state(false);
	let msg = $state('');
	let err = $state('');
	let modal = $state(false);
	const MANUAL = 'docker compose pull && docker compose up -d';

	$effect(() => {
		api<Info>('/api/update')
			.then((i) => (info = i))
			.catch((x) => {
				if (x instanceof ApiError && x.status === 403) hidden = true;
			});
	});

	async function check() {
		checking = true;
		msg = err = '';
		try {
			info = await api<Info>('/api/update/check', { method: 'POST' });
			if (info.error) err = info.error;
			else if (info.updateAvailable) msg = `Version ${info.latest!.version} is available.`;
			else if (info.dev) msg = info.latest ? `Latest release is ${info.latest.tag}. This development build is not updated.` : '';
			else msg = 'You are on the latest version.';
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		} finally {
			checking = false;
		}
	}

	async function setAuto(on: boolean) {
		if (!info) return;
		const before = info.autoCheck;
		info.autoCheck = on;
		try {
			await api('/api/settings/updates', { method: 'PUT', body: { check: on } });
		} catch (x) {
			info.autoCheck = before;
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
</script>

{#if !hidden}
	<section class="upd">
		<div class="about">
			<h2>Updates</h2>
			<p>Look for a newer version and install it from here.</p>
		</div>
		<div class="controls">
			{#if info}
				<div class="ver">
					<div>
						<span class="k">Installed</span>
						<strong class="mono">{info.current}</strong>
						{#if info.dev}<Badge>development build</Badge>{:else if info.updateAvailable}<Badge tone="warn">update available</Badge>{:else if info.latest}<Badge tone="ok">up to date</Badge>{/if}
					</div>
					<Button type="button" variant="secondary" onclick={check} disabled={checking}>
						<IconRefresh size={18} /> {checking ? 'Checking…' : 'Check for updates'}
					</Button>
				</div>

				<Status text={err || msg} tone={err ? 'err' : 'ok'} />

				{#if info.updateAvailable && info.latest}
					<div class="avail">
						<div class="head">
							<strong>{info.latest.tag}</strong>
							{#if info.latest.publishedAt}<small>released {ago(info.latest.publishedAt)}</small>{/if}
						</div>
						{#if info.latest.notes}
							<details>
								<summary>Release notes</summary>
								<pre>{info.latest.notes}</pre>
							</details>
						{/if}
						{#if info.latest.url}<a href={info.latest.url} target="_blank" rel="noopener noreferrer">View the release on GitHub</a>{/if}
						{#if info.canUpdate}
							<div><Button type="button" onclick={() => (modal = true)}><IconDownload size={18} /> Update to {info.latest.tag}</Button></div>
						{:else}
							<p class="hint">
								Automatic updates need the updater service, which this install does not have. Update by hand on the server:
							</p>
							<div class="cmd"><pre>{MANUAL}</pre><CopyButton text={MANUAL} label="Copy command" /></div>
						{/if}
					</div>
				{:else if info.dev}
					<p class="hint">This is a development build, so it is never offered an update. Released versions are.</p>
				{/if}

				<Toggle
					bind:checked={() => info!.autoCheck, setAuto}
					label="Automatically check for updates"
					description="Once a day KronDNS asks GitHub for the latest version number. Nothing else is sent."
				/>
			{:else}
				<p class="hint">Loading…</p>
			{/if}
		</div>
	</section>

	{#if info?.latest}
		<UpdateModal open={modal} release={info.latest} current={info.current} onclose={() => (modal = false)} />
	{/if}
{/if}

<style>
	.ver {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem 1rem;
		flex-wrap: wrap;
	}
	.ver > div:first-child {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	.k {
		color: var(--muted);
	}
	.avail {
		display: grid;
		gap: 0.75rem;
		padding: 1rem;
		border-radius: 0.8rem;
		border: 1px solid var(--primary);
		background: var(--bg);
		min-width: 0;
	}
	.head {
		display: flex;
		align-items: baseline;
		gap: 0.6rem;
	}
	.head small,
	.hint {
		color: var(--muted);
	}
	.hint {
		margin: 0;
		font-size: 0.9rem;
	}
	details summary {
		cursor: pointer;
		font-weight: 600;
	}
	pre {
		margin: 0.5rem 0 0;
		padding: 0.7rem;
		max-height: 14rem;
		overflow: auto;
		border-radius: 0.5rem;
		background: var(--card);
		font: 0.82rem/1.5 var(--font-mono);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.cmd {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}
	.cmd pre {
		flex: 1;
		margin: 0;
	}
	a {
		color: var(--primary);
		font-weight: 600;
	}
</style>
