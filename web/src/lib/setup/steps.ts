// The first-run wizard: the steps, the order they appear in, and the quick checks made
// in the browser before the server (the source of truth) sees anything.

export type StepId =
	| 'code' | 'username' | 'displayName' | 'email' | 'password' | 'avatar'
	| 'instanceName' | 'publicUrl' | 'smtp' | 'smtpServer' | 'smtpAuth' | 'smtpFrom'
	| 'https' | 'stun' | 'updates' | 'backups' | 'review';

export interface Form {
	code: string;
	username: string;
	displayName: string;
	email: string;
	password: string;
	confirm: string;
	gravatar: boolean;
	instanceName: string;
	publicUrl: string;
	useSmtp: boolean;
	smtp: { host: string; port: number; security: string; username: string; password: string; from: string };
	stun: string;
	https: string;
	updateCheck: boolean;
	backups: boolean;
}

export const titles: Record<StepId, string> = {
	code: 'Enter your setup code',
	username: 'Pick a username',
	displayName: 'What should we call you?',
	email: 'Your email',
	password: 'Choose a password',
	avatar: 'Gravatar',
	instanceName: 'Name this instance',
	publicUrl: 'Public URL',
	smtp: 'Send email?',
	smtpServer: 'Mail server',
	smtpAuth: 'Mail login',
	smtpFrom: 'Sender address',
	https: 'IP echo endpoints',
	stun: 'STUN servers',
	updates: 'Update checks',
	backups: 'Backups',
	review: 'All set?'
};

/** Which step owns which server-side field error. */
export const fieldStep: Record<string, StepId> = {
	username: 'username', email: 'email', displayName: 'displayName', password: 'password',
	gravatar: 'avatar', instanceName: 'instanceName', publicUrl: 'publicUrl',
	smtp: 'smtpFrom', ipSources: 'https'
};

/** The path adapts: Gravatar only makes sense with an email, mail steps only with SMTP on. */
export function stepsFor(f: Pick<Form, 'email' | 'useSmtp'>): StepId[] {
	const s: StepId[] = ['code', 'username', 'displayName', 'email', 'password'];
	if (f.email.trim()) s.push('avatar');
	s.push('instanceName', 'publicUrl', 'smtp');
	if (f.useSmtp) s.push('smtpServer', 'smtpAuth', 'smtpFrom');
	s.push('https', 'stun', 'updates', 'backups', 'review');
	return s;
}

export const lines = (s: string) => s.split('\n').map((l) => l.trim()).filter(Boolean);

const EMAIL = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;

/** Cheap checks for quick feedback. Returns the problem, or null when the step is fine. */
export function check(step: StepId, f: Form): { msg: string; field: string } | null {
	const bad = (msg: string, field: string) => ({ msg, field });
	switch (step) {
		case 'username':
			return /^[a-z0-9_]{3,32}$/.test(f.username) ? null : bad('3-32 characters: a-z, 0-9 and _ only', 'username');
		case 'email':
			return !f.email || EMAIL.test(f.email) ? null : bad('Enter a valid email address', 'email');
		case 'password':
			if (f.password.length < 10) return bad('Use at least 10 characters', 'password');
			return f.password === f.confirm ? null : bad('Passwords do not match', 'confirm');
		case 'instanceName':
			return f.instanceName.trim() ? null : bad('Give the instance a name', 'instanceName');
		case 'publicUrl':
			try {
				const u = new URL(f.publicUrl);
				if (u.protocol === 'http:' || u.protocol === 'https:') return null;
			} catch {}
			return bad('Enter a full URL, e.g. https://dns.example.com', 'publicUrl');
		case 'smtpServer':
			return f.smtp.host.trim() ? null : bad('Enter the mail server host', 'smtpServer');
		case 'smtpFrom':
			return EMAIL.test(f.smtp.from) ? null : bad('Enter a valid sender address', 'smtp');
		case 'https':
			return lines(f.https).length > 0 ? null : bad('Keep at least one HTTPS echo endpoint', 'ipSources');
	}
	return null;
}
