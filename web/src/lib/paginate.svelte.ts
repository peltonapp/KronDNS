// Page state for a list, with the page size remembered per list.
export const PAGE_SIZES = [10, 25, 50, 100];

export class Pagination {
	page = $state(1);
	size = $state(10);
	readonly key: string;

	constructor(key: string, size = 10) {
		this.key = key;
		this.size = size;
		try {
			const saved = Number(localStorage.getItem(`krondns.pagesize.${key}`));
			if (PAGE_SIZES.includes(saved)) this.size = saved;
		} catch {
			// no storage: the default size is fine
		}
	}

	pages(total: number) {
		return Math.max(1, Math.ceil(total / this.size));
	}

	/** The items on the current page. A page past the end shows the last one. */
	slice<T>(items: T[]): T[] {
		const page = Math.min(this.page, this.pages(items.length));
		return items.slice((page - 1) * this.size, page * this.size);
	}

	setSize(size: number) {
		const first = (this.page - 1) * this.size; // keep the first visible row in view
		this.size = size;
		this.page = Math.floor(first / size) + 1;
		try {
			localStorage.setItem(`krondns.pagesize.${this.key}`, String(size));
		} catch {
			// not remembered
		}
	}
}
