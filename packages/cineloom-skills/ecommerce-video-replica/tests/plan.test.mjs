import test from 'node:test';
import assert from 'node:assert/strict';
import { plan } from '../scripts/plan.mjs';

const sample = {
  sourceDurationMs: 11000, targetDurationMs: 15333, groupCount: 1,
  sourceShots: [{ startMs: 0, endMs: 400, transition: true }, { startMs: 400, endMs: 11000 }],
  shots: Array.from({ length: 9 }, (_, i) => ({ sources: [2], frameMs: 500 + i * 1000 })),
};

test('rebalanced integer durations close with no gaps, including at boundaries', () => {
  for (let target = 4500; target <= 22500; target += 13) {
    const { shots } = plan({ ...sample, targetDurationMs: target,
      shots: sample.shots.map((s, i) => ({ ...s, weightMs: i % 3 === 0 ? 1 : i ** 7 + 1 })) });
    assert.equal(shots[0].startMs, 0);
    assert.equal(shots.at(-1).endMs, target);
    for (const [i, s] of shots.entries()) {
      assert.equal(s.tile, i + 1);
      assert.equal(s.endMs - s.startMs, s.durationMs);
      assert.ok(s.durationMs >= 500 && s.durationMs <= 2500);
      if (i > 0) assert.equal(s.startMs, shots[i - 1].endMs);
    }
  }
  assert.ok(plan({ ...sample, targetDurationMs: 22500 }).shots.every(s => s.durationMs === 2500));
});

test('selects nearest viable multiple of nine and honors chosen group size', () => {
  const sourceShots = Array.from({ length: 15 }, (_, i) => ({ startMs: i * 1000, endMs: (i + 1) * 1000 }));
  const input = { sourceDurationMs: 15000, targetDurationMs: 15000, sourceShots };
  assert.equal(plan(input).shotCount, 18);
  assert.equal(plan({ ...input, groupCount: 1 }).shotCount, 9);
  assert.throws(() => plan({ ...input, targetDurationMs: 4000 }), /无法/);
});

test('rejects source gaps, transitions as references, endpoint samples and repeated frames', () => {
  const withFirst = first => ({ ...sample, shots: [first, ...sample.shots.slice(1)] });
  assert.throws(() => plan({ ...sample, sourceShots: [{ startMs: 1, endMs: 11000 }] }), /不连续/);
  assert.throws(() => plan(withFirst({ sources: [1], frameMs: 200 })), /过渡/);
  assert.throws(() => plan(withFirst({ sources: [2], frameMs: 11000 })), /抽帧/);
  assert.throws(() => plan(withFirst({ sources: [2], frameMs: 1500 })), /递增/);
  assert.throws(() => plan({ ...sample, shots: sample.shots.slice(0, 8) }), /恰好/);
});

test('plans the full long source by group without exceeding the video model duration', () => {
  const input = {
    sourceDurationMs: 43500, targetDurationMs: 43500, minShotMs: 1000, maxGroupMs: 15000,
    sourceShots: [{ startMs: 0, endMs: 43500 }],
  };
  assert.equal(plan(input).groupCount, 3);
  const { shots } = plan({ ...input, shots: Array.from({ length: 27 }, (_, i) => ({
    sources: [1], frameMs: 200 + i * 1450, weightMs: i < 9 ? 10000 : 1000,
  })) });
  assert.equal(shots.at(-1).endMs, 43500);
  for (let group = 1; group <= 3; group++) {
    const rows = shots.filter(shot => shot.group === group);
    assert.equal(rows.length, 9);
    assert.ok(rows.at(-1).endMs - rows[0].startMs <= 15000);
    assert.ok(rows.every(shot => shot.durationMs >= 1000 && shot.durationMs <= 2500));
  }
});

test('content planner starts near eight seconds and honors scene and action boundaries', () => {
  const result = plan({ mode: 'content', durationMs: 30000, boundaryCandidates: [
    { atMs: 9000, kind: 'scene' }, { atMs: 16000, kind: 'actionEnd' }, { atMs: 24000, kind: 'speechPause' },
    { atMs: 1000, kind: 'scene' }, { atMs: 28000, kind: 'scene' },
  ] });
  assert.deepEqual(result.segments.map(s => s.durationMs), [9000, 7000, 8000, 6000]);
  assert.equal(result.segments[1].startMs, 9000);
  assert.ok(result.segments.every(s => !('tile' in s)));
});

test('balances the tail rather than emitting a one-second group, even with dense scene cuts', () => {
  const result = plan({ mode: 'content', durationMs: 31000, boundaryCandidates:
    Array.from({ length: 30 }, (_, i) => ({ atMs: (i + 1) * 1000, kind: 'scene' })) });
  assert.equal(result.segments.length, 4);
  assert.ok(result.segments.every(s => s.durationMs >= 7000 && s.durationMs <= 9000));
  assert.equal(result.segments.at(-1).endMs, 31000);
});

test('keeps an audio phrase together when another viable boundary exists', () => {
  const { segments } = plan({ mode: 'content', durationMs: 16000, boundaryCandidates: [
    { atMs: 8000, kind: 'scene' }, { atMs: 9000, kind: 'speechPause' },
  ], avoidRanges: [{ startMs: 6500, endMs: 9000 }] });
  assert.deepEqual(segments.map(s => s.durationMs), [9000, 7000]);
});

test('relaxes the comfort floor when mathematically impossible, not the ten-second cap', () => {
  for (const total of [3800, 10500, 11001, 12001, 43500, 539999]) {
    const got = plan({ mode: 'content', durationMs: total });
    assert.equal(got.segments.at(-1).endMs, total);
    assert.ok(got.segments.every(s => s.durationMs > 0 && s.durationMs <= 10000));
    assert.equal(got.shortDurationAdjusted, total < 12000 && (total < 6000 || total > 10000));
  }
  assert.throws(() => plan({ mode: 'content', durationMs: 30000, maxSegmentMs: 31000 }), /30 秒/);
});

test('adaptive duration respects catalog, natural cuts, discrete padding and short tails', () => {
  const run = (ms, opts={}) => plan({mode:'content', durationMs:ms,
    supportedDurationsMs:Array.from({length:27},(_,i)=>4000+i*1000), ...opts}).segments;
  for (const [ms,expected] of [[24000,[24000]], [30000,[30000]], [35000,[18000,17000]],
    [45000,[23000,22000]], [60000,[30000,30000]]]) {
    assert.deepEqual(run(ms).map(x=>x.durationMs),expected);
  }
  assert.equal(run(35000,{boundaryCandidates:[{atMs:16000,kind:'scene'}]})[0].endMs,16000);
  assert.equal(run(3210)[0].generationDurationMs,4000);
  assert.deepEqual(run(19000,{supportedDurationsMs:[5000,10000]}).map(x=>x.generationDurationMs),[10000,10000]);
  assert.throws(()=>run(15000,{supportedDurationsMs:[]}));
});
