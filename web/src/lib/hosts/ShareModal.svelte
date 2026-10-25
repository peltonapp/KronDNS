<script lang="ts">
	// Who a host is shared with. The owner adds people (viewer: look; editor: also update it
	// and manage push tokens), changes their role or removes them; everyone else sees the
	// list and can leave.
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Member { userId: number; username: string; displayName: string; role: 'owner' | 'editor' | 'viewer' }
	let {
		host,
		me,
		onclose,
		onchanged
	}: {
		host: { id: number; name: string } | null;
		/** The signed-in account's id. */
		me: number;
		onclose: () => void;
		/** Sharing changed (or the person left); the host list should reload. */
		onchanged: () => void | Promise<void>;
	} = $props();

	const ROLES = [
		{ value: 'viewer', label: 'Viewer: can look' },
		{ value: 'editor', label: 'Editor: can also update and manage tokens' }
	];
	let members = $state<Member[]>([]);
	let mine = $state<string>('');
	let who = $state('');
	let role = $state('viewer');
	let err = $state('');
	let busy = $state(false);

	const isOwner = $derived(mine === 'owner');
	const path = $derived(host ? `/api/hosts/${host.id}/members` : '');

	async function load() {
		const r = await api<{ role: string; members: Member[] }>(path);
		mine = r.role;
		members = r.members;
	}
	let shown = 0;
	$effect(() => {
		if (host && host.id !== shown) {
			shown = host.id;
			who = '';
			role = 'viewer';
			err = '';
			load();
		}
		if (!host) shown = 0;
	});

	async function put(user: string, r: string) {
		busy = true;
		err = '';
		try {
			await api(path, { method: 'PUT', body: { user, role: r } });
			who = '';
			await load();
			await onchanged();
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		} finally {
			busy = false;
		}
	}
	const add = (e: Event) => {
		e.preventDefault();
		put(who, role);
	};

	async function remove(m: Member) {
		const self = m.userId === me;
		const ok = await confirmDialog({
			title: self ? `Leave ${host!.name}?` : `Stop sharing with ${m.displayName}?`,
			message: self ? 'It disappears from your list. The owner can share it with you again.' : `${m.displayName} can no longer see ${host!.name}.`,
			confirmLabel: self ? 'Leave' : 'Remove',
			danger: true
		});
		if (!ok) return;
		await api(`${path}/${m.userId}`, { method: 'DELETE' });
		await onchanged();
		if (self) onclose();
		else await load();
	}
</script>

<Modal open={host !== null} title={host ? `Sharing ${host.name}` : ''} {onclose} wide>
	{#if host}
		<ul class="people">
			{#each members as m (m.userId)}
				<li>
					<img src="/api/avatar/{m.userId}" alt="" width="36" height="36" />
					<div class="who">
						<strong>{m.displayName} {#if m.userId === me}<Badge>you</Badge>{/if}</strong>
						<small>@{m.username}</small>
					</div>
					{#if m.role === 'owner'}
						<Badge tone="warn">owner</Badge>
					{:else if isOwner}
						<Select value={m.role} compact label="Role of {m.displayName}" options={ROLES.map((r) => ({ value: r.value, label: r.label.split(':')[0] }))} onselect={(v) => put(m.username, String(v))} />
					{:else}
						<Badge>{m.role}</Badge>
					{/if}
					{#if isOwner && m.role !== 'owner'}
						<button class="icon" aria-label="Stop sharing with {m.displayName}" onclick={() => remove(m)}><IconTrash size={18} /></button>
					{:else if m.userId === me && m.role !== 'owner'}
						<Button type="button" variant="secondary" onclick={() => remove(m)}>Leave</Button>
					{/if}
				</li>
			{/each}
		</ul>
		{#if isOwner}
			<form id="share" onsubmit={add}>
				<Field label="Share with" hint="A username or email address of an account on this instance.">
					<input class="input" bind:value={who} placeholder="username" autocapitalize="none" spellcheck="false" required />
				</Field>
				<Field label="They can">
					<Select bind:value={role} label="Role" options={ROLES} />
				</Field>
				<Status tone="err" text={err} />
			</form>
		{:else}
			<p class="note">You have {mine} access. Only the owner changes who this is shared with.</p>
		{/if}
	{/if}
	{#snippet footer()}
		{#if isOwner}
			<Button type="button" variant="secondary" onclick={onclose}>Close</Button>
			<Button type="submit" form="share" disabled={busy || !who.trim()}>Share</Button>
		{:else}
			<Button onclick={onclose}>Close</Button>
		{/if}
	{/snippet}
</Modal>

<style>
	.people {
		list-style: none;
		margin: 0 0 1rem;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	.people li {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0.55rem 0.75rem;
		border: 1px solid var(--border);
		border-radius: 0.7rem;
		background: var(--bg);
	}
	img {
		border-radius: 50%;
	}
	.who {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	small,
	.note {
		color: var(--muted);
	}
	.note {
		margin: 0;
	}
	form {
		display: grid;
		gap: 0.75rem;
	}
	.icon {
		display: grid;
		place-items: center;
		padding: 0.4rem;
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
</style>
