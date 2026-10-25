<script lang="ts">
	// What each person wants to hear about, and how. Saved per user as soon as it changes.
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Select from '#lib/Select.svelte';
	import Status from '#lib/Status.svelte';
	import Toggle from '#lib/Toggle.svelte';
	import IconSend from '@tabler/icons-svelte/icons/send';
	import PushChannels from '#lib/settings/PushChannels.svelte';

	interface Prefs {
		onFailed: boolean;
		onIpChange: boolean;
		onFlap: boolean;
		flapCount: number;
		flapHours: number;
		email: boolean;
	}
	interface State {
		prefs: Prefs;
		email: { address: string; hasAddress: boolean; smtpReady: boolean };
	}

	let st = $state<State | null>(null);
	let msg = $state('');
	let err = $state('');
	let testing = $state(false);

	const COUNTS = [2, 3, 4, 5, 10, 20].map((n) => ({ value: String(n), label: `${n} times` }));
	const HOURS = [
		{ value: '1', label: '1 hour' },
		{ value: '6', label: '6 hours' },
		{ value: '12', label: '12 hours' },
		{ value: '24', label: '24 hours' },
		{ value: '72', label: '3 days' },
		{ value: '168', label: '7 days' }
	];

	$effect(() => {
		api<State>('/api/notifications')
			.then((s) => (st = s))
			.catch((x) => (err = x instanceof ApiError ? x.message : 'Could not reach the server'));
	});

	async function set(patch: Partial<Prefs>) {
		if (!st) return;
		const before = st.prefs;
		const next = { ...before, ...patch };
		st.prefs = next;
		msg = err = '';
		try {
			await api('/api/notifications', { method: 'PUT', body: next });
			msg = 'Saved.';
		} catch (x) {
			st.prefs = before;
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}

	async function test() {
		testing = true;
		msg = err = '';
		try {
			await api('/api/notifications/test', { method: 'POST' });
			msg = `Test sent to ${st?.email.address}. It can take a minute to arrive.`;
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		} finally {
			testing = false;
		}
	}

	const ready = $derived(!!st && st.email.hasAddress && st.email.smtpReady);
</script>

<section>
	<div class="about">
		<h2>Alert me when</h2>
		<p>Each person chooses for themselves. These apply to your own domains only.</p>
	</div>
	<div class="controls">
		{#if st}
			<Toggle
				bind:checked={() => st!.prefs.onFailed, (v) => set({ onFailed: v })}
				label="A domain update fails"
				description="After KronDNS has retried and given up, with the reason. One message per problem, not one per attempt."
			/>
			<Toggle
				bind:checked={() => st!.prefs.onIpChange, (v) => set({ onIpChange: v })}
				label="My IP address changes"
				description="With the old and the new address. Several hosts changing together arrive as one message."
			/>
			<div class="flap">
				<Toggle
					bind:checked={() => st!.prefs.onFlap, (v) => set({ onFlap: v })}
					label="My IP address changes too often"
					description="A sign of an unstable connection. You are told once per period for each host."
				/>
				<div class="when" class:off={!st.prefs.onFlap}>
					<span>Alert after</span>
					<Select
						value={String(st.prefs.flapCount)}
						options={COUNTS}
						label="Number of changes"
						compact
						disabled={!st.prefs.onFlap}
						onselect={(v) => set({ flapCount: Number(v) })}
					/>
					<span>within</span>
					<Select
						value={String(st.prefs.flapHours)}
						options={HOURS}
						label="Period"
						compact
						disabled={!st.prefs.onFlap}
						onselect={(v) => set({ flapHours: Number(v) })}
					/>
				</div>
			</div>
		{/if}
		<Status text={err || msg} tone={err ? 'err' : 'ok'} />
	</div>
</section>

<section>
	<div class="about">
		<h2>How</h2>
		<p>By email, and optionally as a push notification on your phone (below).</p>
	</div>
	<div class="controls">
		{#if st}
			<Toggle
				bind:checked={() => st!.prefs.email, (v) => set({ email: v })}
				label="Email"
				description={st.email.hasAddress ? `Sent to ${st.email.address}.` : 'Your account has no email address.'}
			/>
			{#if !st.email.hasAddress}
				<p class="warn">Add an email address to your profile (Settings, Profile) to receive alerts.</p>
			{:else if !st.email.smtpReady}
				<p class="warn">This instance cannot send email yet. An admin sets it up under Settings, Email.</p>
			{/if}
			<div class="row">
				<Button type="button" variant="secondary" onclick={test} disabled={testing || !ready}><IconSend size={18} /> {testing ? 'Sending…' : 'Send a test alert'}</Button>
			</div>
		{/if}
	</div>
</section>

<PushChannels />

<style>
	.flap {
		display: grid;
		gap: 0.6rem;
	}
	.when {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		flex-wrap: wrap;
		padding-left: 0.25rem;
		color: var(--text);
	}
	.when.off {
		color: var(--muted);
	}
	.warn {
		margin: 0;
		color: var(--warn-text);
		font-weight: 600;
		font-size: 0.9rem;
	}
</style>
