import { SvelteSet } from 'svelte/reactivity';

/**
 * Which rows of a list are selected. A click on a row's checkbox toggles it; a click
 * with Shift held gives every row between the previous click and this one the same
 * state (in the order the list is shown, across pages), like a mail client.
 */
export class Selection<K extends string | number = number> {
	private set = new SvelteSet<K>();
	private anchor: K | null = null;

	get count() {
		return this.set.size;
	}
	get keys(): K[] {
		return [...this.set];
	}
	/** The row of the last click, where a Shift-click range starts. */
	get anchorKey(): K | null {
		return this.anchor;
	}
	has(k: K) {
		return this.set.has(k);
	}

	click(k: K, order: K[], shift: boolean) {
		const on = !this.set.has(k);
		const from = shift && this.anchor !== null ? order.indexOf(this.anchor) : -1;
		const to = order.indexOf(k);
		if (from >= 0 && to >= 0) {
			const [lo, hi] = from < to ? [from, to] : [to, from];
			for (let i = lo; i <= hi; i++) this.write(order[i], on);
		} else this.write(k, on);
		this.anchor = k;
	}

	/** Select or clear all of `keys` (the header checkbox, or "select all 40"). */
	setMany(keys: K[], on: boolean) {
		for (const k of keys) this.write(k, on);
		this.anchor = keys.length ? keys[keys.length - 1] : null;
	}

	clear() {
		this.set.clear();
		this.anchor = null;
	}

	/** Forget rows that no longer exist, e.g. after they were deleted. */
	prune(valid: K[]) {
		const ok = new Set(valid);
		for (const k of [...this.set]) if (!ok.has(k)) this.set.delete(k);
		if (this.anchor !== null && !ok.has(this.anchor)) this.anchor = null;
	}

	private write(k: K, on: boolean) {
		if (on) this.set.add(k);
		else this.set.delete(k);
	}
}
