import { api } from '#lib/api';

interface Puzzle {
	algorithm: string;
	challenge: string;
	salt: string;
	signature: string;
	maxnumber: number;
}

/** Fetches a puzzle for the sign-in and solves it in a worker; resolves to the text the server wants. */
export async function solveCaptcha(login = ''): Promise<string> {
	const p = await api<Puzzle>('/api/auth/captcha?login=' + encodeURIComponent(login));
	const worker = new Worker(new URL('./captcha.worker.ts', import.meta.url), { type: 'module' });
	try {
		const number = await new Promise<number>((resolve, reject) => {
			worker.onmessage = (e) => resolve(e.data.number);
			worker.onerror = () => reject(new Error('Could not run the check in this browser'));
			worker.postMessage(p);
		});
		if (number < 0) throw new Error('The check failed, try again');
		const solution = { algorithm: p.algorithm, challenge: p.challenge, number, salt: p.salt, signature: p.signature };
		return btoa(JSON.stringify(solution));
	} finally {
		worker.terminate();
	}
}
