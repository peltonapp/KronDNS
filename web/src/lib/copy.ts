/**
 * Copy text to the clipboard. `navigator.clipboard` only exists on https and localhost,
 * and KronDNS is often opened over plain http on a LAN, so fall back to a hidden
 * textarea and `execCommand`. Resolves to whether the copy worked.
 */
export async function copyText(text: string): Promise<boolean> {
	try {
		if (navigator.clipboard && window.isSecureContext) {
			await navigator.clipboard.writeText(text);
			return true;
		}
	} catch {
		// denied: try the fallback
	}
	const ta = document.createElement('textarea');
	ta.value = text;
	ta.setAttribute('readonly', '');
	ta.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none';
	document.body.appendChild(ta);
	const active = document.activeElement as HTMLElement | null;
	ta.select();
	try {
		return document.execCommand('copy');
	} catch {
		return false;
	} finally {
		ta.remove();
		active?.focus?.();
	}
}
