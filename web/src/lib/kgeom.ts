// Geometry of the "Record K" and of the animation that builds it, shared by the logo,
// the loader and the welcome screen so they all move the same way.
//
// Seven long lines (the rows of the logo) grow out of a dot in the middle, are cut in
// two, and both halves shrink into the K's stem and arm. `krows(t)` gives the rectangles
// at intro time `t` (milliseconds); the K is complete at INTRO_END. For the exit, `wide`
// (0..2) first joins each stem to its arm (0..1) and then runs the arms out to the right
// edge (1..2), and `fat` thickens the rows until they touch, making a solid block.

export const ROWS = 7;
export const LEFT = 14;
export const RIGHT = 94;
export const MID = (LEFT + RIGHT) / 2;
export const STEP = 12;
export const BAR = 8;
export const BAR_W = 22;
export const ARM_X = [72, 62, 52, 42, 52, 62, 72];

export const PH = {
	draw: [0, 650],
	cut: [1350, 1700],
	shrink: [1650, 2350]
} as const;
export const STAGGER = { draw: 70, cut: 55, shrink: 60 };
/** Time at which the last row has settled into the K. */
export const INTRO_END = PH.shrink[1] + (ROWS - 1) * STAGGER.shrink;
/** Time at which every row is a complete line, before it is cut. */
export const LINES_AT = 1100;

/** When the rest of the welcome happens after the logo is built (ms). */
export const SCENE = {
	rise: [2750, 3450],
	shader: [3000, 4100],
	text: [3450, 4050],
	button: [4050, 4550]
} as const;
export const SCENE_END = 4600;
/** The exit, which starts when Continue is pressed (ms). */
export const EXIT = {
	fade: [0, 900],
	derise: [500, 1150],
	join: [1150, 1650], // each bar reaches across to its arm: a solid K
	extend: [1650, 2100], // the arms run out to the right edge: a staircase becomes a rectangle
	fat: [2100, 2450], // the rows thicken until they touch: a block
	split: [2600, 2900], // and thin out again into seven lines
	collapse: [2900, 3850],
	overlay: [3600, 4300]
} as const;
export const EXIT_END = 4300;

export type Rect = { x: number; y: number; w: number; h: number; rx: number; o: number };

export const clamp = (x: number) => Math.min(1, Math.max(0, x));
export const inOut = (x: number) => (x < 0.5 ? 4 * x ** 3 : 1 - (-2 * x + 2) ** 3 / 2);
export const out = (x: number) => 1 - (1 - x) ** 3;
/** The x for which inOut(x) = y, so sounds can be placed where an eased move reaches a value. */
export const inOutInv = (y: number) => (y < 0.5 ? (y / 4) ** (1 / 3) : 1 - ((2 * (1 - y)) ** (1 / 3)) / 2);
/** Slight overshoot, so the pieces snap into the K. */
const back = (x: number) => 1 + 2.2 * (x - 1) ** 3 + 1.2 * (x - 1) ** 2;

// The bottom row goes first, so the build reads as a wave travelling up.
const delay = (i: number, step: number) => (ROWS - 1 - i) * step;
const rowP = (t: number, i: number, [a, b]: readonly [number, number], step: number) =>
	clamp((t - a - delay(i, step)) / (b - a));

export function krows(t: number, wide = 0, fat = 0): Rect[] {
	const rects: Rect[] = [];
	for (let i = 0; i < ROWS; i++) {
		const cy = 14 + i * STEP;
		// 1. The line grows out of a dot in the middle, rising a few units as it goes.
		const dp = out(rowP(t, i, PH.draw, STAGGER.draw));
		const full = (RIGHT - LEFT) * dp;
		let h = BAR * (0.35 + 0.65 * dp);
		const lift = (1 - dp) * 7;
		const o = Math.min(1, dp * 3);
		const one = dp < 1 || t < PH.cut[0] + delay(i, STAGGER.cut);

		let sx: number, sw: number, ax = 0, aw = 0;
		if (one) {
			sx = MID - full / 2;
			sw = full;
		} else {
			// 2. The line is carved in two, with a gap opening in the middle.
			const gap = 7 * inOut(rowP(t, i, PH.cut, STAGGER.cut));
			const half = (RIGHT - LEFT) / 2 - gap / 2;
			// 3. Both halves are cut down to the K's bar length.
			const sp = back(rowP(t, i, PH.shrink, STAGGER.shrink));
			const armStart = MID + gap / 2;
			sx = LEFT;
			sw = half + (BAR_W - half) * sp;
			ax = armStart + (ARM_X[i] - armStart) * sp;
			aw = sw;
		}
		h += (STEP + 0.4 - BAR) * fat;
		const rx = h / 2 - (h / 2 - 2) * fat;
		const y = cy - h / 2 + lift;
		if (wide > 0 && !one) {
			// The pieces overlap by two radii, so where they meet there is no notch.
			const join = Math.min(1, wide);
			const run = Math.max(0, wide - 1);
			sw = BAR_W + (ARM_X[i] - LEFT - BAR_W + BAR) * join;
			aw = BAR_W + (RIGHT - ARM_X[i] - BAR_W) * run;
		}
		if (sw > 0.1) rects.push({ x: sx, y, w: sw, h, rx, o });
		if (!one && aw > 0.1) rects.push({ x: ax, y, w: aw, h, rx, o });
	}
	return rects;
}
