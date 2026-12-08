<script lang="ts">
	// What has been done to one host, by whom. Everyone who can see the host can see this.
	import AuditList from '#lib/audit/AuditList.svelte';
	import Button from '#lib/Button.svelte';
	import Modal from '#lib/Modal.svelte';

	let { host, onclose }: { host: { id: number; name: string } | null; onclose: () => void } = $props();
</script>

<Modal open={host !== null} title={host ? `History of ${host.name}` : ''} {onclose} wide>
	{#if host}
		{#key host.id}
			<AuditList path="/api/hosts/{host.id}/audit" storageKey="hostaudit" search={false} empty="Nothing has been recorded for this host yet." />
		{/key}
	{/if}
	{#snippet footer()}
		<Button onclick={onclose}>Close</Button>
	{/snippet}
</Modal>
