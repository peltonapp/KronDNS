<script lang="ts">
	import Status from '#lib/Status.svelte';
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { Selection } from '#lib/selection.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import Pager from '#lib/Pager.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Field from '#lib/Field.svelte';
	import Loader from '#lib/Loader.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	const pg = new Pagination('tokens');
	const sel = new Selection<number>();
	let bulkMsg = $state('');

	interface Tok { id: number; prefix: string; label: string; createdAt: string; lastUsedAt?: string; revoked: boolean }
	let tokens = $state<Tok[] | null>(null);
	let label = $state('');
	let fresh = $state<string | null>(null);
	let err = $state('');
	let loadErr = $state('');
	const origin = typeof location === 'undefined' ? '' : location.origin;

	async function load() {
		try {
			tokens = await api<Tok[]>('/api/api-tokens');
		} catch (x) {
			loadErr = x instanceof ApiError ? x.message : 'Could not reach the server';
			tokens = [];
		}
	}
	$effect(() => {
		load();
	});

	async function create(e: Event) {
		e.preventDefault();
		err = '';
		try {
			const r = await api<{ token: string }>('/api/api-tokens', { body: { label } });
			fresh = r.token;
			label = '';
			await load();
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
	async function revoke(t: Tok) {
		if (!(await confirmDialog({ title: `Revoke token ${t.prefix}?`, message: 'Anything calling the webhook with it stops working.', confirmLabel: 'Revoke', danger: true }))) return;
		await api(`/api/api-tokens/${t.id}`, { method: 'DELETE' });
		await load();
	}

	// Revoked tokens are history, not something to act on again.
	const live = $derived((tokens ?? []).filter((t) => !t.revoked));
	const order = $derived((tokens ?? []).map((t) => t.id));
	const pageIds = $derived(pg.slice(tokens ?? []).filter((t) => !t.revoked).map((t) => t.id));
	$effect(() => {
		sel.prune(live.map((t) => t.id));
	});
	async function revokeSelected() {
		const picked = live.filter((t) => sel.has(t.id));
		if (!(await confirmDialog({
			title: `Revoke ${picked.length} token${picked.length === 1 ? '' : 's'}?`,
			message: 'Anything calling the webhook with them stops working.', confirmLabel: `Revoke ${picked.length}`, danger: true
		}))) return;
		const r = await runBulk(picked, (t) => api(`/api/api-tokens/${t.id}`, { method: 'DELETE' }));
		bulkMsg = summarize('revoked', r);
		sel.clear();
		await load();
	}

	const tok = $derived(fresh ?? '<token>');
	const all = $derived(`curl -fsS -X POST -H "Authorization: Bearer ${tok}" ${origin}/trigger`);
	const some = $derived(`curl -fsS -X POST -H "Authorization: Bearer ${tok}" "${origin}/trigger?hosts=home.example.com,nas.example.com"`);
</script>

<svelte:head><title>Tokens · KronDNS</title></svelte:head>

<h1>Tokens</h1>
<p class="lead">
	Tokens let scripts and devices talk to KronDNS without your password. They can only do the one thing described here, and
	you can revoke them at any time.
</p>

{#if loadErr}<p class="err" role="alert">{loadErr}</p>{/if}

<div class="stack">
	<Card>
		<div class="inner">
			<div>
				<h2>Trigger webhook</h2>
				<p class="sub">
					Call it to make KronDNS look up your public address again and re-apply it to your domains right now, instead
					of waiting for the next check. Use it from a router script, a cron job, or a “my connection just reconnected”
					hook. Without arguments it covers all your domains; name some to limit it. Domains that are already correct
					are left untouched at your provider.
				</p>
			</div>

			{#if tokens === null}
				<Loader text="Loading…" />
			{:else if tokens.length === 0}
				<p class="sub">No tokens yet. Create one below, then use it in the commands further down.</p>
			{:else}
				<SelectHeader {sel} page={pageIds} all={live.map((t) => t.id)} noun="tokens" />
				<ul class="list">
					{#each pg.slice(tokens) as t (t.id)}
						<li class:on={sel.has(t.id)}>
							{#if t.revoked}<span class="nocheck" aria-hidden="true"></span>{:else}<Check label="Select token {t.prefix}" checked={sel.has(t.id)} onclick={(e) => sel.click(t.id, live.map((x) => x.id), e.shiftKey)} />{/if}
							<div class="info">
								<strong class="mono">{t.prefix}</strong>
								<small>{t.label || 'no label'} · {t.lastUsedAt ? `used ${ago(t.lastUsedAt)}` : 'never used'}</small>
							</div>
							{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
								<button class="icon" aria-label="Revoke {t.prefix}" title="Revoke" onclick={() => revoke(t)}><IconTrash size={18} /></button>
							{/if}
						</li>
					{/each}
				</ul>
				<Pager {pg} total={tokens.length} noun="tokens" />
				<Status text={bulkMsg} />
				<BulkBar count={sel.count} noun={sel.count === 1 ? 'token selected' : 'tokens selected'} onclear={() => sel.clear()}>
					<Button type="button" variant="danger" onclick={revokeSelected}><IconTrash size={18} /> Revoke</Button>
				</BulkBar>
			{/if}

			<form class="inline" onsubmit={create}>
				<Field label="New token" error={err}>
					<input class="input" placeholder="Label, e.g. router" bind:value={label} maxlength="64" />
				</Field>
				<Button type="submit">Create token</Button>
			</form>

			{#if fresh}
				<div class="fresh">
					<p><strong>Copy this now. It is shown only once.</strong></p>
					<div class="code"><code>{fresh}</code> <CopyButton text={fresh} label="Copy token" /></div>
				</div>
			{/if}
		</div>
	</Card>

	<Card>
		<div class="inner">
			<h2>Using it</h2>
			<div>
				<p class="h">All domains</p>
				<div class="cmd"><pre>{all}</pre><CopyButton text={all} label="Copy command" /></div>
			</div>
			<div>
				<p class="h">Only some domains</p>
				<div class="cmd"><pre>{some}</pre><CopyButton text={some} label="Copy command" /></div>
			</div>
			<p class="sub">
				The reply lists each domain with its address and how many records were queued, plus any names it did not
				recognise. Calls are limited to one every few seconds.
			</p>
			<p class="sub">
				Each host also has its own token (on the Hosts page) that <em>reports</em> an address. That is a different
				token: it can only update that one host, and cannot trigger anything.
			</p>
		</div>
	</Card>
</div>

<style>
	h1,
	h2 {
		margin: 0;
	}
	h2 {
		font-size: 1.1rem;
		margin-bottom: 0.35rem;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
		max-width: 46rem;
	}
	.err {
		color: var(--danger);
		font-weight: 600;
	}
	.stack {
		display: grid;
		gap: 1.25rem;
		max-width: 48rem;
	}
	.inner {
		display: grid;
		gap: 1.1rem;
		min-width: 0;
	}
	.sub {
		margin: 0;
		color: var(--muted);
		font-size: 0.9rem;
	}
	.list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.list li {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.75rem 0.9rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
	}
	.list li.on {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.nocheck {
		width: 1.2rem;
		flex: none;
	}
	.info {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	.info small {
		color: var(--muted);
	}
	.inline {
		display: flex;
		gap: 0.6rem;
		align-items: start;
	}
	.inline :global(.field) {
		flex: 1;
	}
	.inline :global(.btn) {
		white-space: nowrap;
		margin-top: 1.7rem;
	}
	.fresh {
		padding: 0.9rem;
		border-radius: 0.7rem;
		background: var(--bg);
		border: 1px solid var(--border);
		min-width: 0;
	}
	.fresh p {
		margin: 0 0 0.5rem;
	}
	.code,
	.cmd {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}
	code,
	pre {
		font-family: var(--font-mono);
		font-size: 0.85rem;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
		min-width: 0;
	}
	pre {
		flex: 1;
		margin: 0;
		padding: 0.6rem 0.7rem;
		border-radius: 0.5rem;
		background: var(--bg);
		border: 1px solid var(--border);
	}
	.h {
		margin: 0 0 0.35rem;
		font-weight: 700;
		font-size: 0.9rem;
	}
	.icon {
		display: grid;
		place-items: center;
		padding: 0.45rem;
		border: 0;
		border-radius: 0.5rem;
		background: transparent;
		color: var(--muted);
		cursor: pointer;
	}
	.icon:hover {
		background: var(--secondary);
		color: var(--danger);
	}
	@media (max-width: 560px) {
		.inline {
			flex-direction: column;
			align-items: stretch;
		}
		.inline :global(.btn) {
			margin-top: 0;
			justify-content: center;
		}
	}
</style>
