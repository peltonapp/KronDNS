<script lang="ts">
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import EmptyState from '#lib/EmptyState.svelte';
	import ListShell from '#lib/ListShell.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import IconDatabase from '@tabler/icons-svelte/icons/database-export';
	import IconUpload from '@tabler/icons-svelte/icons/upload';
	import IconDownload from '@tabler/icons-svelte/icons/download';
	import IconRestore from '@tabler/icons-svelte/icons/history';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Backup {
		name: string;
		kind: 'auto' | 'manual' | 'pre-restore' | 'pre-update' | 'uploaded';
		createdAt: string;
		size: number;
		version?: string;
		keyMatch?: boolean;
		problem?: string;
	}
	interface State {
		enabled: boolean;
		keep: number;
		dir: string;
		nextRun?: string;
		/** How many backups exist, whatever the search shows. */
		all: number;
	}

	// The list pages on the server; the answer also carries the backup settings.
	const list = new ServerList<Backup, string>('backups', '/api/backups', { id: (b) => b.name, sort: 'newest' });
	const st = $derived(list.raw as State | null);
	const sel = list.sel;
	const pg = list.pg;
	let msg = $state('');
	let err = $state('');
	let busy = $state(false);
	let fileInput: HTMLInputElement;

	const SORTS = [
		{ value: 'newest', label: 'Newest first' },
		{ value: 'oldest', label: 'Oldest first' },
		{ value: 'largest', label: 'Largest first' }
	];
	const HINTS = [{ key: 'kind', values: ['auto', 'manual', 'pre-update', 'pre-restore', 'uploaded'], text: 'How the backup came about' }];

	const KEEP = [7, 14, 30, 60, 90].map((n) => ({ value: String(n), label: `${n} backups` }));
	const KINDS: Record<Backup['kind'], { label: string; tone: 'neutral' | 'ok' | 'warn' }> = {
		auto: { label: 'automatic', tone: 'neutral' },
		manual: { label: 'manual', tone: 'ok' },
		'pre-restore': { label: 'before a restore', tone: 'warn' },
		'pre-update': { label: 'before an update', tone: 'warn' },
		uploaded: { label: 'uploaded', tone: 'neutral' }
	};

	const load = () => list.load();
	async function removeSelected() {
		const names = sel.keys;
		if (!(await confirmDialog({
			title: `Delete ${names.length} backup${names.length === 1 ? '' : 's'}?`,
			message: 'They are removed from the server. Download any you want to keep first.', confirmLabel: `Delete ${names.length}`, danger: true
		}))) return;
		busy = true;
		const r = await runBulk(names, (n) => api(`/api/backups/${n}`, { method: 'DELETE' }));
		msg = summarize('deleted', r);
		await list.afterRemoval();
		busy = false;
	}

	const size = (n: number) => (n < 1024 * 1024 ? `${Math.max(1, Math.round(n / 1024))} KB` : `${(n / 1048576).toFixed(1)} MB`);
	const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
	const fail = (x: unknown) => (err = x instanceof ApiError ? x.message : 'Could not reach the server');

	async function saveSettings(patch: Partial<Pick<State, 'enabled' | 'keep'>>) {
		if (!st) return;
		const next = { enabled: st.enabled, keep: st.keep, ...patch };
		msg = err = '';
		try {
			await api('/api/settings/backups', { method: 'PUT', body: next });
			await load();
			msg = next.enabled ? 'Saved. The next backup runs at 03:00.' : 'Saved. Automatic backups are off.';
		} catch (x) {
			fail(x);
		}
	}

	async function backUpNow() {
		busy = true;
		msg = err = '';
		try {
			await api('/api/backups', { method: 'POST' });
			pg.page = 1;
			await load();
			msg = 'Backup created.';
		} catch (x) {
			fail(x);
		} finally {
			busy = false;
		}
	}

	async function upload(e: Event) {
		const f = (e.currentTarget as HTMLInputElement).files?.[0];
		(e.currentTarget as HTMLInputElement).value = '';
		if (!f) return;
		busy = true;
		msg = err = '';
		try {
			const body = new FormData();
			body.append('file', f);
			const res = await fetch('/api/backups/upload', { method: 'POST', body });
			const data = await res.json().catch(() => ({}));
			if (!res.ok) throw new ApiError(res.status, data.error ?? res.statusText);
			pg.page = 1;
			await load();
			msg = 'Uploaded. It can be restored from the list.';
		} catch (x) {
			fail(x);
		} finally {
			busy = false;
		}
	}

	async function restore(b: Backup) {
		const keyWarning =
			b.keyMatch === false
				? ' This backup was made with a different KRONDNS_SECRET_KEY, so saved provider credentials will not work and must be created again.'
				: '';
		const ok = await confirmDialog({
			title: `Restore the backup from ${when(b.createdAt)}?`,
			message: `Everything in KronDNS is replaced by what was in this backup: users, hosts, tokens and settings. A backup of the current state is made first, so you can undo this. You will probably be signed out.${keyWarning}`,
			confirmLabel: 'Restore',
			danger: true
		});
		if (!ok) return;
		busy = true;
		msg = err = '';
		try {
			await api(`/api/backups/${b.name}/restore`, { method: 'POST' });
			msg = 'Restored. Reloading…';
			setTimeout(() => (location.href = '/login'), 1200);
		} catch (x) {
			fail(x);
			busy = false;
		}
	}

	async function remove(b: Backup) {
		if (!(await confirmDialog({ title: 'Delete this backup?', message: `${when(b.createdAt)} (${size(b.size)}) is removed from the server.`, confirmLabel: 'Delete', danger: true }))) return;
		msg = err = '';
		try {
			await api(`/api/backups/${b.name}`, { method: 'DELETE' });
			await load();
		} catch (x) {
			fail(x);
		}
	}
</script>

<section>
	<div class="about">
		<h2>Automatic backups</h2>
		<p>
			A backup holds your users, hosts, tokens and settings. It is stored on this server in
			<code>{st?.dir ?? '…'}</code>.
		</p>
		<p>
			Provider credentials inside it are encrypted with <code>KRONDNS_SECRET_KEY</code>, which is <strong>not</strong> part of
			any backup. Keep that key somewhere safe as well, or a restore on another machine cannot use them.
		</p>
	</div>
	<div class="controls">
		{#if st}
			<Toggle
				bind:checked={() => st!.enabled, (v) => saveSettings({ enabled: v })}
				label="Daily backups"
				description="Every night at 03:00 server time{st.enabled && st.nextRun ? `. Next: ${when(st.nextRun)}` : ''}."
			/>
			<div class="keep">
				<span>Keep the last</span>
				<Select value={String(st.keep)} options={KEEP} label="Automatic backups to keep" compact onselect={(v) => saveSettings({ keep: Number(v) })} />
				<small>Older automatic backups are deleted. Manual ones stay until you delete them.</small>
			</div>
		{/if}
		<Status text={err || msg} tone={err ? 'err' : 'ok'} />
	</div>
</section>

<section class="full">
	<div class="listhead">
		<div class="blurb">
			<h2>Backups</h2>
			<p>Download one to keep it elsewhere, or restore one to bring KronDNS back to that moment.</p>
		</div>
		<div class="row">
			<Button type="button" onclick={backUpNow} disabled={busy}><IconDatabase size={18} /> Back up now</Button>
			<Button type="button" variant="secondary" onclick={() => fileInput.click()} disabled={busy}><IconUpload size={18} /> Upload a backup</Button>
			<input bind:this={fileInput} type="file" accept=".gz,application/gzip" hidden onchange={upload} />
		</div>
	</div>
	<div class="listbody">
		{#if list.error}<Status text={list.error} tone="err" />{/if}
		{#if list.empty}
			<EmptyState icon={IconDatabase} title="No backups yet" text="Back up now, or turn on daily backups above." action="Back up now" onclick={backUpNow} />
		{:else if list.items !== null}
			<div class="finder">
				<SearchBox bind:value={list.q} placeholder="Search backups" label="Search backups" hints={HINTS} />
				<SortSelect key="backups" options={SORTS} bind:value={list.sort} />
			</div>
			{#if list.noMatch}<p class="nomatch">No backups match “{list.applied.trim()}”.</p>{/if}
			<SelectHeader {sel} page={list.ids} total={list.total} onall={() => list.selectAll()} noun="backups" />
			<ListShell {pg} total={list.total} cols="1.2rem minmax(0, 1fr) 8.5rem 4.5rem 6.8rem" heads={['', 'Created', 'Type', 'Size', '']} noun="backups" rowRem={4.1}>
				{#each list.items as b (b.name)}
					<li class:on={sel.has(b.name)}>
						<Check label="Select the backup from {when(b.createdAt)}" checked={sel.has(b.name)} onclick={(e) => list.click(b.name, e.shiftKey)} />
						<div class="info">
							<strong>{when(b.createdAt)}</strong>
							<small>{b.version ? `KronDNS ${b.version}` : 'uploaded file'}</small>
							{#if b.problem}<small class="bad">{b.problem}</small>{:else if b.keyMatch === false}<small class="bad">Made with a different secret key</small>{/if}
						</div>
						<span><Badge tone={(KINDS[b.kind] ?? KINDS.manual).tone}>{(KINDS[b.kind] ?? { label: b.kind }).label}</Badge></span>
						<span class="size">{size(b.size)}</span>
						<div class="acts">
							<a class="icon" href="/api/backups/{b.name}/download" download aria-label="Download backup from {when(b.createdAt)}" title="Download"><IconDownload size={18} /></a>
							<button class="icon" type="button" aria-label="Restore backup from {when(b.createdAt)}" title="Restore" disabled={busy || !!b.problem} onclick={() => restore(b)}><IconRestore size={18} /></button>
							<button class="icon danger" type="button" aria-label="Delete backup from {when(b.createdAt)}" title="Delete" disabled={busy} onclick={() => remove(b)}><IconTrash size={18} /></button>
						</div>
					</li>
				{/each}
			</ListShell>
			<BulkBar count={sel.count} noun={sel.count === 1 ? 'backup selected' : 'backups selected'} onclear={() => sel.clear()}>
				<Button type="button" variant="danger" onclick={removeSelected} disabled={busy}><IconTrash size={18} /> Delete</Button>
			</BulkBar>
		{/if}
	</div>
</section>

<style>
	section.full {
		display: block;
	}
	.finder {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem 1rem;
		flex-wrap: wrap;
		margin-bottom: 1rem;
	}
	.nomatch {
		margin: 0 0 1rem;
		color: var(--muted);
	}
	.listhead {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem 2rem;
		flex-wrap: wrap;
		margin-bottom: 1.25rem;
	}
	.blurb h2 {
		margin: 0 0 0.35rem;
		font-size: 1.05rem;
	}
	.blurb p {
		margin: 0;
		color: var(--muted);
		font-size: 0.9rem;
	}
	.listbody {
		display: grid;
		gap: 0.75rem;
	}
	.info strong {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.size {
		color: var(--muted);
		font-variant-numeric: tabular-nums;
	}
	.info {
		display: grid;
		min-width: 0;
	}
	.info small {
		color: var(--muted);
	}
	.keep {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	.keep small {
		flex-basis: 100%;
		color: var(--muted);
	}
	.info small {
		overflow-wrap: anywhere;
	}
	.bad {
		color: var(--bad-text);
		font-weight: 600;
	}
	.acts {
		display: flex;
		justify-content: flex-end;
		gap: 0.15rem;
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
	.icon:hover:not(:disabled) {
		background: var(--secondary);
		color: var(--text);
	}
	.icon.danger:hover:not(:disabled) {
		color: var(--danger);
	}
	.icon:disabled {
		opacity: 0.4;
		cursor: default;
	}
	.icon:focus-visible {
		outline: 2px solid var(--primary);
		outline-offset: 1px;
	}
</style>
