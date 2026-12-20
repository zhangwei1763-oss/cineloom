import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const GROUP_SIZE = 9;
const MIN_MS = 500;
const MAX_MS = 2500;
const MAX_GROUPS = 24;
const MAX_SOURCE_MS = 24 * 60 * 60 * 1000;

function assert(ok, message) {
  if (!ok) throw new Error(message);
}

function between(value, min, max) {
  return Number.isSafeInteger(value) && value >= min && value <= max;
}



function allocate(target, weights, minimum, maximum) {
  const clamp = value => Math.min(maximum, Math.max(minimum, value));
  if (target === weights.length * minimum || target === weights.length * maximum) {
    return weights.map(() => target / weights.length);
  }
  let low = 0, high = maximum / Math.min(...weights);
  // Search for a shared scale; clipping enforces the allowed length per shot.
  for (let i = 0; i < 70; i++) {
    const mid = (low + high) / 2;
    const total = weights.reduce((sum, w) => sum + clamp(w * mid), 0);
    if (total <= target) low = mid;
    else high = mid;
  }
  const scaled = weights.map(w => clamp(w * low));
  const result = scaled.map(Math.floor);
  let remaining = target - result.reduce((sum, n) => sum + n, 0);
  const order = scaled.map((v, i) => ({ i, fraction: v - result[i] }))
    .sort((a, b) => b.fraction - a.fraction || a.i - b.i);
  for (const { i } of order) {
    if (remaining === 0) break;
    if (result[i] < maximum) {
      result[i]++;
      remaining--;
    }
  }
  assert(remaining === 0, '时长分配未闭合，不能生成');
  return result;
}

const SEGMENT_TARGET_MS = 8000;
const SEGMENT_COMFORT_MIN_MS = 6000;
const BOUNDARY_COST = { scene: 0, actionEnd: 0.25, speechPause: 0.4 };

export function planContentSegments(input) {
  const { durationMs, boundaryCandidates = [], avoidRanges = [], supportedDurationsMs } = input;
  assert(between(durationMs, 1, 540000), "需要明确的成片时长（最多 540 秒）");
  const adaptive = supportedDurationsMs !== undefined || input.maxSegmentMs !== undefined;
  if (supportedDurationsMs !== undefined) {
    assert(Array.isArray(supportedDurationsMs) && supportedDurationsMs.length > 0 &&
      supportedDurationsMs.every(ms => between(ms, 1, 30000)), "需要模型合法时长档位（毫秒）");
  }
  const limit = input.maxSegmentMs ?? (adaptive ? 30000 : 10000);
  assert(between(limit, 1000, 30000), "单段上限须在 1–30 秒内");
  const allowed = [...new Set(supportedDurationsMs ?? [])].filter(ms => ms <= limit).sort((a,b) => a-b);
  assert(!supportedDurationsMs || allowed.length, "当前上限下没有可用档位");
  const maxSegmentMs = allowed.at(-1) ?? limit;
  assert(Array.isArray(boundaryCandidates) && boundaryCandidates.length <= 2000, "内容切点清单无效");
  assert(Array.isArray(avoidRanges) && avoidRanges.length <= 2000, "连续动作或对白区间清单无效");
  const candidates = new Map();
  for (const point of boundaryCandidates) {
    assert(point && between(point.atMs, 1, durationMs - 1) && Object.hasOwn(BOUNDARY_COST, point.kind), "内容切点越界或类型无效");
    if (!candidates.has(point.atMs) || BOUNDARY_COST[point.kind] < BOUNDARY_COST[candidates.get(point.atMs)]) {
      candidates.set(point.atMs, point.kind);
    }
  }
  for (const range of avoidRanges) {
    assert(range && between(range.startMs, 0, durationMs - 1) && between(range.endMs, range.startMs + 1, durationMs),
      "连续动作或对白区间越界");
  }
  const minCount = Math.ceil(durationMs / maxSegmentMs);
  const targetMs = adaptive ? durationMs / minCount : Math.min(SEGMENT_TARGET_MS, maxSegmentMs);
  // Don't leave a short tail. Relax the comfort minimum only when no
  // partition can fit the whole clip under both the lower and upper limits.
  const minimumMs = Math.min(adaptive ? Math.max(allowed[0] ?? 0, SEGMENT_COMFORT_MIN_MS) : SEGMENT_COMFORT_MIN_MS, targetMs, Math.floor(durationMs / minCount));
  const times = new Set([0, durationMs, ...candidates.keys()]);
  for (let t = 250; t < durationMs; t += 250) times.add(t);
  // Include evenly balanced candidates when exact millisecond bounds
  // don't line up with the search grid.
  const balancedCount = Math.max(minCount, Math.round(durationMs / targetMs));
  const maxCount = Math.floor(durationMs / minimumMs);
  for (const count of new Set([minCount, Math.min(maxCount, balancedCount), maxCount])) {
    for (let i = 1; i < count; i++) times.add(Math.floor(i * durationMs / count));
  }
  for (let i = 1; i < minCount; i++) times.add(i * maxSegmentMs);
  const ordered = [...times].sort((a, b) => a - b);
  const scores = new Array(ordered.length).fill(Infinity);
  const prev = new Array(ordered.length).fill(-1);
  scores[0] = 0;
  for (let i = 1; i < ordered.length; i++) {
    const end = ordered[i];
    const boundary = end === durationMs ? 0 : (BOUNDARY_COST[candidates.get(end)] ?? 3.5) +
      (avoidRanges.some(range => end > range.startMs && end < range.endMs) ? 20 : 0);
    for (let j = i - 1; j >= 0; j--) {
      const length = end - ordered[j];
      if (length > maxSegmentMs) break;
      if (length < minimumMs) continue;
      const padding = (allowed.find(ms => ms >= length) ?? length) - length;
      const score = scores[j] + ((length - targetMs) / (adaptive ? 3000 : 1000)) ** 2 + boundary
        + (adaptive ? 10 + padding / 1000 : 0);
      if (score < scores[i]) {
        scores[i] = score;
        prev[i] = j;
      }
    }
  }
  const segments = [];
  for (let i = ordered.length - 1; i > 0; i = prev[i]) {
    assert(prev[i] >= 0, "无法在单段时长限制内覆盖全片");
    const startMs = ordered[prev[i]], endMs = ordered[i];
    segments.push({ startMs, endMs, durationMs: endMs - startMs,
      generationDurationMs: allowed.find(ms => ms >= endMs - startMs) ?? (endMs - startMs),
      endBoundary: endMs === durationMs ? "end" : (candidates.get(endMs) ?? "balanced") });
  }
  segments.reverse();
  return { durationMs, targetSegmentMs: targetMs, maxSegmentMs, shortDurationAdjusted: minimumMs < Math.min(SEGMENT_COMFORT_MIN_MS, targetMs),
    segments: segments.map((segment, i) => ({ group: i + 1, ...segment })) };
}

export function plan(input) {
  assert(input && typeof input === 'object' && !Array.isArray(input), '输入必须为 JSON 对象');
  if (input.mode === 'content') return planContentSegments(input);
  const { sourceDurationMs, targetDurationMs, sourceShots, shots, groupCount, minShotMs = MIN_MS, maxGroupMs = GROUP_SIZE * MAX_MS } = input;
  assert(between(minShotMs, MIN_MS, MAX_MS), "单镜下限无效");
  assert(between(maxGroupMs, GROUP_SIZE * minShotMs, GROUP_SIZE * MAX_MS), "当前视频模型时长上限不适合一组九镜");
  assert(between(sourceDurationMs, 1, MAX_SOURCE_MS), 'sourceDurationMs 须为有效视频毫秒时长');
  assert(between(targetDurationMs, 1, MAX_GROUPS * GROUP_SIZE * MAX_MS), 'targetDurationMs 超出有效范围');
  assert(Array.isArray(sourceShots) && between(sourceShots.length, 1, 2000), '请传入原片连续镜头列表');
  let previousEnd = 0;
  let usableCount = 0;
  sourceShots.forEach((shot, i) => {
    assert(shot && shot.startMs === previousEnd && between(shot.endMs, previousEnd + 1, sourceDurationMs),
      '原镜 ' + (i + 1) + ' 的时间范围不连续或越界');
    assert(shot.transition === undefined || typeof shot.transition === 'boolean', '过渡标记必须为布尔值');
    if (!shot.transition) usableCount++;
    previousEnd = shot.endMs;
  });
  assert(previousEnd === sourceDurationMs, '原片末镜必须覆盖至实际结束');
  assert(usableCount > 0, '没有可采用的原片镜头');

  const minGroups = Math.ceil(targetDurationMs / maxGroupMs);
  const maxGroups = Math.min(MAX_GROUPS, Math.floor(targetDurationMs / (GROUP_SIZE * minShotMs)));
  assert(minGroups <= maxGroups, `目标时长无法按每组 9 镜、每镜 ${minShotMs}–2500ms、每组最多 ${maxGroupMs}ms 分配`);
  let groups = groupCount;
  if (groups === undefined) {
    groups = minGroups;
    for (let candidate = minGroups + 1; candidate <= maxGroups; candidate++) {
      if (Math.abs(candidate * GROUP_SIZE - usableCount) < Math.abs(groups * GROUP_SIZE - usableCount)) groups = candidate;
    }
  }
  assert(between(groups, minGroups, maxGroups), '指定的九镜组数与目标时长不兼容');
  const shotCount = groups * GROUP_SIZE;
  const result = { groupCount: groups, shotCount, targetDurationMs };
  if (shots === undefined) return result;
  assert(Array.isArray(shots) && shots.length === shotCount, '新镜必须恰好为 ' + shotCount + ' 镜');

  let lastFrame = -1;
  let previousSources = [];
  const useCounts = new Map();
  shots.forEach((shot, i) => {
    const label = '新镜 ' + (i + 1) + '：';
    const sources = shot?.sources;
    assert(Array.isArray(sources) && sources.length > 0 && sources.every((n, j) =>
      between(n, 1, sourceShots.length) && (j === 0 || n === sources[j - 1] + 1)), label + '来源须为连续原镜编号');
    assert(sources.every(n => !sourceShots[n - 1].transition), label + '过渡占位不能当作新镜素材');
    if (previousSources.length) {
      const prevLast = previousSources[previousSources.length - 1];
      assert(sources[0] > prevLast || (sources.length === 1 && previousSources.length === 1 && sources[0] === prevLast),
        label + '来源倒序或重叠；仅允许同一原镜按不同取帧点拆细');
    }
    assert(between(shot.frameMs, lastFrame + 1, sourceDurationMs - 1) && sources.some(n => {
      const s = sourceShots[n - 1];
      return shot.frameMs >= s.startMs && shot.frameMs < s.endMs;
    }), label + '抽帧点须落在采用的原镜内并递增');
    assert(shot.weightMs === undefined || between(shot.weightMs, 1, MAX_SOURCE_MS), label + '节拍权重须为正整数毫秒');
    for (const source of sources) useCounts.set(source, (useCounts.get(source) || 0) + 1);
    lastFrame = shot.frameMs;
    previousSources = sources;
  });

  const weights = shots.map(shot => shot.weightMs ?? shot.sources.reduce((sum, n) => {
    const s = sourceShots[n - 1];
    return sum + (s.endMs - s.startMs) / useCounts.get(n);
  }, 0));
  const chunks = Array.from({ length: groups }, (_, i) => weights.slice(i * GROUP_SIZE, (i + 1) * GROUP_SIZE));
  const groupDurations = allocate(targetDurationMs, chunks.map(ws => ws.reduce((sum, w) => sum + w, 0)),
    GROUP_SIZE * minShotMs, maxGroupMs);
  const durations = chunks.flatMap((ws, i) => allocate(groupDurations[i], ws, minShotMs, MAX_MS));
  let cursor = 0;
  return { ...result, shots: shots.map(({ sources, frameMs }, i) => {
    const durationMs = durations[i];
    const startMs = cursor;
    cursor += durationMs;
    return { index: i + 1, group: Math.floor(i / GROUP_SIZE) + 1, tile: i % GROUP_SIZE + 1,
      sources, frameMs, startMs, endMs: cursor, durationMs };
  }) };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const input = JSON.parse(readFileSync(0, 'utf8'));
    process.stdout.write(JSON.stringify({ ok: true, ...plan(input) }) + '\n');
  } catch (error) {
    process.stdout.write(JSON.stringify({ ok: false, error: error.message }) + '\n');
    process.exitCode = 1;
  }
}
