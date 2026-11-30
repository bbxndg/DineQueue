import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseOperationHistory, parseOperationsReport, appendOperationHistory, localOperationDate, countNames, durationNames } from '../src/lib/operations.ts';

const filters = { from: '2026-11-30', to: '2026-11-30', zoneId: '' };
const row = { eventKey: 'EVENT:one', ticketCode: 'A-001', partySize: 10, action: 'SEATED', occurredAt: '2026-11-30T05:00:00Z', tableCodes: ['T4', 'T5'], origin: 'EVENT' };
const page = { ...filters, timezone: 'Asia/Bangkok', items: [row], nextCursor: 'next', excludesUnassigned: false };
const report = {
  ...filters, zoneId: null, queueId: 'queue', timezone: 'Asia/Bangkok', generatedAt: row.occurredAt,
  counts: Object.fromEntries(countNames.map(n => [n, 0])),
  metrics: { ...Object.fromEntries(durationNames.map(n => [n, { meanSeconds: null, sampleCount: 0, excludedCount: 1 }])), noShowRate: { value: null, numerator: 0, denominator: 0 }, occupiedTableSeconds: 1200, utilization: null },
  coverage: { complete: false, reason: 'HISTORICAL_CONFIGURATION_UNAVAILABLE', inServiceTableSeconds: null, excludedUnassignedTickets: 0 },
};

test('operations reads validate scope, rows and nullable metrics before rendering', () => {
  assert.equal(parseOperationHistory(page, filters).items[0].partySize, 10);
  assert.equal(parseOperationsReport(report, 'queue', filters).metrics.waitSeconds.meanSeconds, null);
  for (const change of [{ from: '2026-01-01' }, { timezone: 'invalid/zone' }, { items: null }, { items: [row, row] }, { items: [{ ...row, partySize: 17 }] }, { items: [{ ...row, occurredAt: 'bad' }] }, { excludesUnassigned: true }]) {
    assert.throws(() => parseOperationHistory({ ...page, ...change }, filters));
  }
  for (const change of [{ queueId: 'foreign' }, { timezone: 'invalid/zone' }, { metrics: { ...report.metrics, utilization: 0.5 } }, { zoneId: 'foreign' }, { counts: { ...report.counts, completed: -1 } }, { metrics: { ...report.metrics, waitSeconds: { meanSeconds: 0, sampleCount: 0, excludedCount: 0 } } }, { metrics: { ...report.metrics, noShowRate: { value: 0, numerator: 0, denominator: 0 } } }]) {
    assert.throws(() => parseOperationsReport({ ...report, ...change }, 'queue', filters));
  }
});

test('history paging deduplicates repeated events and rejects mismatched or stuck pages', () => {
  const next = { ...page, items: [row, { ...row, eventKey: 'EVENT:two' }], nextCursor: null };
  assert.equal(appendOperationHistory(page, next).items.length, 2);
  assert.throws(() => appendOperationHistory(page, page));
  assert.throws(() => appendOperationHistory(page, { ...next, to: '2026-12-01' }));
});

test('default report date uses restaurant timezone across UTC midnight', () => {
  const at = new Date('2026-11-30T18:00:00Z');
  assert.equal(localOperationDate('Asia/Bangkok', at), '2026-12-01');
  assert.equal(localOperationDate('America/New_York', at), '2026-11-30');
});
