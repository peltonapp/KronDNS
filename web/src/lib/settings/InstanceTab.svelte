<script lang="ts">
	import { api, ApiError } from '#lib/api';
	import Button from '#lib/Button.svelte';
	import Field from '#lib/Field.svelte';
	import Status from '#lib/Status.svelte';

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
