import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fill, formatCrackTime, tone } from '../src/lib/crack.ts';

const DAY = 86400;
const YEAR = DAY * 365;

test('formats times in readable units', () => {
	const cases: [number, string][] = [
		[0.0000015, 'less than a second'],
		[1, '1 second'],
		[2, '2 seconds'],
		[90, '1.5 minutes'],
		[7200, '2 hours'],
		[DAY * 3, '3 days'],
		[1e7, '3.9 months'],
		[YEAR, '1 year'],
		[YEAR * 5, '5 years'],
		[YEAR * 1500, '1.5 thousand years'],
		[5e15, '159 million years'],
		[1e20, 'over a trillion years']
	];
	for (const [sec, want] of cases) assert.equal(formatCrackTime(sec), want, `${sec}s`);
});

test('colours: red under a month, yellow under a century, green beyond', () => {
	assert.equal(tone(DAY), 'bad');
	assert.equal(tone(DAY * 29), 'bad');
	assert.equal(tone(DAY * 31), 'warn');
	assert.equal(tone(YEAR * 99), 'warn');
	assert.equal(tone(YEAR * 101), 'ok');
});

test('the bar fill grows with strength and stays within bounds', () => {
	assert.ok(fill(0) >= 0.04);
	assert.ok(fill(10) < fill(1e6));
	assert.ok(fill(1e6) < fill(1e9));
	assert.equal(fill(1e30), 1);
});
