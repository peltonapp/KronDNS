<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Status from '#lib/Status.svelte';
	import Select from '#lib/Select.svelte';

	// --- instance (admin) ------------------------------------------------
	let inst = $state({ name: '', publicUrl: '', updateCheck: false });
	let instMsg = $state('');
	let instErr = $state<{ field?: string; msg: string } | null>(null);
	let instLoaded = $state(false);

	$effect(() => {
		if (instLoaded) return;
		api<typeof inst>('/api/settings/instance').then((v) => {
			inst = v;
			instLoaded = true;
		});
	});

	async function saveInstance(e: Event) {
		e.preventDefault();
		instMsg = '';
		instErr = null;
		try {
			inst = await api('/api/settings/instance', { method: 'PUT', body: inst });
			instMsg = 'Saved';
		} catch (err) {
			instErr = err instanceof ApiError ? { field: err.field, msg: err.message } : { msg: 'Could not reach the server' };
		}
	}

	// --- audit log retention ---------------------------------------------
	const KEEP = [
		{ value: '30', label: '30 days' },
		{ value: '90', label: '90 days' },
		{ value: '180', label: '6 months' },
		{ value: '365', label: '1 year' },
		{ value: '730', label: '2 years' },
		{ value: '1825', label: '5 years' },
		{ value: '0', label: 'Forever' }
	];
	let keep = $state('365');
	let keepMsg = $state('');
	$effect(() => {
		api<{ keepDays: number }>('/api/settings/audit').then((r) => (keep = String(r.keepDays)));
	});
	async function saveKeep(v: string | number) {
		keepMsg = '';
		try {
			await api('/api/settings/audit', { method: 'PUT', body: { keepDays: Number(v) } });
			keepMsg = Number(v) === 0 ? 'Saved. Entries are kept forever.' : 'Saved. Older entries are removed daily.';
		} catch (x) {
			keepMsg = x instanceof ApiError ? x.message : 'Could not reach the server';
		}
	}
</script>

<form onsubmit={saveInstance}>
		<section>
			<div class="about">
				<h2>General</h2>
				<p>Shown in the interface and used for invite links and client URLs.</p>
			</div>
			<div class="controls">
				<Field label="Instance name" error={instErr?.field === 'name' ? instErr.msg : ''}>
					<input class="input" bind:value={inst.name} />
				</Field>
				<Field label="Public URL" error={instErr?.field === 'publicUrl' ? instErr.msg : ''}>
					<input class="input mono" bind:value={inst.publicUrl} />
				</Field>
			</div>
		</section>
		<div class="actions">
			<Button type="submit">Save instance</Button>
			<Status text={instMsg} />
		</div>
	</form>

<section>
	<div class="about">
		<h2>Audit log</h2>
		<p>How long the record of who did what is kept. The log itself is under Audit log in the menu.</p>
	</div>
	<div class="controls">
		<Field label="Keep entries for">
			<Select bind:value={keep} label="Keep entries for" options={KEEP} compact onselect={saveKeep} />
		</Field>
		<Status text={keepMsg} />
	</div>
</section>
