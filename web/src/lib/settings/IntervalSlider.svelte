<script lang="ts">
	// How often KronDNS looks up its own public address. Left is as often as is reasonable,
	// right is never on a schedule. Saved when the handle is let go.
	import { api, ApiError } from '#lib/api';
	import Status from '#lib/Status.svelte';
	import { INTERVAL_STOPS, intervalLabel, nearestStop } from '#lib/interval';

	let stop = $state(0);
	let saved = $state<number | null>(null); // the stop that is stored
	let msg = $state('');
	let err = $state('');
	let loaded = $state(false);

	const seconds = $derived(INTERVAL_STOPS[stop]);
	const manual = $derived(seconds === 0);

	$effect(() => {
		api<{ seconds: number }>('/api/settings/detect').then((r) => {
			stop = nearestStop(r.seconds);
			saved = stop;
			loaded = true;
		});
	});

	async function save() {
		if (stop === saved) return;
		msg = err = '';
		try {
			await api('/api/settings/detect', { method: 'PUT', body: { seconds } });
			saved = stop;
			msg = manual ? 'Saved. Nothing is checked on a schedule now.' : `Saved. Checking every ${intervalLabel(seconds)}.`;
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
	function keys(e: KeyboardEvent) {
		if (['Home', 'End', 'PageUp', 'PageDown'].includes(e.key)) setTimeout(save); // the value moved by a keyboard jump
	}
</script>

<div class="slider">
	<div class="head">
		<strong class="now" aria-live="polite">{manual ? 'Manual only' : `Every ${intervalLabel(seconds)}`}</strong>
	</div>
	<input
		type="range"
		min="0"
		max={INTERVAL_STOPS.length - 1}
		step="1"
		bind:value={stop}
		disabled={!loaded}
		aria-label="How often to check for a new address"
		aria-valuetext={manual ? 'Manual only' : `Every ${intervalLabel(seconds)}`}
		onchange={save}
		onkeyup={keys}
	/>
	<div class="ends"><span>Often</span><span>Manual</span></div>
	<p class="note">
		{#if manual}
			KronDNS never looks up the address by itself. Records change only when you press <em>Update now</em>, call the webhook, or a device reports its address.
		{:else if seconds < 30}
			That asks the echo services every {intervalLabel(seconds)}. They are free services run by others and may block an address that asks this often; 1 minute or more is kinder.
		{:else if seconds < 60}
			Frequent, but fine for the echo services.
		{:else}
			A new address is noticed within about {intervalLabel(seconds)}. Devices that report their address and the webhook are not affected by this setting.
		{/if}
	</p>
	<Status text={err || msg} tone={err ? 'err' : 'ok'} />
</div>

<style>
	.slider {
		display: grid;
		gap: 0.5rem;
	}
	.now {
		font-size: 1.1rem;
	}
	input[type='range'] {
		width: 100%;
		accent-color: var(--primary);
		height: 1.6rem;
		cursor: pointer;
	}
	input[type='range']:disabled {
		cursor: default;
		opacity: 0.5;
	}
	.ends {
		display: flex;
		justify-content: space-between;
		color: var(--muted);
		font-size: 0.82rem;
		font-weight: 600;
	}
	.note {
		margin: 0;
		color: var(--muted);
		font-size: 0.9rem;
	}
</style>
