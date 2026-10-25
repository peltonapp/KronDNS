<script lang="ts">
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

<div class="top">
	<h1>Audit log</h1>
	<Button variant="secondary" href={exportUrl()}><IconDownload size={18} /> Export CSV</Button>
</div>
<p class="lead">
	Who did what, and when: sign-ins, account and host changes, sharing, credentials, settings, backups and updates.
	Entries are only ever added; the oldest are removed after the period set under Settings, Instance. Secrets are never recorded.
</p>

<AuditList bind:this={list} path="/api/audit" storageKey="audit" />

<style>
	.top {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1 {
		margin: 0;
	}
	.lead {
		color: var(--muted);
		margin: 0.5rem 0 1.5rem;
		max-width: 46rem;
	}
</style>
