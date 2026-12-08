/** "just now", "5 min ago", "3 h ago", "2 d ago" for an ISO timestamp. */
export function ago(iso?: string): string {
	if (!iso) return 'never';
	const sec = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
	if (sec < 90) return 'just now';
	if (sec < 3600) return `${Math.round(sec / 60)} min ago`;
	if (sec < 86400) return `${Math.round(sec / 3600)} h ago`;
	return `${Math.round(sec / 86400)} d ago`;
}
