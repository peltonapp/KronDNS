// The stops of the "how often to check" slider, shortest first. The last stop is "manual":
// nothing is checked on a schedule and only Update now, the webhook and devices that report
// their address cause an update. The steps are fine where people care (seconds, minutes)
// and coarser as it gets longer, up to a year.
const M = 60;
const H = 3600;
const D = 86400;

export const INTERVAL_STOPS: number[] = [
	10, 15, 20, 30, 45,
	1 * M, 2 * M, 3 * M, 5 * M, 10 * M, 15 * M, 20 * M, 30 * M, 45 * M,
	1 * H, 2 * H, 3 * H, 6 * H, 12 * H,
	1 * D, 2 * D, 3 * D, 7 * D, 14 * D, 30 * D, 60 * D, 90 * D, 180 * D, 365 * D,
	0 // manual
];

/** "10 seconds", "5 minutes", "2 days", "1 year", or "manual". */
export function intervalLabel(seconds: number): string {
	if (seconds === 0) return 'manual only';
	const unit = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;
	if (seconds >= 365 * D) return unit(Math.round(seconds / (365 * D)), 'year');
	if (seconds >= 60 * D && seconds % (30 * D) === 0) return unit(seconds / (30 * D), 'month');
	if (seconds >= D && seconds % D === 0) return unit(seconds / D, 'day');
	if (seconds >= H && seconds % H === 0) return unit(seconds / H, 'hour');
	if (seconds >= M && seconds % M === 0) return unit(seconds / M, 'minute');
	return unit(seconds, 'second');
}

/** The stop nearest to a saved value (a value set some other way may fall between stops). */
export function nearestStop(seconds: number): number {
	if (seconds === 0) return INTERVAL_STOPS.length - 1;
	let best = 0;
	for (let i = 0; i < INTERVAL_STOPS.length - 1; i++) {
		if (Math.abs(Math.log(INTERVAL_STOPS[i] / seconds)) < Math.abs(Math.log(INTERVAL_STOPS[best] / seconds))) best = i;
	}
	return best;
}
