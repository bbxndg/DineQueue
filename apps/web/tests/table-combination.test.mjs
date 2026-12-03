import { test } from 'node:test';
import assert from 'node:assert/strict';
import { combinationProblem } from '../src/lib/table-combination.ts';
const table = (id, x, y) => ({ id, code: id, positionX: x, positionY: y, capacity: 4, version: 1, status: 'AVAILABLE' });
const a = table('a', 0, 0), b = table('b', 50, 0), c = table('c', 100, 0), d = table('d', 0, 50);
const zone = { id: 'zone', tables: [a,b,c,d], connections: [['a','b'],['b','c'],['a','d']].map(tableIds => ({ tableIds })) };
test('combination guidance permits single tables, approved pairs and connected L groups', () => {
  for (const tables of [[], [a], [a,b], [b,c], [a,b,d], [d,b,a]]) assert.equal(combinationProblem(tables, zone), null);
});
test('combination guidance never connects through an unselected middle table or a foreign zone', () => {
  assert.match(combinationProblem([a,c], zone), /not connected/);
  assert.match(combinationProblem([a,table('foreign', 1, 1)], zone), /same zone/);
  assert.match(combinationProblem([a,b], { ...zone, connections: [] }), /not connected/);
});
test('combination guidance rejects straight triples in any order and more than three tables', () => {
  for (const tables of [[a,b,c], [c,a,b], [b,c,a]]) assert.match(combinationProblem(tables, zone), /straight line/);
  assert.match(combinationProblem([a,b,c,d], zone), /at most three/);
});
