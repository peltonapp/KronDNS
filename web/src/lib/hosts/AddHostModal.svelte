<script lang="ts">
	// The "Add host" dialog: domain, where the address comes from, provider and credential
	// (a new credential can be created on the spot), record types and TTL. A host that waits
	// for a device to report its address ends with the token it was given, shown once.
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import CopyButton from '#lib/CopyButton.svelte';
	import CredentialModal, { type Credential, type Kind } from '#lib/CredentialModal.svelte';
	import Field from '#lib/Field.svelte';
	import Modal from '#lib/Modal.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import Toggle from '#lib/Toggle.svelte';

	let {
		open,
		kinds,
		onclose,
		onadded
	}: {
		open: boolean;
		kinds: Kind[];
		onclose: () => void;
		/** A host was created; the list should reload. */
		onadded: () => void | Promise<void>;
	} = $props();

	const NEW = '__new';
	const origin = typeof location === 'undefined' ? '' : location.origin;
	const blank = () => ({ domain: '', mode: 'detect' as 'detect' | 'push', kind: kinds[0]?.id ?? '', cred: '' as string | number, v4: true, v6: false, ttl: 120, zone: '' });

	let credOpen = $state(false);
	let f = $state(blank());
	let needZone = $state(false);
	let err = $state<{ field?: string; msg: string } | null>(null);
	let busy = $state(false);
	let created = $state<{ name: string; token?: { token: string; prefix: string } } | null>(null);

	// The credentials of the chosen provider, fetched when it changes (a Select, not a list page).
	let credsOfKind = $state<Credential[]>([]);
	async function loadCreds(kind: string) {
		try {
			credsOfKind = (await api<{ items: Credential[] }>(`/api/providers?size=100&sort=name&q=${encodeURIComponent('kind:' + kind)}`)).items;
		} catch {
			credsOfKind = [];
		}
	}

	// Each time the dialog opens it starts from a clean form with the first credential chosen.
	let wasOpen = false;
	$effect(() => {
		if (open && !wasOpen) {
			f = blank();
			needZone = false;
			err = null;
			created = null;
			loadCreds(f.kind).then(() => (f.cred = credsOfKind[0]?.id ?? ''));
		}
		wasOpen = open;
	});

	async function onKind() {
		await loadCreds(f.kind);
		f.cred = credsOfKind[0]?.id ?? '';
	}
	function onCred(v: string | number) {
		if (v === NEW) credOpen = true;
	}
	async function credentialCreated(c: Credential) {
		credOpen = false;
		f.kind = c.kind;
		await loadCreds(c.kind);
		f.cred = c.id;
	}

	async function submit(e: Event) {
		e.preventDefault();
		err = null;
		const types = [f.v4 && 'A', f.v6 && 'AAAA'].filter(Boolean) as string[];
		if (!f.cred) {
			err = { field: 'providerId', msg: 'Choose a credential, or create one' };
			return;
		}
		if (!types.length) {
			err = { field: 'types', msg: 'Enable IPv4, IPv6 or both' };
			return;
		}
		busy = true;
		try {
			const body: Record<string, unknown> = { domain: f.domain, mode: f.mode, providerId: Number(f.cred), types, ttl: Number(f.ttl) };
			if (f.zone.trim()) body.zone = f.zone.trim();
			const r = await api<{ host: { id: number; name: string } }>('/api/hosts', { body });
			let token: { token: string; prefix: string } | undefined;
			if (f.mode === 'push') token = await api(`/api/hosts/${r.host.id}/tokens`, { body: { label: 'default' } });
			created = { name: r.host.name, token };
			await onadded();
			if (!token) onclose();
		} catch (x) {
			if (x instanceof ApiError) {
				if (x.field === 'zone') needZone = true;
				err = { field: x.field, msg: x.message };
			} else err = { msg: 'Could not reach the server' };
		} finally {
			busy = false;
		}
	}
</script>

<Modal {open} title={created ? 'Host added' : 'Add host'} {onclose} wide>
	{#if created}
		<p class="lead2"><strong class="mono">{created.name}</strong> is set up.</p>
		{#if created.token}
			<p class="lead2">Give this token to the device that reports its address. <strong>It is shown only now.</strong></p>
			<div class="code"><code>{created.token.token}</code> <CopyButton text={created!.token!.token} label="Copy token" /></div>
			<p class="hint">Webhook (preferred, keeps the token out of URLs):</p>
			<pre>curl -fsS -X POST -H "Authorization: Bearer {created.token.token}" {origin}/hook</pre>
			<p class="hint">dyndns2 (routers): server <code>{origin.replace(/^https?:\/\//, '')}</code>, path <code>/nic/update</code>, username <code>{created.token.prefix}</code>, password the part after the dot.</p>
		{:else}
			<p class="lead2">Records appear as soon as an address is known.</p>
		{/if}
	{:else}
		<form id="addhost" onsubmit={submit}>
			<Field label="Domain" hint="The full name to keep updated, e.g. home.example.com" error={err?.field === 'domain' ? err.msg : ''}>
				<input class="input mono" bind:value={f.domain} placeholder="home.example.com" autocapitalize="none" spellcheck="false" required />
			</Field>

			<fieldset class="seg">
				<legend>Where does the address come from?</legend>
				<label class:on={f.mode === 'detect'}>
					<input type="radio" bind:group={f.mode} value="detect" />
					<span><strong>This server</strong><small>KronDNS detects its own public IP</small></span>
				</label>
				<label class:on={f.mode === 'push'}>
					<input type="radio" bind:group={f.mode} value="push" />
					<span><strong>A device</strong><small>A router or script reports it with a token</small></span>
				</label>
			</fieldset>

			<div class="two">
				<Field label="Provider">
					<Select bind:value={f.kind} label="Provider" onselect={onKind} options={[
						...kinds.map((k) => ({ value: k.id, label: k.label })),
						{ value: 'strato', label: 'Strato (coming soon)', disabled: true },
						{ value: 'namecheap', label: 'Namecheap (coming soon)', disabled: true }
					]} />
				</Field>
				<Field label="Credential" error={err?.field === 'providerId' ? err.msg : ''}>
					<Select bind:value={f.cred} label="Credential" placeholder="Choose…" onselect={onCred} options={[
						...credsOfKind.map((c) => ({ value: c.id, label: c.name })),
						{ value: NEW, label: '＋ Create credential…', action: true }
					]} />
				</Field>
			</div>

			<div class="two">
				<Toggle bind:checked={f.v4} label="IPv4" description="A record" onText="On" offText="Off" />
				<Toggle bind:checked={f.v6} label="IPv6" description="AAAA record" onText="On" offText="Off" />
			</div>
			<Status tone="err" text={(err?.field === 'types') ? err.msg : ''} />

			{#if needZone}
				<Field label="Zone" hint="The domain registered at your provider, e.g. example.com" error={err?.field === 'zone' ? err.msg : ''}>
					<input class="input mono" bind:value={f.zone} placeholder="example.com" />
				</Field>
			{/if}

			<Field label="TTL (seconds)" hint="How long resolvers may cache the record. Lower reacts faster." error={err?.field === 'ttl' ? err.msg : ''}>
				<input class="input" type="number" min="60" max="86400" bind:value={f.ttl} />
			</Field>
			<Status tone="err" text={(err && !['domain', 'providerId', 'types', 'zone', 'ttl'].includes(err.field ?? '')) ? err.msg : ''} />
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<Button onclick={onclose}>Done</Button>
		{:else}
			<Button type="button" variant="secondary" onclick={onclose}>Cancel</Button>
			<Button type="submit" form="addhost" disabled={busy}>{busy ? 'Adding…' : 'Add host'}</Button>
		{/if}
	{/snippet}
</Modal>

<CredentialModal open={credOpen} {kinds} kindId={f.kind} onclose={() => (credOpen = false)} oncreated={credentialCreated} />

<style>
	.lead2 {
		margin: 0;
		color: var(--muted);
	}
	.lead2 strong {
		color: var(--text);
	}
	.hint {
		color: var(--muted);
	}
	form {
		display: grid;
		gap: 1rem;
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.75rem;
		align-items: start;
	}
	.seg {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.6rem;
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.seg legend {
		font-weight: 600;
		font-size: 0.9rem;
		margin-bottom: 0.35rem;
		padding: 0;
	}
	.seg label {
		display: flex;
		gap: 0.6rem;
		align-items: flex-start;
		padding: 0.75rem;
		border: 1px solid var(--border);
		border-radius: 0.75rem;
		background: var(--bg);
		cursor: pointer;
	}
	.seg label.on {
		border-color: var(--primary);
		box-shadow: 0 0 0 1px var(--primary);
	}
	.seg span {
		display: grid;
	}
	.seg small {
		font-size: 0.82rem;
		color: var(--muted);
	}
	@media (max-width: 560px) {
		.two,
		.seg {
			grid-template-columns: 1fr;
		}
	}
	.code {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin-bottom: 0.75rem;
	}
	.code code,
	pre {
		overflow-wrap: anywhere;
		white-space: pre-wrap;
		font-family: var(--font-mono);
		font-size: 0.85rem;
	}
	pre {
		margin: 0 0 0.75rem;
		padding: 0.6rem;
		border-radius: 0.5rem;
		background: var(--card);
	}
</style>
