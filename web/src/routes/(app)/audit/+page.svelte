<script lang="ts">
	import PageHeader from '#lib/PageHeader.svelte';
	import { goto } from '$app/navigation';
	import AuditList from '#lib/audit/AuditList.svelte';
	import Button from '#lib/Button.svelte';
	import IconDownload from '@tabler/icons-svelte/icons/download';

	let { data } = $props();
	$effect(() => {
		if (data.user && data.user.role !== 'admin') goto('/');
	});
	let list = $state<ReturnType<typeof AuditList> | null>(null);
	const exportUrl = () => {
		const q = list?.query() ?? '';
		return '/api/audit/export' + (q ? `?q=${encodeURIComponent(q)}` : '');
	};
</script>

<svelte:head><title>Audit log · KronDNS</title></svelte:head>

<PageHeader
	title="Audit log"
	lead="Who did what, and when: sign-ins, account and host changes, sharing, credentials, settings, backups and updates. Entries are only ever added; the oldest are removed after the period set under Settings, Instance. Secrets are never recorded."
>
	{#snippet actions()}
		<Button variant="secondary" href={exportUrl()}><IconDownload size={18} /> Export CSV</Button>
	{/snippet}
</PageHeader>

<AuditList bind:this={list} path="/api/audit" storageKey="audit" />
