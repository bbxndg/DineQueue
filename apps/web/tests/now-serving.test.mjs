// S3 Feat 6 public now-serving reader: exact allowlist and cookie-free reads.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseNowServing, readNowServing, displaySlugPattern } from '../src/lib/now-serving.ts';

test('parseNowServing accepts only {tickets:[{ticketCode,status:"CALLED"}]}', () => {
  assert.deepEqual(parseNowServing({ tickets: [], waiting: [] }), { tickets: [], waiting: [] });
  assert.deepEqual(parseNowServing({ tickets: [{ ticketCode: 'A-001', serviceDate: '2026-12-03', status: 'CALLED' }], waiting: [] }), { tickets: [{ ticketCode: 'A-001', serviceDate: '2026-12-03', status: 'CALLED' }], waiting: [] });
  for (const bad of [
    null, [], {}, { tickets: null }, { tickets: [], queueId: 'x' },
    { tickets: [{ ticketCode: 'A-001', serviceDate: '2026-12-03', status: 'WAITING' }] },
    { tickets: [{ ticketCode: 'A-001', serviceDate: '2026-12-03', status: 'CALLED', id: 'x' }] },
    { tickets: [{ ticketCode: '', serviceDate: '2026-12-03', status: 'CALLED' }] },
  ]) {
    assert.throws(() => parseNowServing(bad), err => err.name === 'InvalidResponse', JSON.stringify(bad));
  }
});

test('readNowServing omits credentials, never caches, maps 404 to data null and other errors to status', async () => {
  const calls = [];
  const fake = status => async (url, init) => {
    calls.push({ url, init });
    return new Response(status === 200 ? JSON.stringify({ tickets: [], waiting: [] }) : '{}', { status });
  };
  const signal = new AbortController().signal;
  assert.deepEqual(await readNowServing('front-door', signal, fake(200)), { kind: 'ok', data: { tickets: [], waiting: [] } });
  assert.deepEqual(await readNowServing('front-door', signal, fake(404)), { kind: 'ok', data: null });
  assert.deepEqual(await readNowServing('front-door', signal, fake(503)), { kind: 'status', status: 503 });
  for (const { url, init } of calls) {
    assert.equal(url, '/api/v1/public/displays/front-door/now-serving');
    assert.equal(init.credentials, 'omit');
    assert.equal(init.cache, 'no-store');
  }
});

test('slug pattern matches the API contract', () => {
  for (const ok of ['abc', 'front-door', 'a1-b2', 'x'.repeat(64)]) assert.ok(displaySlugPattern.test(ok), ok);
  for (const bad of ['ab', '-abc', 'Abc', 'a_b', 'x'.repeat(65), '10000000-0000-4000-8000-000000000001']) assert.ok(!displaySlugPattern.test(bad), bad);
});

test('waiting codes require the exact allowlist and cannot duplicate called codes', () => {
  const valid = { tickets: [{ticketCode:'A-002',serviceDate:'2026-12-03',status:'CALLED'}], waiting: [{ticketCode:'A-001',serviceDate:'2026-12-03',status:'WAITING'}] };
  assert.deepEqual(parseNowServing(valid), valid);
  for (const waiting of [null, [{ticketCode:'A-002',serviceDate:'2026-12-03',status:'WAITING'}], [{ticketCode:'A-003',serviceDate:'2026-12-03',status:'CALLED'}], [{ticketCode:'A-003',serviceDate:'2026-12-03',status:'WAITING',customerId:'secret'}]]) {
    assert.throws(() => parseNowServing({...valid, waiting}), {name:'InvalidResponse'});
  }
});

test('daily ticket numbers may repeat across service dates, including called versus waiting', () => {
  for (const called of [false, true]) {
    const older = { ticketCode: 'A-001', status: called ? 'CALLED' : 'WAITING', serviceDate: '2026-12-02' };
    const newer = { ticketCode: 'A-001', status: 'WAITING', serviceDate: '2026-12-03' };
    const snapshot = { tickets: called ? [older] : [], waiting: called ? [newer] : [older, newer] };
    assert.deepEqual(parseNowServing(snapshot), snapshot);
  }
});

test('public date identities reject impossible/missing dates and same-date duplicate codes', () => {
 const ticket={ticketCode:'A-001',serviceDate:'2026-12-03',status:'WAITING'};
 for(const serviceDate of [undefined,null,'2026-02-29','2026-04-31','2026-00-01','2026-13-01','0000-01-01','2026-12-03T00:00:00Z','2026-2-01']) {
  assert.throws(()=>parseNowServing({tickets:[],waiting:[{...ticket,serviceDate}]}),{name:'InvalidResponse'});
 }
 assert.throws(()=>parseNowServing({tickets:[],waiting:[ticket,ticket]}),{name:'InvalidResponse'});
 assert.throws(()=>parseNowServing({tickets:[{...ticket,status:'CALLED'}],waiting:[ticket]}),{name:'InvalidResponse'});
 assert.deepEqual(parseNowServing({tickets:[],waiting:[{...ticket,serviceDate:'2024-02-29'}]}).waiting[0].serviceDate,'2024-02-29');
});
