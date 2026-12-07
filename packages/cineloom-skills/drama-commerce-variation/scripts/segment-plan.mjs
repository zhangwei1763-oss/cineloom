import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const DAY_MS = 86_400_000;
const integer = (value, min, max = DAY_MS) => Number.isSafeInteger(value) && value >= min && value <= max;
const nonempty = value => typeof value === 'string' && value.trim().length > 0;
function ensure(condition, detail) {
  if (!condition) throw new Error(detail);
}

export function plan(input) {
  ensure(input && typeof input === 'object' && !Array.isArray(input), '输入必须为 JSON 对象');
  const { sourceDurationMs, targetDurationMs, maxSegmentMs, supportedDurationsMs,
    maxBoardsPerSegment = 1, boards, shots } = input;
  ensure(integer(sourceDurationMs, 1) && integer(targetDurationMs, 1), '先填原片实测时长和已确认的目标时长（毫秒）');
  ensure(integer(maxSegmentMs, 1) && integer(maxBoardsPerSegment, 1, 36), '缺少有效的单段时长或分镜板数量上限');
  ensure(Array.isArray(boards) && boards.length > 0 && boards.length <= 300, '缺少已确认的分镜板');
  ensure(Array.isArray(shots) && shots.length > 0 && shots.length <= 300, '缺少已确认的逐镜计划');

  let allowed;
  if (supportedDurationsMs !== undefined) {
    ensure(Array.isArray(supportedDurationsMs) && supportedDurationsMs.length > 0 &&
      supportedDurationsMs.every(n => integer(n, 1, maxSegmentMs)), '生成档位必须为不超过单段上限的整毫秒数');
    allowed = [...new Set(supportedDurationsMs)].sort((a, b) => a - b);
  }
  const usableLimit = allowed?.at(-1) ?? maxSegmentMs;
  const byBoard = new Map();
  for (const { id, nodeId, resourceId } of boards) {
    ensure(nonempty(id) && nonempty(nodeId) && nonempty(resourceId) && !byBoard.has(id), '分镜板重复，或未绑定画布节点和已验收媒体');
    byBoard.set(id, { id, nodeId, resourceId });
  }

  let targetCursor = 0;
  const seenShot = new Set(), seenDialogue = new Set(), seenBoard = new Set(), blocks = [];
  for (const s of shots) {
    ensure(s && nonempty(s.id) && !seenShot.has(s.id), '镜号缺失或重复');
    ensure(byBoard.has(s.boardId), s.id + ' 未绑定本次已验收分镜板');
    ensure(integer(s.durationMs, 1), s.id + ' 的目标时长无效');
    const suppliedEvidence = s.sourceStartMs !== undefined || s.sourceEndMs !== undefined;
    ensure(!suppliedEvidence || (integer(s.sourceStartMs, 0, sourceDurationMs - 1)
      && integer(s.sourceEndMs, s.sourceStartMs + 1, sourceDurationMs)), s.id + ' 的原片区间越界或反向');
    const lines = s.dialogue ?? [];
    ensure(Array.isArray(lines), s.id + ' 的对白必须是列表');
    const dialogue = lines.map(d => {
      ensure(d && nonempty(d.id) && !seenDialogue.has(d.id), s.id + ' 的对白编号缺失或重复');
      ensure(nonempty(d.roleId) && nonempty(d.text) && ['lip', 'voice', 'unknown'].includes(d.mouth), s.id + ' 的对白角色、正文或口型字段无效');
      seenDialogue.add(d.id);
      return { id: d.id, roleId: d.roleId, mouth: d.mouth, ...(nonempty(d.language) ? { language: d.language } : {}), text: d.text };
    });
    seenShot.add(s.id);
    let block = blocks.at(-1);
    if (block?.board.id !== s.boardId) {
      ensure(!seenBoard.has(s.boardId), '同一分镜板不能跨不相邻镜头重复：' + s.boardId);
      seenBoard.add(s.boardId);
      block = { board: byBoard.get(s.boardId), durationMs: 0, shots: [] };
      blocks.push(block);
    }
    block.durationMs += s.durationMs;
    block.shots.push({
      id: s.id, boardId: s.boardId, durationMs: s.durationMs,
      ...(suppliedEvidence ? { sourceStartMs: s.sourceStartMs, sourceEndMs: s.sourceEndMs } : {}),
      targetStartMs: targetCursor, targetEndMs: targetCursor + s.durationMs, dialogue,
    });
    targetCursor += s.durationMs;
  }
  ensure(targetCursor === targetDurationMs, '逐镜合计 ' + targetCursor + 'ms，与确认目标 ' + targetDurationMs + 'ms 不符');
  ensure(seenBoard.size === byBoard.size, '存在未映射到脚本镜头的分镜板');

  const segments = [];
  for (const block of blocks) {
    ensure(block.durationMs <= usableLimit, block.board.id + ' 单板超过渠道时长：改用其他档位/渠道或经确认沿镜头边界分板，不截断台词');
    let seg = segments.at(-1);
    if (!seg || seg.boards.length === maxBoardsPerSegment || seg.durationMs + block.durationMs > usableLimit) {
      seg = { id: 'segment-' + (segments.length + 1), targetStartMs: block.shots[0].targetStartMs,
        targetEndMs: 0, durationMs: 0, boards: [], sourceWindows: [], shots: [] };
      segments.push(seg);
    }
    seg.boards.push(block.board);
    for (const shot of block.shots) {
      seg.shots.push({ ...shot, localStartMs: seg.durationMs, localEndMs: seg.durationMs + shot.durationMs });
      if (shot.sourceStartMs !== undefined) seg.sourceWindows.push({ shotId: shot.id, startMs: shot.sourceStartMs, endMs: shot.sourceEndMs });
      seg.durationMs += shot.durationMs;
      seg.targetEndMs = shot.targetEndMs;
    }
  }
  for (const seg of segments) {
    seg.requestDurationMs = allowed?.find(n => n >= seg.durationMs) ?? seg.durationMs;
    seg.trimExtraMs = seg.requestDurationMs - seg.durationMs;
  }
  const result = { sourceDurationMs, targetDurationMs, segments };
  return { planKey: createHash('sha256').update(JSON.stringify(result)).digest('hex').slice(0, 20), ...result };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    console.log(JSON.stringify({ ok: true, ...plan(JSON.parse(readFileSync(0, 'utf8'))) }));
  } catch (error) {
    console.log(JSON.stringify({ ok: false, error: error.message }));
    process.exitCode = 1;
  }
}
