<script lang="ts">
	// Shows the Gravatar for an email as it would appear, fetched through our server.
	let { email, name = '' }: { email: string; name?: string } = $props();

	let status = $state<'loading' | 'ok' | 'missing' | 'error' | 'auth'>('loading');
	let src = $state('');

	$effect(() => {
		const e = email.trim();
		status = 'loading';
		const ctrl = new AbortController();
		let url = '';
		const t = setTimeout(async () => {
			try {
				const r = await fetch('/api/gravatar?email=' + encodeURIComponent(e), { signal: ctrl.signal });
				if (r.ok) {
					url = URL.createObjectURL(await r.blob());
					src = url;
					status = 'ok';
				} else status = r.status === 404 ? 'missing' : r.status === 401 ? 'auth' : 'error';
			} catch {
				if (!ctrl.signal.aborted) status = 'error';
			}
		}, 350); // let typing settle
		return () => {
			clearTimeout(t);
			ctrl.abort();
			if (url) URL.revokeObjectURL(url);
		};
	});
</script>

<div class="preview" aria-live="polite">
	<div class="pic">
		{#if status === 'ok'}
			<img {src} alt="Your Gravatar" width="72" height="72" />
		{:else}
			<span class="ph">{(name || email || '?').trim()[0]?.toUpperCase()}</span>
		{/if}
	</div>
	<small>
		{#if status === 'loading'}Looking up your Gravatar…
		{:else if status === 'ok'}This is how your picture will look.
		{:else if status === 'missing'}No Gravatar found for this email. You'll get a generated avatar.
		{:else if status === 'auth'}This preview needs an active session. Reload the page and try again.
		{:else}Could not reach Gravatar. A generated avatar will be used.{/if}
	</small>
</div>

<style>
	.preview {
		display: flex;
		align-items: center;
		gap: 1rem;
	}
	.pic {
		flex: none;
		width: 72px;
		height: 72px;
		border-radius: 50%;
		background: var(--secondary);
		box-shadow: 0 3px 0 var(--lip);
		display: grid;
		place-items: center;
		overflow: hidden;
	}
	img {
		display: block;
		width: 100%;
		height: 100%;
		object-fit: cover;
	}
	.ph {
		font-size: 1.8rem;
		font-weight: 800;
		color: var(--muted);
	}
	small {
		color: var(--muted);
	}
</style>
