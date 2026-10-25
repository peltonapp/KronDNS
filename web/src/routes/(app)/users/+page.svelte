<script lang="ts">
	import BulkBar from '#lib/BulkBar.svelte';
	import Check from '#lib/Check.svelte';
	import SelectHeader from '#lib/SelectHeader.svelte';
	import { runBulk, summarize } from '#lib/bulk';
	import Pager from '#lib/Pager.svelte';
	import { ServerList } from '#lib/serverlist.svelte';
	import SearchBox from '#lib/SearchBox.svelte';
	import Status from '#lib/Status.svelte';
	import { goto } from '$app/navigation';
	import CreateUserModal from '#lib/users/CreateUserModal.svelte';
	import InviteModal from '#lib/users/InviteModal.svelte';
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Loader from '#lib/Loader.svelte';
	import Select from '#lib/Select.svelte';
	import SortSelect from '#lib/SortSelect.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';
	import IconUserPlus from '@tabler/icons-svelte/icons/user-plus';
	import IconMail from '@tabler/icons-svelte/icons/mail';

	interface U { id: number; username: string; displayName: string; email?: string; role: 'admin' | 'user'; self: boolean; createdAt: string }
	interface Inv { id: number; email?: string; role: string; expiresAt: string }

	const list = new ServerList<U>('users', '/api/users', { sort: 'name' });
	const ilist = new ServerList<Inv>('invites', '/api/invites', { sort: 'newest' });
	const sel = list.sel;
	const isel = ilist.sel;
	let bulkMsg = $state('');
	let error = $state('');

	let { data } = $props();
	$effect(() => {
		if (data.user && data.user.role !== 'admin') goto('/');
	});

	async function load() {
		await Promise.all([list.load(), ilist.load()]);
	}

	const SORTS = [
		{ value: 'name', label: 'Name (A–Z)' },
		{ value: 'name-desc', label: 'Name (Z–A)' },
		{ value: 'role', label: 'Admins first' },
		{ value: 'newest', label: 'Newest first' },
		{ value: 'oldest', label: 'Oldest first' }
	];
	const HINTS = [{ key: 'role', values: ['admin', 'user'], text: 'Only this role' }];
	const INVITE_HINTS = [{ key: 'role', values: ['admin', 'user'], text: 'Role the invite gives' }];

	let createOpen = $state(false);
	let inviteOpen = $state(false);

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
	async function removeSelected() {
		const ids = sel.keys;
		if (!(await confirmDialog({
			title: `Delete ${ids.length} user${ids.length === 1 ? '' : 's'}?`,
			message: 'Their accounts, hosts, records and tokens are removed from KronDNS. DNS records at the provider are not touched.',
			confirmLabel: `Delete ${ids.length}`, danger: true
		}))) return;
		const r = await runBulk(ids, (id) => api(`/api/users/${id}`, { method: 'DELETE' }));
		bulkMsg = summarize('deleted', r);
		await list.afterRemoval();
	}
	async function revokeSelected() {
		const ids = isel.keys;
		if (!(await confirmDialog({
			title: `Revoke ${ids.length} invite${ids.length === 1 ? '' : 's'}?`,
			message: 'The links stop working immediately.', confirmLabel: `Revoke ${ids.length}`, danger: true
		}))) return;
		const r = await runBulk(ids, (id) => api(`/api/invites/${id}`, { method: 'DELETE' }));
		bulkMsg = summarize('revoked', r);
		await ilist.afterRemoval();
	}

	const expires = (iso: string) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short' });
</script>

<div class="top">
	<h1>Users</h1>
	<div class="btns">
		{#if list.items !== null && !list.empty}
			<SearchBox bind:value={list.q} placeholder="Search users" label="Search users" hints={HINTS} />
			<SortSelect key="users" options={SORTS} bind:value={list.sort} />
		{/if}
		<Button variant="secondary" onclick={() => (createOpen = true)}><IconUserPlus size={18} /> Create user</Button>
		<Button onclick={() => (inviteOpen = true)}><IconMail size={18} /> Invite</Button>
	</div>
</div>
<p class="lead">Invite people with a link (copied or emailed), or create accounts yourself. You can always do both.</p>

{#if error || list.error}<p class="err" role="alert">{error || list.error}</p>{/if}

{#if list.items === null}
	<Loader text="Loading…" />
{:else}
	{#if list.noMatch}<p class="nomatch">No users match “{list.applied.trim()}”.</p>{/if}
	<SelectHeader {sel} page={list.ids.filter((id) => id !== (list.items ?? []).find((u) => u.self)?.id)} total={list.selectable} onall={() => list.selectAll()} noun="users" />
	<ul class="list">
		{#each list.items as u (u.id)}
			<li class:on={sel.has(u.id)}>
				{#if u.self}<span class="nocheck" aria-hidden="true"></span>{:else}<Check label="Select {u.displayName}" checked={sel.has(u.id)} onclick={(e) => list.click(u.id, e.shiftKey)} />{/if}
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
	<Pager pg={list.pg} total={list.total} noun="users" />
	<BulkBar count={sel.count} noun={sel.count === 1 ? 'user selected' : 'users selected'} onclear={() => sel.clear()}>
		<Button type="button" variant="danger" onclick={removeSelected}><IconTrash size={18} /> Delete</Button>
	</BulkBar>

	<Status text={bulkMsg} />

	{#if ilist.items !== null && (!ilist.empty || ilist.applied)}
		<div class="invhead">
			<h2>Pending invites</h2>
			{#if ilist.total > 5 || ilist.applied}<SearchBox bind:value={ilist.q} placeholder="Search invites" label="Search invites" hints={INVITE_HINTS} />{/if}
		</div>
		{#if ilist.noMatch}<p class="nomatch">No invites match “{ilist.applied.trim()}”.</p>{/if}
		<SelectHeader sel={isel} page={ilist.ids} total={ilist.total} onall={() => ilist.selectAll()} noun="invites" />
		<ul class="list">
			{#each ilist.items as i (i.id)}
				<li class:on={isel.has(i.id)}>
					<Check label="Select invite {i.email || 'link'}" checked={isel.has(i.id)} onclick={(e) => ilist.click(i.id, e.shiftKey)} />
					<div class="who">
						<strong>{i.email || 'Link invite'}</strong>
						<small>{i.role} · expires {expires(i.expiresAt)}</small>
					</div>
					<button class="icon" aria-label="Revoke invite" onclick={() => revokeInvite(i)}><IconTrash size={20} /></button>
				</li>
			{/each}
		</ul>
		<Pager pg={ilist.pg} total={ilist.total} noun="invites" />
		<BulkBar count={isel.count} noun={isel.count === 1 ? 'invite selected' : 'invites selected'} onclear={() => isel.clear()}>
			<Button type="button" variant="danger" onclick={revokeSelected}><IconTrash size={18} /> Revoke</Button>
		</BulkBar>
	{/if}
{/if}

<CreateUserModal open={createOpen} onclose={() => (createOpen = false)} oncreated={load} />
<InviteModal open={inviteOpen} onclose={() => (inviteOpen = false)} oncreated={load} />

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
	.invhead {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		margin-top: 2rem;
	}
	.invhead h2 {
		margin: 0;
	}
	.nomatch {
		margin: 0 0 1rem;
		color: var(--muted);
	}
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
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
