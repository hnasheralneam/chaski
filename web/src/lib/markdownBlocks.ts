const FENCE = /^ {0,3}(`{3,}|~{3,})(.*)$/;
// What such a line starts can reach across blank lines, or be used by text far away from it.
const FAR_REACHING = /^ {0,3}(?:\[[^\]]+\]:|<(?:pre|script|style|textarea|!|\?))/i;
const LIST_ITEM = /^(?:[-*+]|\d{1,9}[.)])(?:\s|$)/;

/**
 * Cuts Markdown into pieces that render the same alone as together. While an answer streams, all but the last piece
 * stay as they are, so only the end is parsed again.
 */
export function markdownBlocks(text: string): string[] {
  const blocks: string[] = [];
  let start = 0;
  let fence = '';
  let afterBlank = false;
  for (let at = 0; at < text.length;) {
    const end = text.indexOf('\n', at);
    const line = text.slice(at, end < 0 ? text.length : end);
    if (fence) {
      const close = FENCE.exec(line);
      if (close && close[1].startsWith(fence) && !close[2].trim()) fence = '';
    } else {
      if (FAR_REACHING.test(line)) return [text];
      // A line without indent that is not a list item ends any list before it.
      if (afterBlank && at > start && /^\S/.test(line) && !LIST_ITEM.test(line)) {
        blocks.push(text.slice(start, at));
        start = at;
      }
      const open = FENCE.exec(line);
      if (open && !(open[1][0] === '`' && open[2].includes('`'))) fence = open[1];
    }
    afterBlank = !line.trim();
    if (end < 0) break;
    at = end + 1;
  }
  blocks.push(text.slice(start));
  return blocks;
}
