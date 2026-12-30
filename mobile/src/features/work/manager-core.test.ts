import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  argumentLines,
  canStepUpHere,
  completionRate,
  dashboardGoals,
  isDecidable,
  openTasks,
  percentLabel,
  trendBars,
  workloadTotals,
} from './manager-core.ts';

test('workload totals add up the rows the server returned', () => {
  assert.deepEqual(workloadTotals([]), { open: 0, in_progress: 0, overdue: 0, points: 0 });
  assert.deepEqual(
    workloadTotals([
      { open: 3, in_progress: 1, overdue: 2, points: 5 },
      { open: 1, in_progress: 0, overdue: 1, points: 0 },
    ]),
    { open: 4, in_progress: 1, overdue: 3, points: 5 },
  );
});

test('goals of a project or of a department and its projects', () => {
  const goals = [
    { id: 'a', project: { uuid: 'p1' }, department: null },
    { id: 'b', project: null, department: { uuid: 'd1' } },
    { id: 'c', project: { uuid: 'p2' }, department: null },
    { id: 'd', project: null, department: null },
  ];
  assert.deepEqual(
    dashboardGoals(goals, { project: 'p1' }).map((g) => g.id),
    ['a'],
  );
  assert.deepEqual(
    dashboardGoals(goals, { department: 'd1', projects: ['p2'] }).map((g) => g.id),
    ['b', 'c'],
  );
});

test('completion leaves cancelled tasks out and rounds down', () => {
  const categories = (done: number, cancelled: number, todo: number) => [
    { category: 'todo', tasks: todo },
    { category: 'in_progress', tasks: 0 },
    { category: 'in_review', tasks: 0 },
    { category: 'done', tasks: done },
    { category: 'cancelled', tasks: cancelled },
  ];
  assert.equal(completionRate({ tasks: 0, categories: categories(0, 0, 0) }), null);
  assert.equal(completionRate({ tasks: 2, categories: categories(0, 2, 0) }), null);
  assert.equal(completionRate({ tasks: 4, categories: categories(2, 1, 1) }), 66);
  assert.equal(openTasks({ categories: categories(2, 1, 4) }), 4);
});

test('trend bars keep the latest days', () => {
  const trend = Array.from({ length: 30 }, (_, i) => ({
    date: `2026-12-${String(i + 1).padStart(2, '0')}`,
    open: i,
    done: 1,
  }));
  const bars = trendBars(trend);
  assert.equal(bars.length, 14);
  assert.equal(bars[0].label, '17');
  assert.equal(bars[13].label, '30');
  assert.equal(bars[13].open, 29);
});

test('percent labels', () => {
  assert.equal(percentLabel(null), '—');
  assert.equal(percentLabel(undefined), '—');
  assert.equal(percentLabel(0), '%0');
  assert.equal(percentLabel(92), '%92');
});

test('only a pending request before its time can be decided', () => {
  const now = new Date('2026-12-30T10:00:00Z');
  assert.equal(isDecidable({ status: 'pending', expires_at: '2026-12-30T10:05:00Z' }, now), true);
  assert.equal(isDecidable({ status: 'pending', expires_at: '2026-12-30T09:59:00Z' }, now), false);
  assert.equal(isDecidable({ status: 'approved', expires_at: '2026-12-30T11:00:00Z' }, now), false);
});

test('MCP arguments are short lines', () => {
  assert.deepEqual(argumentLines(null), []);
  assert.deepEqual(argumentLines({ project: 'WEB', limit: 5, filter: { a: 1 } }), [
    'project: WEB',
    'limit: 5',
    'filter: {"a":1}',
  ]);
  const long = argumentLines({ text: 'x'.repeat(200) }, 6, 10)[0];
  assert.equal(long, `text: ${'x'.repeat(9)}…`);
  assert.equal(argumentLines({ a: 1, b: 2, c: 3 }, 2).length, 2);
});

test('step-up on the phone is by password only', () => {
  assert.equal(canStepUpHere(['password', 'passkey']), true);
  assert.equal(canStepUpHere(['passkey', 'totp']), false);
  assert.equal(canStepUpHere(undefined), false);
});
