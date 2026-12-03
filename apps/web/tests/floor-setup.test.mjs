import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseConfiguration, draftFrom, toRequest, isDirty, draftProblems, rebaseDraft, describeChanges, nextKey, nextTablePosition, pairPreview } from '../src/lib/floor-setup.ts';

const config = () => ({
  restaurantId: 'r1', restaurantName: 'Bistro', timezone: 'Asia/Bangkok', layoutVersion: 4,
  zones: [{ id: 'z1', name: 'Terrace', isActive: true }, { id: 'z2', name: 'Private', isActive: true }],
  tables: [
    { id: 'a4', zoneId: 'z1', code: 'T4', capacity: 6, status: 'AVAILABLE', inService: true, busy: false, zoneLocked: true, positionX: 20, positionY: 50, version: 1 },
    { id: 'b5', zoneId: 'z1', code: 'T5', capacity: 4, status: 'AVAILABLE', inService: true, busy: false, zoneLocked: true, positionX: 50, positionY: 50, version: 1 },
    { id: 'c7', zoneId: 'z2', code: 'T7', capacity: 8, status: 'AVAILABLE', inService: true, busy: false, zoneLocked: false, positionX: 10, positionY: 10, version: 1 },
  ],
  connections: [{ zoneId: 'z1', tableLowId: 'a4', tableHighId: 'b5', isActive: true }],
  queues: [{ id: 'q1', name: 'Walk-in', operationsMode: 'MANUAL', isActive: true }],
});

test('F-19 configuration parser rejects malformed, foreign and inconsistent responses', () => {
  assert.equal(parseConfiguration(config(), 'r1').layoutVersion, 4);
  assert.throws(() => parseConfiguration(config(), 'other'));
  for (const mutate of [
    c => { c.zones = null; }, c => { c.layoutVersion = 0; }, c => { c.tables[0].capacity = 9; }, c => { c.tables[0].status = 'FREE'; },
    c => { c.tables[0].zoneId = 'missing'; }, c => { c.tables[0].busy = 'no'; }, c => { c.connections[0].tableLowId = 'b5'; c.connections[0].tableHighId = 'a4'; },
    c => { c.connections.push({ ...c.connections[0] }); }, c => { c.queues[0].operationsMode = 'AUTO'; }, c => { c.tables[1].id = 'a4'; },
  ]) {
    const c = config(); mutate(c);
    assert.throws(() => parseConfiguration(c, 'r1'));
  }
});

test('F-19 request uses ids for existing rows, request-local keys for new rows and never sends server state', () => {
  const cfg = config();
  const draft = draftFrom(cfg);
  assert.equal(isDirty(draft, cfg), false);
  const zoneKey = nextKey('zone', draft);
  draft.zones.push({ ref: zoneKey, name: ' Garden ', isActive: true });
  const tableKey = nextKey('table', draft);
  draft.tables.push({ ref: tableKey, zoneRef: zoneKey, code: 'T8', capacity: 2, inService: true, positionX: 1, positionY: 2 });
  draft.connections.push({ zoneRef: 'z1', aRef: 'b5', bRef: 'a4', isActive: true });
  const body = toRequest(draft);
  assert.deepEqual(Object.keys(body), ['expectedLayoutVersion', 'zones', 'tables', 'connections']);
  assert.equal(body.expectedLayoutVersion, 4);
  assert.deepEqual(body.zones.at(-1), { archived: false, key: 'zone-1', name: 'Garden', isActive: true });
  assert.deepEqual(body.tables.at(-1), { archived: false, key: 'table-1', zoneRef: { key: 'zone-1' }, code: 'T8', capacity: 2, inService: true, positionX: 1, positionY: 2 });
  assert.deepEqual(body.tables[0], { archived: false, id: 'a4', zoneRef: { id: 'z1' }, code: 'T4', capacity: 6, inService: true, positionX: 20, positionY: 50 });
  assert.ok(body.tables.every(t => !('status' in t) && !('version' in t) && !('busy' in t)));
  assert.equal(isDirty(draft, cfg), true);
  assert.deepEqual(pairPreview(draft, 'a4', 'b5'), { label: 'T4 + T5', seats: 10 });
  assert.equal(pairPreview(draft, 'a4', 'a4'), null);
});

test('F-19 client preview mirrors busy, history, zone and connection rules', () => {
  const cfg = config();
  cfg.tables[0].busy = true; cfg.tables[0].status = 'OCCUPIED';
  const draft = draftFrom(cfg);
  assert.deepEqual(draftProblems(draft, cfg), []);
  draft.tables[0].positionX = 33; // position-only edits stay allowed while busy
  assert.deepEqual(draftProblems(draft, cfg), []);
  draft.tables[0].capacity = 5;
  draft.connections[0].isActive = false;
  draft.zones[0].isActive = false;
  draft.tables[1].code = 't7';
  draft.tables[2].zoneRef = 'z1';
  const problems = draftProblems(draft, cfg).join('\n');
  for (const text of ['T4 is busy', 'touches a busy table', 'Zone Terrace has a busy table', 'used more than once']) {
    assert.match(problems, new RegExp(text), text);
  }
  const locked = config(); locked.tables[2].zoneLocked = true;
  const moved = draftFrom(locked); moved.tables[2].zoneRef = 'z1';
  assert.match(draftProblems(moved, locked).join(), /cannot change zone/);
  const bad = draftFrom(config()); bad.tables[2].capacity = Number.NaN; bad.connections.push({ zoneRef: 'z1', aRef: 'a4', bRef: 'c7', isActive: true });
  assert.match(draftProblems(bad, config()).join('\n'), /capacity must be a whole number[\s\S]*same zone/);
});

test('F-19 stale reconciliation keeps user edits, takes untouched latest values and reports conflicts', () => {
  const base = config();
  const latest = config();
  latest.layoutVersion = 5;
  latest.tables[0].positionX = 70;          // changed only by someone else
  latest.tables[1].capacity = 3;            // changed by both
  latest.zones.push({ id: 'z3', name: 'Bar', isActive: true });
  latest.tables.push({ id: 'd9', zoneId: 'z3', code: 'B1', capacity: 2, status: 'AVAILABLE', inService: true, busy: false, zoneLocked: false, positionX: 5, positionY: 5, version: 1 });
  const mine = draftFrom(base);
  mine.tables[1].capacity = 2;               // my edit
  mine.tables[2].code = 'T7-Window';         // my edit only
  const { draft, conflicts } = rebaseDraft(mine, base, latest);
  assert.equal(draft.baseVersion, 5);
  assert.equal(draft.tables.find(t => t.ref === 'a4').positionX, 70);
  assert.equal(draft.tables.find(t => t.ref === 'b5').capacity, 2);
  assert.equal(draft.tables.find(t => t.ref === 'c7').code, 'T7-Window');
  assert.ok(draft.tables.some(t => t.ref === 'd9') && draft.zones.some(z => z.ref === 'z3'), 'rows added by others are not omitted');
  assert.equal(conflicts.length, 1);
  assert.match(conflicts[0], /capacity was changed by someone else/);
  const changes = describeChanges(base, latest).join('\n');
  assert.match(changes, /Zone Bar was added/);
  assert.match(changes, /Table T4: positionX changed/);
});

test('F-19 label limits count Unicode code points like the API', () => {
  const cfg = config();
  const draft = draftFrom(cfg);
  draft.zones[0].name = '😀'.repeat(100);
  draft.tables[0].code = '😀'.repeat(20);
  assert.deepEqual(draftProblems(draft, cfg), []);
  const body = toRequest(draft);
  assert.equal(body.zones[0].name, '😀'.repeat(100));
  assert.equal(body.tables[0].code, '😀'.repeat(20));
  draft.zones[0].name += '😀';
  draft.tables[0].code += '😀';
  const problems = draftProblems(draft, cfg).join('\n');
  assert.match(problems, /Every zone needs a name of 1–100 characters/);
  assert.match(problems, /Every table needs a code of 1–20 characters/);
});


test('F-19 suggested positions use free space in the selected zone without changing saved rows', () => {
  const draft = draftFrom(config());
  const before = JSON.stringify(draft);
  const point = nextTablePosition(draft, 'z1');
  assert.equal(JSON.stringify(draft), before);
  assert.ok(point.positionX >= 0 && point.positionX <= 100);
  assert.ok(point.positionY >= 0 && point.positionY <= 100);
  assert.ok(draft.tables.filter(t => t.zoneRef === 'z1').every(t => t.positionX !== point.positionX || t.positionY !== point.positionY));
  assert.deepEqual(nextTablePosition(draft, 'empty-zone'), { positionX: 50, positionY: 50 });
  const empty = { ...draft, tables: [] };
  const first = nextTablePosition(empty, 'z1');
  empty.tables.push({ ...draft.tables[0], ...first });
  const second = nextTablePosition(empty, 'z1');
  assert.notDeepEqual(first, second);
  assert.equal(empty.connections.length, draft.connections.length);
});


test('pause/archive preserve configured connections while busy archive is refused', () => {
  const cfg=config(), d=draftFrom(cfg);
  d.zones[0].isActive=false;
  assert.deepEqual(draftProblems(d,cfg),[]);
  assert.equal(d.tables[0].inService,true);
  assert.equal(toRequest(d).connections[0].isActive,true);
  d.zones[0].archived=true;
  assert.deepEqual(draftProblems(d,cfg),[]);
  assert.equal(toRequest(d).zones[0].archived,true);
  cfg.tables[0].busy=true;
  assert.match(draftProblems(d,cfg).join(),/busy/);
  const table=draftFrom(config());table.tables[0].archived=true;
  assert.equal(toRequest(table).tables[0].archived,true);
});
