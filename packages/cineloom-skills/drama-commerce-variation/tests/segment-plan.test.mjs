import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { plan } from '../scripts/segment-plan.mjs';

const doc = readFileSync(new URL('../references/03-video-delivery.md', import.meta.url), 'utf8');
const example = JSON.parse(doc.split('```json\n')[1].split('\n```')[0]);

test('docs example preserves total duration, dialogue and source intervals under discrete model lengths', () => {
  const result = plan(example);
  assert.equal(result.targetDurationMs, 7500);
  assert.deepEqual(result.segments.map(s => [s.targetStartMs, s.targetEndMs, s.requestDurationMs, s.trimExtraMs]),
    [[0, 4000, 4000, 0], [4000, 7500, 4000, 500]]);
  assert.deepEqual(result.segments.flatMap(s => s.shots.map(t => [t.id, t.localStartMs, t.localEndMs])),
    [['S01', 0, 1800], ['S02', 1800, 4000], ['S03', 0, 3500]]);
  assert.deepEqual(result.segments[1].sourceWindows, [{ shotId:'S03', startMs:6500, endMs:9100 }]);
  assert.deepEqual(result.segments.flatMap(s => s.shots.flatMap(t => t.dialogue.map(d => d.text))), ['先等等。','看这里。']);
});

test('combines only adjacent complete boards within both budgets', () => {
  const input = { ...example, maxSegmentMs: 9000, supportedDurationsMs: [9000] };
  assert.equal(plan(input).segments.length, 1);
  assert.deepEqual(plan(input).segments[0].boards.map(b => b.id), ['board-A', 'board-B']);
  assert.equal(plan({ ...input, maxBoardsPerSegment: 1 }).segments.length, 2);
});

test('rejects changed target and boards too long without truncating', () => {
  assert.throws(() => plan({ ...example, targetDurationMs: 7400 }), /目标/);
  assert.throws(() => plan({ ...example, supportedDurationsMs: [3900] }), /沿镜头边界分板/);
});

test('rejects noncontiguous board, invalid source bounds and duplicate line IDs', () => {
  const [a,b,c] = example.shots;
  assert.throws(() => plan({ ...example, shots: [a,c,b] }), /不相邻/);
  assert.throws(() => plan({ ...example, shots: [a,b,{ ...c, sourceEndMs: 99999 }] }), /越界/);
  assert.throws(() => plan({ ...example, shots: [a,b,{ ...c, dialogue: a.dialogue }] }), /编号缺失或重复/);
});

test('freeze key is deterministic and changes on switched resource, dialogue or segment length', () => {
  const key = plan(example).planKey;
  assert.equal(plan(structuredClone(example)).planKey, key);
  const edited = structuredClone(example);
  edited.boards[0].resourceId += '-v2';
  assert.notEqual(plan(edited).planKey, key);
  const redubbed = structuredClone(example);
  redubbed.shots[0].dialogue[0].text += '！';
  assert.notEqual(plan(redubbed).planKey, key);
  assert.notEqual(plan({ ...example, supportedDurationsMs: [5000] }).planKey, key);
});
