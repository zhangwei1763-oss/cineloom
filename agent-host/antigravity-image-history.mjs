// pi-ai wraps a batch of tool images as a synthetic user message. That
// wrapper isn't a new user turn. Keep original text and current-turn pictures;
// previous pictures don't consume the local bridge's request-body budget.
const TOOL_IMAGE_MARKER = 'Attached image(s) from tool result:';
const HISTORY_IMAGE_NOTICE = '[上轮图片未再次发送。如需核对画面，请明确引用后重新读取。]';

function isToolImageMessage(message) {
  const parts = message?.content;
  return Array.isArray(parts) && parts.length > 1
    && parts[0]?.type === 'text' && parts[0].text === TOOL_IMAGE_MARKER
    && parts.slice(1).every(part => part?.type === 'image_url');
}

export function stripLocalAntigravityImageHistory(payload) {
  const messages = payload?.messages;
  if (!Array.isArray(messages)) return payload;
  const boundary = messages.findLastIndex(msg => msg?.role === 'user' && !isToolImageMessage(msg));
  if (boundary < 1) return payload;
  let changed = false;
  const cleaned = messages.map((msg, i) => {
    if (i >= boundary || (msg?.role !== 'user' && msg?.role !== 'tool')
        || !Array.isArray(msg.content) || !msg.content.some(part => part?.type === 'image_url')) return msg;
    changed = true;
    return { ...msg, content: msg.content.map(part => part?.type === 'image_url'
      ? { type: 'text', text: HISTORY_IMAGE_NOTICE } : part) };
  });
  return changed ? { ...payload, messages: cleaned } : payload;
}
