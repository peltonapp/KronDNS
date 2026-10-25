import { ApiError } from './api';

export interface BulkResult<T> {
	done: number;
	failed: { item: T; message: string }[];
}

/**
 * Run an action on each item one after another (a bulk action over endpoints that handle
 * one row), collecting what failed instead of stopping at the first error.
 */
export async function runBulk<T>(items: T[], action: (item: T) => Promise<unknown>): Promise<BulkResult<T>> {
	const out: BulkResult<T> = { done: 0, failed: [] };
	for (const item of items) {
		try {
			await action(item);
			out.done++;
		} catch (x) {
			out.failed.push({ item, message: x instanceof ApiError ? x.message : 'could not reach the server' });
		}
	}
	return out;
}

/** "3 deleted" or "2 deleted, 1 failed: <first reason>". */
export function summarize(verb: string, r: BulkResult<unknown>): string {
	if (r.failed.length === 0) return `${r.done} ${verb}.`;
	return `${r.done} ${verb}, ${r.failed.length} failed: ${r.failed[0].message}`;
}
