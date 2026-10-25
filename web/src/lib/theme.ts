export type Theme = 'auto' | 'light' | 'dark';

/**
 * Show a theme now and remember it in this browser, so the next page load paints it
 * from the first frame (see the script in app.html). `auto` removes the override and
 * lets the device decide.
 */
export function applyTheme(theme: Theme) {
	const root = document.documentElement;
	if (theme === 'auto') delete root.dataset.theme;
	else root.dataset.theme = theme;
	try {
		if (theme === 'auto') localStorage.removeItem('krondns.theme');
		else localStorage.setItem('krondns.theme', theme);
	} catch {
		// private mode: the theme still applies for this page
	}
}
