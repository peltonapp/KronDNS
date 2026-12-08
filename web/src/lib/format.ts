// Input filters: characters that are not allowed simply never appear.

/** Usernames: a-z, 0-9 and underscore, lowercase, max 32. */
export const cleanUsername = (s: string) => s.toLowerCase().replace(/[^a-z0-9_]/g, '').slice(0, 32);

/** Setup code: XXXX-XXXX, with the dash inserted automatically. */
export function formatSetupCode(s: string): string {
	const c = s.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 8);
	return c.length > 4 ? `${c.slice(0, 4)}-${c.slice(4)}` : c;
}
