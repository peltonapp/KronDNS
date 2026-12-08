<script lang="ts">
	import { api } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Logo from '#lib/Logo.svelte';
	import IconScale from '@tabler/icons-svelte/icons/license';
	import IconPlay from '@tabler/icons-svelte/icons/player-play';
	import LicensesModal from './LicensesModal.svelte';
	import UpdateBlock from './UpdateBlock.svelte';

	let version = $state('');
	let open = $state(false);
	$effect(() => {
		api<{ version: string }>('/api/about').then((r) => (version = r.version)).catch(() => {});
	});
</script>

<section>
	<div class="about">
		<div class="mark"><Logo size={96} intro label="KronDNS logo" /></div>
		<h2>KronDNS</h2>
		<p>Self-hosted dynamic DNS that keeps your records up to date.</p>
	</div>
	<div class="controls">
		<dl>
			<dt>Version</dt><dd class="mono">{version || '…'}</dd>
			<dt>Website</dt><dd><a href="https://krondns.net" target="_blank" rel="noopener noreferrer">krondns.net</a></dd>
			<dt>Source code</dt><dd><a href="https://github.com/peltonapp/KronDNS" target="_blank" rel="noopener noreferrer">github.com/peltonapp/KronDNS</a></dd>
			<dt>License</dt><dd>AGPL-3.0-or-later</dd>
		</dl>
		<div class="row">
			<Button variant="secondary" onclick={() => (open = true)}><IconScale size={18} /> Open source licenses</Button>
			<Button variant="secondary" href="/animation"><IconPlay size={18} /> Replay welcome animation</Button>
		</div>
	</div>
</section>

<UpdateBlock />

<LicensesModal {open} onclose={() => (open = false)} />

<style>
	.mark {
		margin-bottom: 0.75rem;
	}
	dl {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: 0.5rem 1.5rem;
		margin: 0;
	}
	dt {
		color: var(--muted);
	}
	dd {
		margin: 0;
	}
	a {
		color: var(--primary);
		font-weight: 600;
	}
</style>
