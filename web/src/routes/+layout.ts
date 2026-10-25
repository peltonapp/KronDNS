import { redirect } from '@sveltejs/kit';
import type { User } from '#lib/api';

export const ssr = false;
export const prerender = false;

export async function load({ url, fetch }) {
	const status = await (await fetch('/api/setup/status')).json();
	if (status.needsSetup) {
		if (url.pathname !== '/setup') redirect(307, '/setup');
		return { user: null as User | null, needsSetup: true, defaults: status.defaults, instanceName: 'KronDNS' };
	}
	if (url.pathname === '/setup') redirect(307, '/');

	const res = await fetch('/api/auth/me');
	const user: User | null = res.ok ? await res.json() : null;
	const isInvite = url.pathname.startsWith('/invite/');
	if (!user && url.pathname !== '/login' && !isInvite) redirect(307, '/login');
	if (user && (url.pathname === '/login' || isInvite)) redirect(307, '/');
	// The welcome overlay needs the instance name on its very first frame.
	let instanceName = 'KronDNS';
	if (user?.welcome) {
		const about = await fetch('/api/about');
		if (about.ok) instanceName = (await about.json()).instanceName;
	}
	return { user, needsSetup: false, defaults: null, instanceName };
}
