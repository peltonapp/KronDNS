<script lang="ts" module>
	type Check = (pw: string) => boolean;
	export const CHECKS: { label: string; ok: Check }[] = [
		{ label: 'At least 10 characters', ok: (p) => [...p].length >= 10 },
		{ label: 'A lowercase letter', ok: (p) => /\p{Ll}/u.test(p) },
		{ label: 'An uppercase letter', ok: (p) => /\p{Lu}/u.test(p) },
		{ label: 'A number', ok: (p) => /\p{Nd}/u.test(p) },
		{ label: 'A symbol', ok: (p) => /[^\p{L}\p{N}\s]/u.test(p) }
	];

	// The estimator and its dictionaries are large, so they load on first use.
	let estimator: Promise<(pw: string, inputs: string[]) => number> | undefined;
	function load() {
		estimator ??= (async () => {
			const [{ ZxcvbnFactory }, common, en] = await Promise.all([
				import('@zxcvbn-ts/core'),
				import('@zxcvbn-ts/language-common'),
				import('@zxcvbn-ts/language-en')
			]);
			const z = new ZxcvbnFactory({
				translations: en.translations,
				graphs: common.adjacencyGraphs,
				dictionary: { ...common.dictionary, ...en.dictionary }
			});
			// Offline attack on a slow hash (KronDNS stores passwords with argon2id).
			return (pw: string, inputs: string[]) => z.check(pw, inputs).crackTimes.offlineSlowHashingXPerSecond.seconds;
		})();
		return estimator;
	}

</script>

<script lang="ts">
	import { fill, formatCrackTime, tone } from './crack';
	import IconCheck from '@tabler/icons-svelte/icons/check';
	import IconX from '@tabler/icons-svelte/icons/x';

	let { password, userInputs = [] }: { password: string; userInputs?: string[] } = $props();

	let seconds = $state<number | null>(null);
	const started = $derived(password.length > 0);
	const level = $derived(seconds === null ? 'none' : tone(seconds));
	// Log scale: a full bar is about 300 years of offline cracking.
	const width = $derived(seconds === null ? 0 : fill(seconds));

	$effect(() => {
		const pw = password;
		const inputs = userInputs.filter(Boolean);
		if (!pw) {
			seconds = null;
			return;
		}
		const t = setTimeout(async () => {
			const est = await load();
			if (pw === password) seconds = est(pw, inputs);
		}, 150);
		return () => clearTimeout(t);
	});
</script>

<div class="meter">
	<div class="bar" role="progressbar" aria-label="Estimated time to crack" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(width * 100)}>
		<span class={level} style="width: {width * 100}%"></span>
	</div>
	<p class="crack" aria-live="polite">
		Time to crack:
		{#if seconds !== null}<strong class={level}>{formatCrackTime(seconds)}</strong>{:else}<strong class="dim">—</strong>{/if}
	</p>
	<ul>
		{#each CHECKS as c}
			{@const ok = c.ok(password)}
			<li class:ok class:fail={started && !ok}>
				<span class="ic">
					{#if ok}<IconCheck size={14} stroke={3} />{:else if started}<IconX size={14} stroke={3} />{/if}
				</span>
				{c.label}
			</li>
		{/each}
	</ul>
	<p class="note">An estimate for an offline attack. Length matters most: a long passphrase beats a short password full of symbols.</p>
</div>

<style>
	.meter {
		display: grid;
		gap: 0.5rem;
	}
	.bar {
		height: 0.55rem;
		border-radius: 1rem;
		background: var(--bg);
		box-shadow: inset 0 2px 0 hsl(0 0% 0% / 0.1);
		overflow: hidden;
	}
	.bar span {
		display: block;
		height: 100%;
		border-radius: 1rem;
		background: var(--border);
		transition: width 220ms ease, background 220ms ease;
	}
	.bar span.bad,
	.crack strong.bad {
		background: hsl(355 75% 52%);
	}
	.bar span.warn,
	.crack strong.warn {
		background: hsl(40 92% 50%);
	}
	.bar span.ok,
	.crack strong.ok {
		background: hsl(150 60% 40%);
	}
	/* The words use the same hues as text, not as backgrounds. */
	.crack strong {
		background: none !important;
	}
	.crack strong.bad {
		color: hsl(355 70% 48%);
	}
	.crack strong.warn {
		color: hsl(35 85% 38%);
	}
	.crack strong.ok {
		color: hsl(150 60% 32%);
	}
	.crack strong.dim {
		color: var(--muted);
	}
	@media (prefers-color-scheme: dark) {
		.crack strong.bad {
			color: hsl(355 80% 70%);
		}
		.crack strong.warn {
			color: hsl(40 90% 62%);
		}
		.crack strong.ok {
			color: hsl(150 55% 62%);
		}
	}
	.crack {
		margin: 0;
		font-size: 0.9rem;
		color: var(--muted);
	}
	ul {
		list-style: none;
		margin: 0.25rem 0 0;
		padding: 0;
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.3rem 1rem;
		font-size: 0.86rem;
		color: var(--muted);
	}
	@media (max-width: 420px) {
		ul {
			grid-template-columns: 1fr;
		}
	}
	li {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.ic {
		display: grid;
		place-items: center;
		flex: none;
		width: 1.15rem;
		height: 1.15rem;
		border-radius: 50%;
		border: 1.5px solid var(--border);
		color: white;
	}
	li.ok {
		color: var(--text);
	}
	li.ok .ic {
		background: hsl(150 60% 38%);
		border-color: hsl(150 60% 38%);
	}
	li.fail .ic {
		background: hsl(355 75% 52%);
		border-color: hsl(355 75% 52%);
	}
	.note {
		margin: 0;
		font-size: 0.8rem;
		color: var(--muted);
	}
	@media (prefers-reduced-motion: reduce) {
		.bar span {
			transition: none;
		}
	}
</style>
