// WebAuthn in the browser: the server speaks JSON with base64url strings, the browser API
// wants ArrayBuffers. This converts both ways and runs the two ceremonies.
import { api, ApiError } from './api';

export const passkeysSupported = () => typeof window !== 'undefined' && !!window.PublicKeyCredential && !!navigator.credentials;

const toBuf = (s: string): ArrayBuffer => {
	const b64 = s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=');
	const bin = atob(b64);
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out.buffer;
};
const toB64 = (b: ArrayBuffer): string => {
	let bin = '';
	for (const x of new Uint8Array(b)) bin += String.fromCharCode(x);
	return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
};

interface Descriptor {
	id: string;
	type: 'public-key';
	transports?: AuthenticatorTransport[];
}

function descriptors(list?: Descriptor[]): PublicKeyCredentialDescriptor[] | undefined {
	return list?.map((d) => ({ ...d, id: toBuf(d.id) }));
}

/** A browser that refuses (cancelled, no authenticator) says so with a DOMException. */
function explain(e: unknown): Error {
	if (e instanceof DOMException) {
		if (e.name === 'NotAllowedError') return new Error('Cancelled, or it took too long.');
		if (e.name === 'InvalidStateError') return new Error('That device already has a passkey for this account.');
		if (e.name === 'SecurityError') return new Error('The browser refused: open KronDNS at its public URL (HTTPS) to use passkeys.');
	}
	return e instanceof Error ? e : new Error('The passkey could not be used.');
}

/** Add a passkey to the signed-in account (the server asked for the password already). */
export async function registerPasskey(password: string, name: string) {
	const begin = await api<{ options: { publicKey: any }; token: string }>('/api/profile/passkeys/begin', { body: { password } });
	const pk = begin.options.publicKey;
	let cred: PublicKeyCredential;
	try {
		cred = (await navigator.credentials.create({
			publicKey: {
				...pk,
				challenge: toBuf(pk.challenge),
				user: { ...pk.user, id: toBuf(pk.user.id) },
				excludeCredentials: descriptors(pk.excludeCredentials)
			}
		})) as PublicKeyCredential;
	} catch (e) {
		throw explain(e);
	}
	const att = cred.response as AuthenticatorAttestationResponse;
	return api(`/api/profile/passkeys/finish?token=${encodeURIComponent(begin.token)}&name=${encodeURIComponent(name)}`, {
		body: {
			id: cred.id,
			rawId: toB64(cred.rawId),
			type: cred.type,
			authenticatorAttachment: (cred as any).authenticatorAttachment ?? undefined,
			response: {
				attestationObject: toB64(att.attestationObject),
				clientDataJSON: toB64(att.clientDataJSON),
				transports: att.getTransports?.() ?? []
			},
			clientExtensionResults: cred.getClientExtensionResults()
		}
	});
}

/** Sign in with a passkey; the browser offers the ones it has for this site. */
export async function signInWithPasskey() {
	const begin = await api<{ options: { publicKey: any }; token: string }>('/api/auth/passkey/begin', { method: 'POST', body: {} });
	const pk = begin.options.publicKey;
	let cred: PublicKeyCredential;
	try {
		cred = (await navigator.credentials.get({
			publicKey: { ...pk, challenge: toBuf(pk.challenge), allowCredentials: descriptors(pk.allowCredentials) }
		})) as PublicKeyCredential;
	} catch (e) {
		throw explain(e);
	}
	const as = cred.response as AuthenticatorAssertionResponse;
	try {
		return await api(`/api/auth/passkey/finish?token=${encodeURIComponent(begin.token)}`, {
			body: {
				id: cred.id,
				rawId: toB64(cred.rawId),
				type: cred.type,
				authenticatorAttachment: (cred as any).authenticatorAttachment ?? undefined,
				response: {
					authenticatorData: toB64(as.authenticatorData),
					clientDataJSON: toB64(as.clientDataJSON),
					signature: toB64(as.signature),
					userHandle: as.userHandle ? toB64(as.userHandle) : undefined
				},
				clientExtensionResults: cred.getClientExtensionResults()
			}
		});
	} catch (e) {
		throw e instanceof ApiError ? e : explain(e);
	}
}
