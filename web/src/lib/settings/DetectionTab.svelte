<script lang="ts">
	import Status from '#lib/Status.svelte';
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import IntervalSlider from '#lib/settings/IntervalSlider.svelte';

	let https = $state('');
	let stun = $state('');
	let defaults = $state<{ stun: string[]; https: string[] }>({ stun: [], https: [] });
	let msg = $state('');
	let err = $state('');
	const lines = (v: string) => v.split('\n').map((l) => l.trim()).filter(Boolean);

	$effect(() => {
		api<{ stun: string[]; https: string[]; defaults: { stun: string[]; https: string[] } }>('/api/settings/ip-sources').then((r) => {
			https = r.https.join('\n');
			stun = r.stun.join('\n');
			defaults = r.defaults;
		});
	});

	async function save(e: Event) {
		e.preventDefault();
		msg = err = '';
		try {
			await api('/api/settings/ip-sources', { method: 'PUT', body: { https: lines(https), stun: lines(stun) } });
			msg = 'Saved. Used from the next detection.';
		} catch (x) {
			err = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
	function reset() {
		https = defaults.https.join('\n');
		stun = defaults.stun.join('\n');
	}
</script>

<section>
	<div class="about">
		<h2>How often</h2>
		<p>How often KronDNS looks up this server's public address, for hosts set to <em>auto-detect</em>. Pick as often as every 10 seconds, or all the way to the right for no schedule at all.</p>
		<p>Records are only touched when the address really changed, so a short interval costs the providers nothing.</p>
	</div>
	<div class="controls wide">
		<IntervalSlider />
	</div>
</section>

<form onsubmit={save}>
	<section>
		<div class="about">
			<h2>How your address is found</h2>
			<p>
				Only used by hosts set to <em>auto-detect</em>. KronDNS asks several independent sources for this server's public
				address and trusts it only when <strong>at least two agree</strong>, so one broken or dishonest service cannot
				change your DNS.
			</p>
			<p>
				<strong>HTTPS echo endpoints</strong> are web services that reply with the IP address they see you connecting
				from. They learn only this server's public IP.
			</p>
			<p>
				<strong>STUN</strong> is a small UDP protocol, originally built for video calls, where a public server tells you
				the address your traffic comes from. It is fast, needs no HTTP, and gives a second kind of opinion. It needs
				outbound UDP, so leave it empty if your network blocks that.
			</p>
			<p>You can run your own echo endpoint to avoid third parties entirely.</p>
		</div>
		<div class="controls">
			<Field label="HTTPS echo endpoints" hint="One https:// URL per line. At least one." error={err}>
				<textarea class="input" rows="5" bind:value={https} spellcheck="false"></textarea>
			</Field>
			<Field label="STUN servers" hint="host:port, one per line. Optional.">
				<textarea class="input" rows="4" bind:value={stun} spellcheck="false"></textarea>
			</Field>
			<div class="row">
				<Button type="submit">Save sources</Button>
				<Button type="button" variant="secondary" onclick={reset}>Reset to defaults</Button>
			</div>
			<Status text={msg} />
		</div>
	</section>
</form>
