// A promise-based replacement for window.confirm().
export interface ConfirmOptions {
	title: string;
	message?: string;
	confirmLabel?: string;
	danger?: boolean;
}

export const confirmState = $state<{ open: boolean; opts: ConfirmOptions; resolve: ((v: boolean) => void) | null }>({
	open: false,
	opts: { title: '' },
	resolve: null
});

export function confirmDialog(opts: ConfirmOptions): Promise<boolean> {
	return new Promise((resolve) => {
		confirmState.opts = opts;
		confirmState.resolve = resolve;
		confirmState.open = true;
	});
}

export function settleConfirm(value: boolean) {
	confirmState.open = false;
	confirmState.resolve?.(value);
	confirmState.resolve = null;
}
