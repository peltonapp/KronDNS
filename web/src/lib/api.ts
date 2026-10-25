export class ApiError extends Error {
	constructor(
		public status: number,
		message: string,
		public field?: string
	) {
		super(message);
	}
}

export interface User {
	id: number;
	username: string;
	displayName: string;
	email?: string;
	role: 'admin' | 'user';
	avatarSource: 'initials' | 'gravatar';
	/** True until the account has seen the welcome animation. */
	welcome: boolean;
	theme: 'auto' | 'light' | 'dark';
}

export async function api<T = unknown>(
	path: string,
	opts: { method?: string; body?: unknown } = {}
): Promise<T> {
	const res = await fetch(path, {
		method: opts.method ?? (opts.body === undefined ? 'GET' : 'POST'),
		headers: opts.body === undefined ? undefined : { 'Content-Type': 'application/json' },
		body: opts.body === undefined ? undefined : JSON.stringify(opts.body)
	});
	if (res.status === 204) return undefined as T;
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(res.status, data.error ?? res.statusText, data.field);
	return data as T;
}
