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
	<div class="row">
		<strong class="now" aria-live="polite">{manual ? 'Manual only' : `Every ${intervalLabel(seconds)}`}</strong>
		<span class="ends" aria-hidden="true">often ← → manual</span>
	</div>
	<input
		type="range"
		min="0"
		max={INTERVAL_STOPS.length - 1}
		step="1"
		bind:value={stop}
		style="--p: {(stop / (INTERVAL_STOPS.length - 1)) * 100}%"
		disabled={!loaded}
		aria-label="How often to check for a new address"
		aria-valuetext={manual ? 'Manual only' : `Every ${intervalLabel(seconds)}`}
		onchange={save}
		onkeyup={keys}
	/>
	<p class="note">
		{#if manual}
			Never by itself: only <em>Update now</em>, the webhook or a reporting device change records.
		{:else if seconds < 30}
			Very often: the free echo services may block an address that asks every {intervalLabel(seconds)}. 1 minute or more is kinder.
		{:else if seconds < 60}
			Frequent, but fine for the echo services.
		{:else}
			A new address is noticed within about {intervalLabel(seconds)}. The webhook and reporting devices are not affected.
		{/if}
	</p>
	<Status text={err || msg} tone={err ? 'err' : 'ok'} />
</div>

<style>
	.slider {
		display: grid;
		gap: 0.4rem;
	}
	.row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.75rem;
	}
	.now {
		font-size: 1rem;
	}
	.ends {
		color: var(--muted);
		font-size: 0.78rem;
		font-weight: 600;
	}

	/* A chunky key on a recessed track, like the buttons and the progress bars. */
	input[type='range'] {
		--track: 0.6rem;
		--w: 1.5rem;
		--h: 1.25rem;
		appearance: none;
		-webkit-appearance: none;
		width: 100%;
		height: 1.6rem;
		margin: 0;
		padding: 0;
		background: transparent;
		cursor: pointer;
		touch-action: pan-y;
	}
	input[type='range']:focus {
		outline: none;
	}
	input[type='range']::-webkit-slider-runnable-track {
		height: var(--track);
		border-radius: 1rem;
		background: linear-gradient(to right, var(--primary) var(--p), var(--bg) var(--p));
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
	}
	input[type='range']::-moz-range-track {
		height: var(--track);
		border-radius: 1rem;
		background: linear-gradient(to right, var(--primary) var(--p), var(--bg) var(--p));
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
	}
	input[type='range']::-webkit-slider-thumb {
		-webkit-appearance: none;
		width: var(--w);
		height: var(--h);
		margin-top: calc((var(--track) - var(--h)) / 2 - 2px);
		border: 0;
		border-radius: 0.5rem;
		background: var(--primary);
		box-shadow: 0 3px 0 var(--primary-lip);
		transition: transform 80ms ease, box-shadow 80ms ease;
	}
	input[type='range']::-moz-range-thumb {
		width: var(--w);
		height: var(--h);
		border: 0;
		border-radius: 0.5rem;
		background: var(--primary);
		box-shadow: 0 3px 0 var(--primary-lip);
		transition: transform 80ms ease, box-shadow 80ms ease;
	}
	input[type='range']:active::-webkit-slider-thumb {
		transform: translateY(2px);
		box-shadow: 0 1px 0 var(--primary-lip);
	}
	input[type='range']:active::-moz-range-thumb {
		transform: translateY(2px);
		box-shadow: 0 1px 0 var(--primary-lip);
	}
	input[type='range']:focus-visible::-webkit-slider-thumb {
		outline: 2px solid var(--primary);
		outline-offset: 3px;
	}
	input[type='range']:focus-visible::-moz-range-thumb {
		outline: 2px solid var(--primary);
		outline-offset: 3px;
	}
	input[type='range']:disabled {
		cursor: default;
		opacity: 0.5;
	}
	@media (prefers-reduced-motion: reduce) {
		input[type='range']::-webkit-slider-thumb,
		input[type='range']::-moz-range-thumb {
			transition: none;
		}
	}
	.note {
		margin: 0;
		color: var(--muted);
		font-size: 0.85rem;
	}
</style>
