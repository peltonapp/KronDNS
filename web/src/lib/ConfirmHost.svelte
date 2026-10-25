<script lang="ts">
	import Button from './Button.svelte';
	import Modal from './Modal.svelte';
	import { confirmState, settleConfirm } from './dialog.svelte';
</script>

<Modal open={confirmState.open} title={confirmState.opts.title} onclose={() => settleConfirm(false)}>
	{#if confirmState.opts.message}<p class="msg">{confirmState.opts.message}</p>{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={() => settleConfirm(false)}>Cancel</Button>
		<Button variant={confirmState.opts.danger ? 'danger' : 'primary'} onclick={() => settleConfirm(true)}>
			{confirmState.opts.confirmLabel ?? 'Confirm'}
		</Button>
	{/snippet}
</Modal>

<style>
	.msg {
		margin: 0;
		color: var(--muted);
	}
</style>
