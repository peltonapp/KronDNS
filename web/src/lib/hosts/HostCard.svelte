<script lang="ts">
	// One host with its records, as shown on the Hosts page.
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Card from '#lib/Card.svelte';
	import Check from '#lib/Check.svelte';
	import Spinner from '#lib/Spinner.svelte';
	import IconRefresh from '@tabler/icons-svelte/icons/refresh';
	import IconUsers from '@tabler/icons-svelte/icons/users';
	import IconHistory from '@tabler/icons-svelte/icons/history';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	export interface Rec { id: number; providerId: number; provider: string; type: string; ttl: number; status: string; appliedValue?: string; lastError?: string }
	export interface Host {
		id: number;
		name: string;
		mode: 'detect' | 'push';
		ipv4?: string;
		ipv6?: string;
		updatedAt?: string;
		/** What the signed-in account may do: look (viewer), also update and manage tokens (editor), everything (owner). */
		role: 'owner' | 'editor' | 'viewer';
		/** Who added it (and owns it), with the id and picture version for /api/avatar/<id>?v=<version>. */
		owner: string;
		ownerId: number;
		ownerAvatar: string;
		/** With how many other accounts the owner shares it. */
		shared?: number;
		records: Rec[];
	}

	let {
		host: h,
		me,
		selected,
		busy,
		updating = false,
		oncheck,
		onupdate,
		ondelete,
		ontokens,
		onshare,
		onhistory
	}: {
		host: Host;
		/** The signed-in account's id, to say "you". */
		me: number;
		selected: boolean;
		busy: boolean;
		/** This host is being updated right now. */
		updating?: boolean;
		oncheck: (shift: boolean) => void;
		onupdate: () => void;
		ondelete: () => void;
		ontokens: () => void;
		onshare: () => void;
		onhistory: () => void;
	} = $props();

	const canEdit = $derived(h.role !== 'viewer');

	const tone = (s: string) => (s === 'ok' ? 'ok' : s === 'error' ? 'bad' : 'warn');
</script>

<div class="hostwrap" class:on={selected}>
	<Card>
		<div class="hhead">
			<div class="id">
				<Check label="Select {h.name}" checked={selected} onclick={(e) => oncheck(e.shiftKey)} />
				<h2 class="mono">{h.name}</h2>
				<Badge>{h.mode === 'detect' ? 'auto-detect' : 'push'}</Badge>
				{#if h.role !== 'owner'}<Badge tone="warn">{h.role} · shared by {h.owner}</Badge>{/if}
			</div>
			<div class="actions">
				{#if h.mode === 'push' && canEdit}<Button variant="secondary" onclick={ontokens}>Tokens</Button>{/if}
				<button class="icon" aria-label="{h.role === 'owner' ? 'Share' : 'Who can see'} {h.name}" title={h.role === 'owner' ? 'Share' : 'Who can see this'} onclick={onshare}>
					<IconUsers size={20} />{#if h.shared}<span class="n">{h.shared}</span>{/if}
				</button>
				<button class="icon" aria-label="History of {h.name}" title="History" onclick={onhistory}><IconHistory size={20} /></button>
				{#if canEdit}<button class="icon" aria-label="Update {h.name} now" title="Update now" disabled={busy} aria-busy={updating || undefined} onclick={onupdate}>{#if updating}<Spinner size="1.25rem" />{:else}<IconRefresh size={20} />{/if}</button>{/if}
				{#if h.role === 'owner'}<button class="icon" aria-label="Delete {h.name}" onclick={ondelete}><IconTrash size={20} /></button>{/if}
			</div>
		</div>
		<ul class="recs">
			{#each h.records as r (r.id)}
				<li>
					<div class="rname">
						<span><strong>{r.type}</strong> <small>· {r.provider} · TTL {r.ttl}</small></span>
						{#if r.lastError}<small class="errtext">{r.lastError}</small>{/if}
					</div>
					<div class="rside">
						<span class="mono val">{r.appliedValue ?? (r.type === 'A' ? h.ipv4 : h.ipv6) ?? 'waiting for an address'}</span>
						<Badge tone={tone(r.status)}>{r.status}</Badge>
					</div>
				</li>
			{/each}
		</ul>
		<p class="by">
			<img src="/api/avatar/{h.ownerId}?v={h.ownerAvatar}" alt="" width="22" height="22" loading="lazy" />
			<span>Added by <strong>{h.ownerId === me ? 'you' : h.owner}</strong></span>
		</p>
	</Card>
</div>

<style>
	.hostwrap :global(.card) {
		display: grid;
		gap: 1rem;
		transition: border-color 120ms ease;
	}
	.hostwrap.on :global(.card) {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary), 0 4px 0 var(--primary-lip);
	}
	h2 {
		margin: 0;
		font-size: 1.15rem;
		overflow-wrap: anywhere;
	}
	.hhead {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		align-items: center;
	}
	.id {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		flex-wrap: wrap;
		min-width: 0;
	}
	.actions {
		display: flex;
		gap: 0.6rem;
		align-items: center;
	}
	.by {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0;
		color: var(--muted);
		font-size: 0.85rem;
	}
	.by img {
		border-radius: 50%;
		background: var(--secondary);
	}
	.by strong {
		color: var(--text);
		font-weight: 600;
	}
	.recs {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.5rem;
	}
	.recs li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 0.75rem;
		flex-wrap: wrap;
		padding: 0.65rem 0.85rem;
		border: 1px solid var(--border);
		border-radius: 0.7rem;
		background: var(--bg);
	}
	.rname {
		display: grid;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	small {
		color: var(--muted);
	}
	.errtext {
		color: var(--danger);
	}
	.rside {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.val {
		font-size: 0.85rem;
		color: var(--muted);
		overflow-wrap: anywhere;
	}
	.n {
		margin-left: 0.2rem;
		font-size: 0.8rem;
		font-weight: 700;
	}
	.icon {
		display: inline-flex;
		align-items: center;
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
	.icon:disabled {
		opacity: 0.4;
		cursor: default;
	}
</style>
