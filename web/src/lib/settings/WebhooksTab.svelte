<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import { confirmDialog } from '#lib/dialog.svelte';
	import { ago } from '#lib/time';
	import Badge from '#lib/Badge.svelte';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import IconCopy from '@tabler/icons-svelte/icons/copy';
	import IconTrash from '@tabler/icons-svelte/icons/trash';

	interface Tok { id: number; prefix: string; label: string; createdAt: string; lastUsedAt?: string; revoked: boolean }
	let tokens = $state<Tok[]>([]);
	let label = $state('');
	let fresh = $state<string | null>(null);
	let err = $state('');
	const origin = typeof location === 'undefined' ? '' : location.origin;

	async function load() {
		tokens = await api<Tok[]>('/api/api-tokens');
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
	const copy = (s: string) => navigator.clipboard?.writeText(s);
	const tok = $derived(fresh ?? '<token>');
</script>

<section>
	<div class="about">
		<h2>Trigger webhook</h2>
		<p>
			Call it to make KronDNS look up your public address again and re-apply it to your domains right now, instead of
			waiting for the next check. Use it from a router script, a cron job, or a "my connection just reconnected" hook.
		</p>
		<p>Without arguments it covers all your domains. Name some to limit it. Domains that are already correct are left untouched at your provider.</p>
		<p>This is separate from the per-host tokens (Hosts page) that <em>report</em> an address.</p>
	</div>
	<div class="controls wide">
		<ul class="list">
			{#each tokens as t (t.id)}
				<li>
					<div class="info">
						<strong class="mono">{t.prefix}</strong>
						<small>{t.label || 'no label'} · {t.lastUsedAt ? `used ${ago(t.lastUsedAt)}` : 'never used'}</small>
					</div>
					{#if t.revoked}<Badge tone="bad">revoked</Badge>{:else}
						<button class="icon" aria-label="Revoke {t.prefix}" onclick={() => revoke(t)}><IconTrash size={18} /></button>
					{/if}
				</li>
			{/each}
		</ul>
		<form class="inline" onsubmit={create}>
			<Field label="New token" error={err}>
				<input class="input" placeholder="Label, e.g. router" bind:value={label} maxlength="64" />
			</Field>
			<Button type="submit">Create token</Button>
		</form>

		{#if fresh}
			<div class="fresh">
				<p><strong>Copy this now. It is shown only once.</strong></p>
				<div class="code"><code>{fresh}</code> <button class="icon" aria-label="Copy token" onclick={() => copy(fresh!)}><IconCopy size={18} /></button></div>
			</div>
		{/if}

		<div class="examples">
			<p class="h">All domains</p>
			<pre>curl -fsS -X POST -H "Authorization: Bearer {tok}" {origin}/trigger</pre>
			<p class="h">Only some domains</p>
			<pre>curl -fsS -X POST -H "Authorization: Bearer {tok}" "{origin}/trigger?hosts=home.example.com,nas.example.com"</pre>
			<p class="hint">The reply lists each domain with its address and how many records were queued, plus any names it did not recognise. Calls are limited to one every few seconds.</p>
		</div>
	</div>
</section>

<style>
	.inline {
		display: flex;
		gap: 0.6rem;
		align-items: end;
	}
	.inline :global(.field) {
		flex: 1;
	}
	.inline :global(.btn) {
		white-space: nowrap;
		margin-bottom: 4px;
	}
	.fresh,
	.examples {
		padding: 0.9rem;
		border-radius: 0.7rem;
		background: var(--bg);
		border: 1px solid var(--border);
		min-width: 0;
	}
	.fresh p {
		margin: 0 0 0.5rem;
	}
	.code {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	code,
	pre {
		font-family: var(--font-mono);
		font-size: 0.85rem;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	pre {
		margin: 0 0 0.75rem;
		padding: 0.6rem;
		border-radius: 0.5rem;
		background: var(--card);
	}
	.h {
		margin: 0 0 0.35rem;
		font-weight: 700;
		font-size: 0.9rem;
	}
	.hint {
		margin: 0;
		color: var(--muted);
		font-size: 0.85rem;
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
		color: var(--text);
	}
</style>
