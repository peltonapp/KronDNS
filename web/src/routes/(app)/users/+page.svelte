<script lang="ts">
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { Selection } from '#lib/selection.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import Pager from '#lib/Pager.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import Status from '#lib/Status.svelte';
	import PasswordInput from '#lib/PasswordInput.svelte';
	import { goto } from '$app/navigation';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import { cleanUsername } from '#lib/format';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Field from '#lib/Field.svelte';
	import Loader from '#lib/Loader.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import PasswordMeter from '#lib/PasswordMeter.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconUserPlus from '@tabler/icons-svelte/icons/user-plus';
	import IconMail from '@tabler/icons-svelte/icons/mail';

	const ipg = new Pagination('invites');

	const pg = new Pagination('users');
	const sel = new Selection<number>();
	const isel = new Selection<number>();
	let bulkMsg = $state('');

	let { data } = $props();
	$effect(() => {
		if (data.user && data.user.role !== 'admin') goto('/');
	});

	interface U { id: number; username: string; displayName: string; email?: string; role: 'admin' | 'user'; self: boolean; createdAt: string }
	interface Inv { id: number; email?: string; role: string; expiresAt: string }

	let users = $state<U[] | null>(null);
	let invites = $state<Inv[]>([]);
	let error = $state('');

	async function load() {
		try {
			[users, invites] = await Promise.all([api<U[]>('/api/users'), api<Inv[]>('/api/invites')]);
			error = '';
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'Could not load users';
		}
	}
	$effect(() => {
		load();
	});

	let sort = $state('');
	$effect(() => {
		void sort;
		pg.page = 1; // a different order starts from the first page
	});
	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'role', label: 'Admins first' },
		{ value: 'newest', label: 'Newest first' },
		{ value: 'oldest', label: 'Oldest first' }
	];
	const sorted = $derived.by(() => {
		const list = [...(users ?? [])];
		const byName = (a: U, b: U) => a.displayName.localeCompare(b.displayName);
		switch (sort) {
			case 'name-desc': return list.sort((a, b) => byName(b, a));
			case 'role': return list.sort((a, b) => (a.role === b.role ? byName(a, b) : a.role === 'admin' ? -1 : 1));
			case 'newest': return list.sort((a, b) => b.createdAt.localeCompare(a.createdAt));
			case 'oldest': return list.sort((a, b) => a.createdAt.localeCompare(b.createdAt));
			default: return list.sort(byName);
		}
	});

	// --- create user ------------------------------------------------------
	let createOpen = $state(false);
	let nu = $state({ username: '', displayName: '', email: '', password: '', role: 'user' });
	let nuErr = $state<{ field?: string; msg: string } | null>(null);

	function openCreate() {
		nu = { username: '', displayName: '', email: '', password: '', role: 'user' };
		nuErr = null;
		createOpen = true;
	}
	async function createUser(e: Event) {
		e.preventDefault();
		nuErr = null;
		try {
			await api('/api/users', { body: nu });
			createOpen = false;
			await load();
		} catch (x) {
			nuErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- invite -----------------------------------------------------------
	let inviteOpen = $state(false);
	let inv = $state({ email: '', role: 'user', sendEmail: false });
	let invErr = $state<{ field?: string; msg: string } | null>(null);
	let result = $state<{ link: string; emailed: boolean; emailError?: string } | null>(null);

	let emailReady = $state<boolean | null>(null); // null while we check

	function openInvite() {
		inv = { email: '', role: 'user', sendEmail: false };
		invErr = null;
		result = null;
		inviteOpen = true;
		emailReady = null;
		api<{ configured: boolean }>('/api/settings/email').then((r) => (emailReady = r.configured)).catch(() => (emailReady = false));
	}
	async function createInvite(e: Event) {
		e.preventDefault();
		invErr = null;
		try {
			result = await api('/api/invites', { body: { ...inv, sendEmail: inv.sendEmail && !!inv.email && emailReady === true } });
			await load();
		} catch (x) {
			invErr = x instanceof ApiError ? { field: x.field, msg: x.message } : { msg: 'Could not reach the server' };
		}
	}
	async function revokeInvite(i: Inv) {
		if (!(await confirmDialog({ title: 'Revoke this invite?', message: 'The link stops working immediately.', confirmLabel: 'Revoke', danger: true }))) return;
		await api(`/api/invites/${i.id}`, { method: 'DELETE' });
		await load();
	}

	// --- manage -----------------------------------------------------------
	async function setRole(u: U, role: 'admin' | 'user') {
		try {
			await api(`/api/users/${u.id}`, { method: 'PATCH', body: { role } });
			await load();
		} catch (x) {
			error = x instanceof ApiError ? x.message : 'Could not change the role';
		}
	}
	async function remove(u: U) {
		const ok = await confirmDialog({
			title: `Delete ${u.displayName}?`,
			message: 'Their account, hosts, records and tokens are removed from KronDNS. DNS records at the provider are not touched.',
			confirmLabel: 'Delete user', danger: true
		});
		if (!ok) return;
		try {
			await api(`/api/users/${u.id}`, { method: 'DELETE' });
			await load();
		} catch (x) {
			error = x instanceof ApiError ? x.message : 'Could not delete the user';
		}
	}
	// You cannot select yourself: removing your own account from a list is never what was meant.
	const others = $derived(sorted.filter((u) => !u.self));
	const order = $derived(others.map((u) => u.id));
	const pageIds = $derived(pg.slice(sorted).filter((u) => !u.self).map((u) => u.id));
	const iorder = $derived(invites.map((i) => i.id));
	const ipageIds = $derived(ipg.slice(invites).map((i) => i.id));
	$effect(() => {
		sel.prune(others.map((u) => u.id));
		isel.prune(invites.map((i) => i.id));
	});

	async function removeSelected() {
		const picked = others.filter((u) => sel.has(u.id));
		if (!(await confirmDialog({
			title: `Delete ${picked.length} user${picked.length === 1 ? '' : 's'}?`,
			message: 'Their accounts, hosts, records and tokens are removed from KronDNS. DNS records at the provider are not touched.',
			confirmLabel: `Delete ${picked.length}`, danger: true
		}))) return;
		const r = await runBulk(picked, (u) => api(`/api/users/${u.id}`, { method: 'DELETE' }));
		bulkMsg = summarize('deleted', r);
		sel.clear();
		await load();
	}
	async function revokeSelected() {
		const picked = invites.filter((i) => isel.has(i.id));
		if (!(await confirmDialog({
			title: `Revoke ${picked.length} invite${picked.length === 1 ? '' : 's'}?`,
			message: 'The links stop working immediately.', confirmLabel: `Revoke ${picked.length}`, danger: true
		}))) return;
		const r = await runBulk(picked, (i) => api(`/api/invites/${i.id}`, { method: 'DELETE' }));
		bulkMsg = summarize('revoked', r);
		isel.clear();
		await load();
	}

	const expires = (iso: string) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
</script>

<div class="top">
	<h1>Users</h1>
	<div class="btns">
		{#if users && users.length > 1}<SortSelect key="users" options={SORTS} bind:value={sort} />{/if}
		<Button variant="secondary" onclick={openCreate}><IconUserPlus size={18} /> Create user</Button>
		<Button onclick={openInvite}><IconMail size={18} /> Invite</Button>
	</div>
</div>
<p class="lead">Invite people with a link (copied or emailed), or create accounts yourself. You can always do both.</p>

{#if error}<p class="err" role="alert">{error}</p>{/if}

{#if users === null}
	<Loader text="Loading…" />
{:else}
	<SelectHeader {sel} page={pageIds} all={order} noun="users" />
	<ul class="list">
		{#each pg.slice(sorted) as u (u.id)}
			<li class:on={sel.has(u.id)}>
				{#if u.self}<span class="nocheck" aria-hidden="true"></span>{:else}<Check label="Select {u.displayName}" checked={sel.has(u.id)} onclick={(e) => sel.click(u.id, order, e.shiftKey)} />{/if}
				<img src="/api/avatar/{u.id}" alt="" width="40" height="40" />
				<div class="who">
					<strong>{u.displayName} {#if u.self}<Badge>you</Badge>{/if}</strong>
					<small>@{u.username}{u.email ? ` · ${u.email}` : ''}</small>
				</div>
				<Badge tone={u.role === 'admin' ? 'warn' : 'neutral'}>{u.role}</Badge>
				<div class="acts">
					{#if !u.self}
						<Button variant="secondary" onclick={() => setRole(u, u.role === 'admin' ? 'user' : 'admin')}>
							{u.role === 'admin' ? 'Make user' : 'Make admin'}
						</Button>
						<button class="icon" aria-label="Delete {u.displayName}" onclick={() => remove(u)}><IconTrash size={20} /></button>
					{/if}
				</div>
			</li>
		{/each}
	</ul>
	<Pager {pg} total={sorted.length} noun="users" />
	<BulkBar count={sel.count} noun={sel.count === 1 ? 'user selected' : 'users selected'} onclear={() => sel.clear()}>
		<Button type="button" variant="danger" onclick={removeSelected}><IconTrash size={18} /> Delete</Button>
	</BulkBar>

	<Status text={bulkMsg} />

	{#if invites.length}
		<h2>Pending invites</h2>
		<SelectHeader sel={isel} page={ipageIds} all={iorder} noun="invites" />
		<ul class="list">
			{#each ipg.slice(invites) as i (i.id)}
				<li class:on={isel.has(i.id)}>
					<Check label="Select invite {i.email || 'link'}" checked={isel.has(i.id)} onclick={(e) => isel.click(i.id, iorder, e.shiftKey)} />
					<div class="who">
						<strong>{i.email || 'Link invite'}</strong>
						<small>{i.role} · expires {expires(i.expiresAt)}</small>
					</div>
					<button class="icon" aria-label="Revoke invite" onclick={() => revokeInvite(i)}><IconTrash size={20} /></button>
				</li>
			{/each}
		</ul>
		<Pager pg={ipg} total={invites.length} noun="invites" />
		<BulkBar count={isel.count} noun={isel.count === 1 ? 'invite selected' : 'invites selected'} onclear={() => isel.clear()}>
			<Button type="button" variant="danger" onclick={revokeSelected}><IconTrash size={18} /> Revoke</Button>
		</BulkBar>
	{/if}
{/if}

<Modal open={createOpen} title="Create user" onclose={() => (createOpen = false)}>
	<form id="newuser" onsubmit={createUser}>
		<Field label="Username" hint="a-z, 0-9 and _" error={nuErr?.field === 'username' ? nuErr.msg : ''}>
			<input class="input mono" value={nu.username} oninput={(e) => { nu.username = cleanUsername(e.currentTarget.value); e.currentTarget.value = nu.username; }} maxlength="32" autocapitalize="none" spellcheck="false" required />
		</Field>
		<Field label="Display name (optional)" error={nuErr?.field === 'displayName' ? nuErr.msg : ''}>
			<input class="input" bind:value={nu.displayName} />
		</Field>
		<Field label="Email (optional)" error={nuErr?.field === 'email' ? nuErr.msg : ''}>
			<input class="input" type="email" bind:value={nu.email} />
		</Field>
		<Field label="Password" hint="They can change it later." error={nuErr?.field === 'password' ? nuErr.msg : ''}>
			<PasswordInput bind:value={nu.password} autocomplete="new-password" required showLength />
		</Field>
		<PasswordMeter password={nu.password} userInputs={[nu.username, nu.email, nu.displayName]} />
		<Field label="Role">
			<Select bind:value={nu.role} label="Role" options={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Admin' }]} />
		</Field>
		<Status tone="err" text={(nuErr && !nuErr.field) ? nuErr.msg : ''} />
	</form>
	{#snippet footer()}
		<Button type="button" variant="secondary" onclick={() => (createOpen = false)}>Cancel</Button>
		<Button type="submit" form="newuser">Create user</Button>
	{/snippet}
</Modal>

<Modal open={inviteOpen} title={result ? 'Invite ready' : 'Invite someone'} onclose={() => (inviteOpen = false)}>
	{#if result}
		<p class="lead">Share this link. It works once and expires in 7 days. <strong>It is shown only now.</strong></p>
		<div class="link"><code>{result.link}</code></div>
		{#if result.emailed}<p class="ok">Email sent to {inv.email}.</p>{/if}
		<Status tone="err" text={result.emailError ? `Email not sent: ${result.emailError}` : ''} />
	{:else}
		<form id="invite" onsubmit={createInvite}>
			<Field label="Email (optional)" hint="Locks the invite to this address, and lets us email it." error={invErr?.field === 'email' ? invErr.msg : ''}>
				<input class="input" type="email" bind:value={inv.email} />
			</Field>
			<Field label="Role">
				<Select bind:value={inv.role} label="Role" options={[{ value: 'user', label: 'User' }, { value: 'admin', label: 'Admin' }]} />
			</Field>
			<Toggle
				bind:checked={inv.sendEmail}
				label="Send by email"
				description={emailReady === false ? "Email isn't set up on this instance yet." : !inv.email ? 'Enter an email address above to send the invite there.' : 'We email the link to the address above.'}
				onText="Send"
				offText="Don't send"
				disabled={!inv.email || emailReady !== true}
			/>
			{#if emailReady === false}<p class="hint">Set it up under <a href="/settings#email" onclick={() => (inviteOpen = false)}>Settings → Email</a>, or just copy the link after creating the invite.</p>{/if}
			<Status tone="err" text={(invErr && !invErr.field) ? invErr.msg : ''} />
		</form>
	{/if}
	{#snippet footer()}
		{#if result}
			<CopyButton variant="button" text={result.link} label="Copy link" />
			<Button onclick={() => (inviteOpen = false)}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={() => (inviteOpen = false)}>Cancel</Button>
			<Button type="submit" form="invite">Create invite</Button>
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
	.btns {
		display: flex;
		gap: 0.6rem;
		flex-wrap: wrap;
	}
	h1,
	h2 {
		margin: 0;
	}
	h2 {
		margin-top: 2rem;
		font-size: 1.1rem;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
	}
	.list {
		list-style: none;
		margin: 1rem 0 0;
		padding: 0;
		display: grid;
		gap: 0.6rem;
	}
	.list li.on {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.nocheck {
		width: 1.2rem;
		flex: none;
	}
	.list li {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.75rem 1rem;
		border: 1px solid var(--border);
		border-radius: 0.8rem;
		background: var(--card);
		flex-wrap: wrap;
	}
	img {
		border-radius: 50%;
	}
	.who {
		display: grid;
		flex: 1;
		min-width: 10rem;
	}
	.who small {
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.acts {
		display: flex;
		align-items: center;
		gap: 0.5rem;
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
	.link {
		padding: 0.7rem;
		border-radius: 0.6rem;
		background: var(--bg);
		border: 1px solid var(--border);
	}
	.link code {
		font-family: var(--font-mono);
		font-size: 0.85rem;
		overflow-wrap: anywhere;
	}
	.hint {
		margin: 0;
		color: var(--muted);
		font-size: 0.88rem;
	}
	.hint a {
		color: var(--primary);
		font-weight: 600;
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
	.ok {
		margin: 0;
		color: var(--muted);
		font-weight: 600;
	}
	.lead strong {
		color: var(--text);
	}
</style>
