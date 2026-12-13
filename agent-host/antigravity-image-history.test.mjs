import assert from 'node:assert/strict';
import test from 'node:test';
import { stripLocalAntigravityImageHistory } from './antigravity-image-history.mjs';

const photos = (count) => Array.from({ length: count }, (_, i) =>
  ({ type: 'image_url', image_url: { url: `data:image/png;base64,test${i}` } }));
const user = (content) => ({ role: 'user', content });
const toolBatch = (n) => user([{ type: 'text', text: 'Attached image(s) from tool result:' }, ...photos(n)]);
const imageCount = (payload) => payload.messages.reduce((n, message) => n +
  (Array.isArray(message.content) ? message.content.filter(p => p.type === 'image_url').length : 0), 0);
test('five historical previews do not consume the six-image current-turn budget', () => {
  const body = { model: 'gemini-test', messages: [user('older'), toolBatch(5), user('review the new six'), toolBatch(6)] };
  const next = stripLocalAntigravityImageHistory(body);
  assert.equal(imageCount(body), 11);
  assert.equal(imageCount(next), 6);
  assert.equal(next.messages[3], body.messages[3]);
  assert.match(next.messages[1].content[1].text, /未再次发送/);
});
test('a text-only follow-up remains text-only, current uploads and tool images are not stripped', () => {
  const first = user([{ type: 'text', text: 'inspect these' }, ...photos(2)]);
  const active = { messages: [first, toolBatch(2)] };
  assert.equal(stripLocalAntigravityImageHistory(active), active);
  assert.equal(imageCount(stripLocalAntigravityImageHistory({ messages: [...active.messages, user('continue writing')] })), 0);
});
