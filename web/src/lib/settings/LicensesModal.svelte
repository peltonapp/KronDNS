<script lang="ts">
	import Button from '#lib/Button.svelte';
	import Badge from '#lib/Badge.svelte';
	import Modal from '#lib/Modal.svelte';
	import Pager from '#lib/Pager.svelte';
	import { Pagination } from '#lib/paginate.svelte';
	import IconSearch from '@tabler/icons-svelte/icons/search';

	let { open, onclose }: { open: boolean; onclose: () => void } = $props();

	interface Pkg { id: number; name: string; version: string; ecosystem: string; license: string; repo: string; text: string }
	interface Data {
		generatedAt: string;
		app: { name: string; url: string; repo: string; license: string };
		packages: Pkg[];
		credits: { name: string; by: string; url: string; note: string }[];
		texts: Record<string, string>;
	}
	let data = $state<Data | null>(null);
	let error = $state('');
	let q = $state('');
	const pg = new Pagination('licenses', 25);
	$effect(() => {
		void q;
		pg.page = 1;
	});

	$effect(() => {
		if (open && !data) {
			fetch('/licenses.json')
				.then((r) => (r.ok ? r.json() : Promise.reject()))
				.then((d: Data) => (data = { ...d, packages: d.packages.map((p, i) => ({ ...p, id: i })) }))
				.catch(() => (error = 'The license list is not available in this build.'));
		}
	});
	const shown = $derived(
		(data?.packages ?? []).filter((p) => {
			const n = q.trim().toLowerCase();
			return !n || p.name.toLowerCase().includes(n) || p.license.toLowerCase().includes(n) || p.ecosystem.toLowerCase().includes(n);
		})
	);
	// Repo links come from package metadata; only ever link http(s).
	const safe = (u: string) => (/^https?:\/\//.test(u) ? u : '');
</script>

<Modal {open} title="Open source licenses" {onclose} wide>
	{#if error}<p class="err" role="alert">{error}</p>{/if}
	{#if data}
		<p class="lead">
			<strong>{data.app.name}</strong> is licensed under {data.app.license}.
			<a href={data.app.url} target="_blank" rel="noopener noreferrer">{data.app.url.replace('https://', '')}</a> ·
			<a href={data.app.repo} target="_blank" rel="noopener noreferrer">Source code</a>
		</p>
		<p class="lead">It is built on the open source packages below ({data.packages.length}). Licenses were detected automatically; the full text is under each entry.</p>

		<label class="search">
			<IconSearch size={18} />
			<input class="input" placeholder="Filter by name or license" bind:value={q} aria-label="Filter licenses" />
		</label>

		<ul class="pk">
			{#each pg.slice(shown) as p (p.id)}
				<li>
					<details>
						<summary>
							<span class="n">{p.name}</span>
							<small>{p.version}</small>
							<Badge>{p.license}</Badge>
							<Badge tone="neutral">{p.ecosystem}</Badge>
						</summary>
						<div class="body">
							{#if safe(p.repo)}<a href={safe(p.repo)} target="_blank" rel="noopener noreferrer">{p.repo.replace(/^https?:\/\//, '')}</a>{/if}
							<pre>{data.texts[p.text] ?? 'No license file was found in the package. See the repository.'}</pre>
						</div>
					</details>
				</li>
			{/each}
			{#if shown.length === 0}<li class="none">Nothing matches “{q}”.</li>{/if}
		</ul>
		<Pager {pg} total={shown.length} noun="packages" />

		{#if data.credits?.length}
			<h3>Also used</h3>
			<ul class="pk">
				{#each data.credits as c}
					<li class="credit">
						<a href={c.url} target="_blank" rel="noopener noreferrer">{c.name}</a> by {c.by}
						<small>{c.note}</small>
					</li>
				{/each}
			</ul>
		{/if}
	{:else if !error}
		<p class="lead">Loading…</p>
	{/if}
	{#snippet footer()}<Button onclick={onclose}>Close</Button>{/snippet}
</Modal>

<style>
	.lead {
		margin: 0;
		color: var(--muted);
	}
	.lead strong {
		color: var(--text);
	}
	a {
		color: var(--primary);
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.search {
		position: relative;
		display: block;
	}
	.search :global(svg) {
		position: absolute;
		left: 0.8rem;
		top: 50%;
		transform: translateY(-50%);
		color: var(--muted);
		pointer-events: none;
	}
	.search :global(input) {
		padding-left: 2.4rem;
	}
	.pk {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 0.4rem;
		max-height: 45vh;
		overflow-y: auto;
	}
	.pk li {
		border: 1px solid var(--border);
		border-radius: 0.6rem;
		background: var(--bg);
	}
	summary {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
		padding: 0.55rem 0.75rem;
		cursor: pointer;
	}
	.n {
		font-weight: 700;
		overflow-wrap: anywhere;
	}
	small {
		color: var(--muted);
	}
	.body {
		display: grid;
		gap: 0.5rem;
		padding: 0 0.75rem 0.75rem;
	}
	pre {
		margin: 0;
		padding: 0.6rem;
		max-height: 14rem;
		overflow: auto;
		border-radius: 0.5rem;
		background: var(--card);
		font-family: var(--font-mono);
		font-size: 0.75rem;
		white-space: pre-wrap;
	}
	.none,
	.credit {
		padding: 0.6rem 0.75rem;
		display: grid;
		gap: 0.15rem;
	}
	h3 {
		margin: 0.5rem 0 0;
		font-size: 1rem;
	}
	.err {
		margin: 0;
		color: var(--danger);
		font-weight: 600;
	}
</style>
