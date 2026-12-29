import assert from 'node:assert/strict';
import { test } from 'node:test';

import { categoryTone, desktopPath, formatDay, isOverdue, parseDay, personName } from './core.ts';

test('status categories read as tones', () => {
  assert.equal(categoryTone('todo'), 'neutral');
  assert.equal(categoryTone('in_progress'), 'progress');
  assert.equal(categoryTone('in_review'), 'progress');
  assert.equal(categoryTone('done'), 'done');
  assert.equal(categoryTone(null), 'neutral');
});

test('due days are calendar days', () => {
  assert.equal(parseDay('2026-12-30')?.getDate(), 30);
  assert.equal(parseDay('30.12.2026'), null);
  assert.equal(parseDay(null), null);
  const now = new Date(2026, 11, 29, 23, 30);
  assert.equal(isOverdue('2026-12-28', 'todo', now), true);
  assert.equal(isOverdue('2026-12-29', 'todo', now), false);
  assert.equal(isOverdue('2026-12-28', 'done', now), false);
  assert.equal(isOverdue(null, 'todo', now), false);
});

test('names join name and surname', () => {
  assert.equal(personName({ name: 'Ada', surname: 'Yılmaz' }), 'Ada Yılmaz');
  assert.equal(personName(null), '');
});

test('the desktop notice opens only work paths of the panel', () => {
  assert.equal(desktopPath('/work/approvals'), '/work/approvals');
  assert.equal(desktopPath('/work/projects/x?tab=board'), '/work/projects/x?tab=board');
  assert.equal(desktopPath('/workers'), null);
  assert.equal(desktopPath('//evil.example/work'), null);
  assert.equal(desktopPath('https://evil.example/work'), null);
  assert.equal(desktopPath(undefined), null);
});

test('due days format without a time zone shift', () => {
  assert.equal(formatDay('2026-12-30', 'en-US'), 'Dec 30');
  assert.equal(formatDay('nope', 'en-US'), '');
});
