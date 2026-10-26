// Turns an audit-log entry into a sentence. Entries store an action code, names and a little
// detail; the wording lives here, so it can improve without touching what was recorded.

export interface Entry {
	id: number;
	at: string;
	actor: string;
	action: string;
	targetType: string;
	target: string;
	hostId?: number;
	detail: Record<string, unknown>;
	ip?: string;
}

type Tone = 'ok' | 'warn' | 'bad' | 'neutral';

const d = (e: Entry, k: string) => (e.detail?.[k] === undefined ? '' : String(e.detail[k]));

const PHRASES: Record<string, (e: Entry) => [string, Tone]> = {
	'auth.login': (e) => [`signed in${d(e, 'method') && d(e, 'method') !== 'password' ? ` with ${d(e, 'method')}` : ''}`, 'neutral'],
	'auth.login_failed': (e) => [e.actor ? `failed the ${d(e, 'step') || 'sign-in'}` : `failed sign-in for “${e.target}”`, 'bad'],
	'auth.password_changed': () => ['changed the password', 'warn'],
	'auth.totp_enabled': () => ['turned on two-factor sign-in', 'ok'],
	'auth.totp_disabled': () => ['turned off two-factor sign-in', 'warn'],
	'auth.recovery_codes_renewed': () => ['made new recovery codes', 'warn'],
	'auth.passkey_added': (e) => [`added the passkey “${d(e, 'name')}”`, 'ok'],
	'auth.passkey_removed': () => ['removed a passkey', 'warn'],
	'auth.sessions_revoked': (e) => [`signed out ${e.target}`, 'warn'],
	'setup.complete': () => ['finished the setup', 'ok'],
	'user.create': (e) => [`created the account ${e.target} (${d(e, 'role')})`, 'ok'],
	'user.delete': (e) => [`deleted the account ${e.target}`, 'bad'],
	'user.role': (e) => [`changed ${e.target} from ${d(e, 'from')} to ${d(e, 'to')}`, 'warn'],
	'invite.create': (e) => [`invited ${e.target} as ${d(e, 'role')}`, 'neutral'],
	'invite.revoke': (e) => [`revoked ${e.target}`, 'neutral'],
	'invite.accept': (e) => [`joined as ${e.target} (${d(e, 'role')})`, 'ok'],
	'host.create': (e) => [`added the host ${e.target}`, 'ok'],
	'host.delete': (e) => [`deleted the host ${e.target}`, 'bad'],
	'host.sync': (e) => [`updated ${e.target} now`, 'neutral'],
	'host.share': (e) => [`shared ${e.target} with ${d(e, 'with')} as ${d(e, 'role')}`, 'warn'],
	'host.unshare': (e) => [`stopped sharing ${e.target} with ${d(e, 'from')}`, 'warn'],
	'host.token_create': (e) => [`created the token ${d(e, 'token')} for ${e.target}`, 'neutral'],
	'host.token_revoke': (e) => [`revoked a token of ${e.target}`, 'neutral'],
	'record.create': (e) => [`added the ${d(e, 'type')} record ${d(e, 'name')} to ${e.target}`, 'neutral'],
	'record.delete': (e) => [`removed the ${d(e, 'type')} record of ${e.target}`, 'warn'],
	'credential.create': (e) => [`added the credential ${e.target} (${d(e, 'provider')})`, 'ok'],
	'credential.update': (e) => [`changed the credential ${e.target}`, 'ok'],
	'credential.delete': (e) => [`deleted the credential ${e.target}`, 'warn'],
	'token.create': (e) => [`created the webhook token ${e.target}`, 'neutral'],
	'token.revoke': (e) => [`revoked ${e.target}`, 'neutral'],
	'backup.create': () => ['made a backup', 'ok'],
	'backup.upload': () => ['uploaded a backup', 'neutral'],
	'backup.delete': (e) => [`deleted the backup ${e.target}`, 'warn'],
	'backup.restore': (e) => [`restored the backup ${e.target}`, 'bad'],
	'auth.login_blocked': (e) => [`was blocked from signing in as ${e.target} for 15 minutes after repeated failures`, 'warn'],
	'update.apply': () => ['started an update', 'warn']
};

/** The sentence for an entry, without the name of who did it, and how much attention it deserves. */
export function describe(e: Entry): { text: string; tone: Tone } {
	const f = PHRASES[e.action];
	if (f) {
		const [text, tone] = f(e);
		return { text, tone };
	}
	if (e.action.startsWith('settings.')) {
		return { text: `changed the ${e.target.toLowerCase()} settings`, tone: 'neutral' };
	}
	return { text: `${e.action}${e.target ? ' ' + e.target : ''}`, tone: 'neutral' };
}

/** The filters the log search understands, for the search box's help. */
export const AUDIT_HINTS = [
	{ key: 'action', values: ['auth', 'host', 'user', 'credential', 'backup', 'settings'], text: 'What was done; auth, host… cover a whole group, host.share just that' },
	{ key: 'actor', values: [], text: 'Who did it, e.g. actor:arne' },
	{ key: 'type', values: ['host', 'user', 'credential', 'backup', 'settings', 'token'], text: 'What it was about' },
	{ key: 'ip', values: ['cli'], text: 'Where it came from; cli is the command line' }
];
