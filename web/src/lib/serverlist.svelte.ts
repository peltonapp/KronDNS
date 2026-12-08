import { untrack } from 'svelte';
import { api, ApiError } from './api';
import { Pagination } from './paginate.svelte';
import { Selection } from './selection.svelte';

interface Page<T> {
	items: T[];
	total: number;
	page: number;
	size: number;
	selectable?: number;
}

/**
 * One list whose paging, sorting and search happen on the server: the page, the page
 * size, the sort and the search words go in the query string and only that page comes
 * back. It also owns the selection, so "select all 240" and Shift-click ranges work
 * across pages without ever loading every row.
 *
 * Create it in a component's script (it registers effects), keyed by a name that
 * remembers the page size.
 */
export class ServerList<T extends object, K extends string | number = number> {
	readonly pg: Pagination;
	readonly sel = new Selection<K>();

	/** What the search box holds; the list follows 250 ms after typing stops. */
	q = $state('');
	/** The search the list is currently showing. */
	applied = $state('');
	sort = $state('');
	items = $state<T[] | null>(null); // null until the first answer
	total = $state(0);
	/** How many matching rows a bulk action may cover (fewer than total for e.g. your own account). */
	selectable = $state(0);
	error = $state('');
	/** The whole last answer, for endpoints that send more than the page (backup settings). */
	raw = $state<any>(null);
	loading = $state(false);

	private seq = 0;
	private lastSort: string | null = null;
	private extra: () => Record<string, string>;
	private path: string;
	private idOf: (item: T) => K;
	private every: number;
	private pick: (r: Record<string, unknown>) => Page<T>;

	constructor(
		key: string,
		path: string,
		opts: {
			/** Extra query parameters (a filter the page keeps outside the search box). */
			params?: () => Record<string, string>;
			/** Refresh every this many ms (for lists a background worker changes). */
			poll?: number;
			id?: (item: T) => K;
			size?: number;
			/** The sort to start with when none is remembered. */
			sort?: string;
		} = {}
	) {
		this.pg = new Pagination(key, opts.size ?? 10);
		// The order the person picked last time (SortSelect keeps it under this key), so the
		// first request is already the right one and does not wait for the control to mount.
		let saved = '';
		try {
			saved = localStorage.getItem(`krondns.sort.${key}`) ?? '';
		} catch {
			// no storage: the default order
		}
		this.sort = saved || opts.sort || '';
		this.path = path;
		this.extra = opts.params ?? (() => ({}));
		this.every = opts.poll ?? 0;
		this.idOf = opts.id ?? ((i) => (i as { id: K }).id);
		this.pick = (r) => r as unknown as Page<T>;

		// Typing waits for a pause, then starts again from the first page.
		$effect(() => {
			const v = this.q;
			const id = setTimeout(() => {
				if (v.trim() === this.applied.trim()) return;
				this.applied = v;
				this.pg.page = 1;
				this.sel.clear(); // the selection is about what is on screen
			}, 250);
			return () => clearTimeout(id);
		});

		// A different order starts from the first page.
		$effect(() => {
			const s = this.sort;
			untrack(() => {
				if (this.lastSort !== null && this.lastSort !== s) this.pg.page = 1;
				this.lastSort = s;
			});
		});

		$effect(() => {
			void [this.pg.page, this.pg.size, this.sort, this.applied, JSON.stringify(this.extra())];
			if (!this.sort) return;
			untrack(() => void this.load());
		});

		$effect(() => {
			if (!this.every) return;
			const t = setInterval(() => void this.load(), this.every);
			return () => clearInterval(t);
		});
	}

	/** The query string for the current view (or, with ids, for every matching row). */
	private qs(extra: Record<string, string> = {}) {
		const p = new URLSearchParams({ page: String(this.pg.page), size: String(this.pg.size), sort: this.sort });
		if (this.applied.trim()) p.set('q', this.applied.trim());
		for (const [k, v] of Object.entries({ ...this.extra(), ...extra })) p.set(k, v);
		return p.toString();
	}

	/** Re-read the current page. The answer of an older request never overwrites a newer one. */
	async load(): Promise<Page<T> | null> {
		const mine = ++this.seq;
		this.loading = true;
		try {
			const r = this.pick(await api(`${this.path}?${this.qs()}`));
			if (mine !== this.seq) return null;
			this.raw = r;
			this.items = r.items;
			this.total = r.total;
			this.selectable = r.selectable ?? r.total;
			this.error = '';
			if (r.page !== this.pg.page) this.pg.page = r.page; // a page past the end shows the last one
			return r;
		} catch (e) {
			if (mine === this.seq) this.error = e instanceof ApiError ? e.message : 'Could not load the list';
			return null;
		} finally {
			if (mine === this.seq) this.loading = false;
		}
	}

	/** True when there is nothing at all (not merely nothing matching the search). */
	get empty() {
		return this.items !== null && this.total === 0 && !this.applied.trim();
	}
	get noMatch() {
		return this.items !== null && this.total === 0 && !!this.applied.trim();
	}
	get ids(): K[] {
		return (this.items ?? []).map(this.idOf);
	}

	/** The ids of every row that matches the current search, in list order. */
	async allIds(): Promise<K[]> {
		const r = await api<{ ids: K[] }>(`${this.path}?${this.qs({ ids: '1' })}`);
		return r.ids;
	}

	/** A click on a row's checkbox. A range that leaves this page needs the whole order. */
	async click(k: K, shift: boolean) {
		let order = this.ids;
		if (shift && this.sel.anchorKey !== null && !order.includes(this.sel.anchorKey)) {
			try {
				order = await this.allIds();
			} catch {
				// no range then: a plain click still works
			}
		}
		this.sel.click(k, order, shift);
	}

	async selectAll() {
		this.sel.setMany(await this.allIds(), true);
	}

	/** After rows were deleted: drop the selection and re-read (the page may now be past the end). */
	async afterRemoval() {
		this.sel.clear();
		await this.load();
	}
}
