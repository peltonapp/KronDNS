const MIN = 60;
const HOUR = 3600;
const DAY = 86400;
const MONTH = DAY * 30;
const YEAR = DAY * 365;

const round = (x: number) => (x >= 10 ? String(Math.round(x)) : String(Math.round(x * 10) / 10));
const plural = (n: string, one: string) => (n === '1' ? `1 ${one}` : `${n} ${one}s`);

/** "less than a second", "3 days", "2.4 million years", "over a trillion years". */
export function formatCrackTime(sec: number): string {
	if (!(sec >= 1)) return 'less than a second';
	if (sec < MIN) return plural(round(sec), 'second');
	if (sec < HOUR) return plural(round(sec / MIN), 'minute');
	if (sec < DAY) return plural(round(sec / HOUR), 'hour');
	if (sec < MONTH) return plural(round(sec / DAY), 'day');
	if (sec < YEAR) return plural(round(sec / MONTH), 'month');
	const years = sec / YEAR;
	if (years < 1000) return plural(round(years), 'year');
	if (years < 1e6) return `${round(years / 1e3)} thousand years`;
	if (years < 1e9) return `${round(years / 1e6)} million years`;
	if (years < 1e12) return `${round(years / 1e9)} billion years`;
	return 'over a trillion years';
}

/** Red under a month, yellow under a century, green beyond. */
export function tone(sec: number): 'bad' | 'warn' | 'ok' {
	return sec < MONTH ? 'bad' : sec < YEAR * 100 ? 'warn' : 'ok';
}

/** Bar fill on a log scale: full at roughly 300 years. */
export function fill(sec: number): number {
	return Math.min(1, Math.max(0.04, Math.log10(sec + 1) / 10));
}
