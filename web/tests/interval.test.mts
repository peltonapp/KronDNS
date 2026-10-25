import test from 'node:test';
import assert from 'node:assert/strict';
import { INTERVAL_STOPS, intervalLabel, nearestStop } from '../src/lib/interval.ts';

test('the stops run from 10 seconds up to a year and end with manual', () => {
	const timed = INTERVAL_STOPS.slice(0, -1);
	assert.equal(timed[0], 10);
	assert.equal(timed.at(-1), 365 * 86400);
	assert.equal(INTERVAL_STOPS.at(-1), 0);
	for (let i = 1; i < timed.length; i++) assert.ok(timed[i] > timed[i - 1], `stop ${i} is not longer than the one before`);
	assert.ok(timed.length >= 25, 'fine grained');
	// the server accepts exactly 10 s to 1 y (and 0), so every stop must be one it takes
	for (const s of timed) assert.ok(s >= 10 && s <= 365 * 86400);
});

test('labels read naturally', () => {
	assert.equal(intervalLabel(10), '10 seconds');
	assert.equal(intervalLabel(60), '1 minute');
	assert.equal(intervalLabel(300), '5 minutes');
	assert.equal(intervalLabel(3600), '1 hour');
	assert.equal(intervalLabel(6 * 3600), '6 hours');
	assert.equal(intervalLabel(86400), '1 day');
	assert.equal(intervalLabel(14 * 86400), '14 days');
	assert.equal(intervalLabel(60 * 86400), '2 months');
	assert.equal(intervalLabel(365 * 86400), '1 year');
	assert.equal(intervalLabel(0), 'manual only');
});

test('a saved value finds its stop', () => {
	assert.equal(nearestStop(0), INTERVAL_STOPS.length - 1);
	assert.equal(INTERVAL_STOPS[nearestStop(60)], 60);
	assert.equal(INTERVAL_STOPS[nearestStop(61)], 60);
	assert.equal(INTERVAL_STOPS[nearestStop(10)], 10);
	assert.equal(INTERVAL_STOPS[nearestStop(31536000)], 31536000);
	assert.equal(INTERVAL_STOPS[nearestStop(400 * 86400)], 365 * 86400);
});
