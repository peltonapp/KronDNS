<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import BulkBar from '#lib/BulkBar.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Check from '#lib/Check.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import Field from '#lib/Field.svelte';
	import ListShell from '#lib/ListShell.svelte';
	import Loader from '#lib/Loader.svelte';
	import Modal from '#lib/Modal.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import Status from '#lib/Status.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import { Selection } from '#lib/selection.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import IconKey from '@tabler/icons-svelte/icons/key';
	import IconPlus from '@tabler/icons-svelte/icons/plus';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	const pg = new Pagination('tokens');
	const sel = new Selection<number>();

	interface Tok { id: number; prefix: string; label: string; createdAt: string; lastUsedAt?: string; revoked: boolean }
	let tokens = $state<Tok[] | null>(null);
	let loadErr = $state('');
	let bulkMsg = $state('');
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

	// Revoked tokens stay in the list as history, but there is nothing left to do to them.
	const live = $derived((tokens ?? []).filter((t) => !t.revoked));
	const liveIds = $derived(live.map((t) => t.id));
	const pageIds = $derived(pg.slice(tokens ?? []).filter((t) => !t.revoked).map((t) => t.id));
	$effect(() => {
		sel.prune(liveIds);
	});

	// --- create ---------------------------------------------------------------
	let open = $state(false);
	let label = $state('');
	let fresh = $state<string | null>(null);
	let err = $state('');
	function openCreate() {
		label = '';
		fresh = null;
		err = '';
		open = true;
	}
	async function create(e: Event) {
		e.preventDefault();
		err = '';
		try {
			const r = await api<{ token: string }>('/api/api-tokens', { body: { label } });
			fresh = r.token;
			pg.page = 1;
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

<div class="top">
	<h1>Tokens</h1>
	<div class="tools">
		<Button onclick={openCreate}><IconPlus size={18} /> Create token</Button>
	</div>
</div>
<p class="lead">
	A token lets a script or a router ask KronDNS to look up your address again and update your domains, without your
	password. It can do only that, and you can revoke it at any time.
</p>

{#if loadErr}<p class="err" role="alert">{loadErr}</p>{/if}

{#if tokens === null}
	<Loader text="Loading…" />
{:else if tokens.length === 0}
	<EmptyState icon={IconKey} title="No tokens yet" text="Create a token, then call the webhook with it from a script, a cron job or your router." action="Create your first token" onclick={openCreate} />
{:else}
	<SelectHeader {sel} page={pageIds} all={liveIds} noun="tokens" />
	<ListShell {pg} total={tokens.length} cols="1.2rem 10.5rem minmax(0, 1fr) 9rem 2.6rem" heads={['', 'Token', 'Label', 'Last used', '']} noun="tokens" rowRem={3.6}>
		{#each pg.slice(tokens) as t (t.id)}
			<li class:on={sel.has(t.id)}>
				{#if t.revoked}<span class="nocheck" aria-hidden="true"></span>{:else}<Check label="Select token {t.prefix}" checked={sel.has(t.id)} onclick={(e) => sel.click(t.id, liveIds, e.shiftKey)} />{/if}
				<strong class="mono">{t.prefix}</strong>
				<span class="label">{t.label || 'no label'}</span>
				<span class="used">{t.lastUsedAt ? ago(t.lastUsedAt) : 'never'}</span>
				<div class="act">
					{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
						<button class="icon" aria-label="Revoke {t.prefix}" title="Revoke" onclick={() => revoke(t)}><IconTrash size={18} /></button>
					{/if}
				</div>
			</li>
		{/each}
	</ListShell>
	<Status text={bulkMsg} />
	<BulkBar count={sel.count} noun={sel.count === 1 ? 'token selected' : 'tokens selected'} onclear={() => sel.clear()}>
		<Button type="button" variant="danger" onclick={revokeSelected}><IconTrash size={18} /> Revoke</Button>
	</BulkBar>
{/if}

<h2>Using the webhook</h2>
<Card>
	<div class="inner">
		<div>
			<p class="h">All domains</p>
			<div class="cmd"><pre>{all}</pre><CopyButton text={all} label="Copy command" /></div>
		</div>
		<div>
			<p class="h">Only some domains</p>
			<div class="cmd"><pre>{some}</pre><CopyButton text={some} label="Copy command" /></div>
		</div>
		<p class="sub">
			The reply lists each domain with its address and how many records were queued, plus any names it did not recognise.
			Domains that are already correct are left untouched at your provider. Calls are limited to one every few seconds.
		</p>
		<p class="sub">
			Each host also has its own token (on the Hosts page) that <em>reports</em> an address. That is a different token: it
			can only update that one host, and cannot trigger anything.
		</p>
	</div>
</Card>

<Modal {open} title={fresh ? 'Token created' : 'Create token'} onclose={() => (open = false)}>
	{#if fresh}
		<p class="sub"><strong>Copy it now. It is shown only once.</strong></p>
		<div class="code"><code>{fresh}</code> <CopyButton text={fresh} label="Copy token" /></div>
	{:else}
		<form id="newtoken" onsubmit={create}>
			<Field label="Label (optional)" hint="What it is used for, e.g. router." error={err}>
				<input class="input" bind:value={label} maxlength="64" />
			</Field>
		</form>
	{/if}
	{#snippet footer()}
		{#if fresh}
			<Button type="button" onclick={() => (open = false)}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={() => (open = false)}>Cancel</Button>
			<Button type="submit" form="newtoken">Create token</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1,
	h2 {
		margin: 0;
	}
	h2 {
		margin-top: 2rem;
		margin-bottom: 0.75rem;
		font-size: 1.1rem;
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
	.nocheck {
		width: 1.2rem;
	}
	.label {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.used {
		color: var(--muted);
		font-size: 0.9rem;
	}
	.act {
		display: flex;
		justify-content: flex-end;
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
	@media (max-width: 640px) {
		.label {
			flex: 1;
			white-space: normal;
		}
	}
</style>
