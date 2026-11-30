import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readActiveTickets, readTicket } from '../src/lib/live-reads.ts';
import { createPoller } from '../src/lib/poll-coordinator.ts';

const valid = { id: 'owned', status: 'WAITING', isReady: true, position: 2,
  positionReason: 'READY_ORDER', observedAt: '2026-11-30T09:00:00.000000Z',
  estimate: { available: false, minutes: null, reason: 'INSUFFICIENT_DATA' } };

function respond(t, value) {
  const before = globalThis.fetch;
  t.after(() => { globalThis.fetch = before; });
  globalThis.fetch = async () => Response.json(value);
}

test('owned ticket readers reject malformed or inconsistent queue position fields', async t => {
  const invalid = [
    { ...valid, position: null }, { ...valid, position: 0 }, { ...valid, position: -1 },
    { ...valid, position: 1.5 }, { ...valid, position: '2' }, { ...valid, position: undefined },
    { ...valid, isReady: false }, { ...valid, status: 'CALLED' },
    { ...valid, positionReason: 'NOT_READY' }, { ...valid, positionReason: undefined },
    { ...valid, positionReason: 'unknown' }, { ...valid, observedAt: 'invalid' },
    { ...valid, observedAt: undefined }, { ...valid, estimate: undefined },
    { ...valid, estimate: { available: true, minutes: 10, reason: 'INSUFFICIENT_DATA' } },
  ];
  for (const body of invalid) {
    await t.test(JSON.stringify(body), async t => {
      respond(t, body);
      await assert.rejects(readTicket('owned', new AbortController().signal));
      globalThis.fetch = async () => Response.json({ entries: [body] });
      await assert.rejects(readActiveTickets(new AbortController().signal));
    });
  }
});

test('owned ticket readers accept valid ranked and null-position states', async t => {
  respond(t, valid);
  for (const body of [valid,
    { ...valid, position: null, isReady: false, positionReason: 'NOT_READY' },
    { ...valid, position: null, positionReason: 'TABLE_DEPENDENT' },
    { ...valid, status: 'CALLED', position: null, positionReason: 'NOT_WAITING' },
  ]) {
    globalThis.fetch = async () => Response.json(body);
    assert.equal((await readTicket('owned', new AbortController().signal)).kind, 'ok');
  }
});

test('malformed position retains the previous snapshot and enters the polling error state', async t => {
  let invalid = false;
  respond(t, valid);
  globalThis.fetch = async () => Response.json(invalid ? { ...valid, position: null } : valid);
  let snapshot, failure;
  const poller = createPoller({ read: signal => readTicket('owned', signal),
    onData: data => { snapshot = data; }, onFailure: error => { failure = error; },
    onAccessLost: () => assert.fail('Unexpected access loss'), isVisible: () => true });
  t.after(() => poller.stop());
  poller.start();
  await poller.refresh();
  invalid = true;
  await poller.refresh();
  assert.equal(failure.kind, 'invalid');
  assert.equal(snapshot.position, 2);
});
