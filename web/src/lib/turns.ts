import type { SessionEvent } from '../types';
import { parseArgs } from './format';

export interface ToolStep {
  type: 'tool';
  callId: string;
  name: string;
  args: Record<string, any>;
  call: SessionEvent;
  result?: SessionEvent;
  failed: boolean;
  activity: SessionEvent[];
}

export interface EventItem {
  type: 'text' | 'notice' | 'interrupted' | 'compaction';
  event: SessionEvent;
}

export type TurnItem = ToolStep | EventItem;

export interface Turn {
  key: number;
  endSeq: number;
  user?: SessionEvent;
  work: TurnItem[];
  answer?: SessionEvent;
  after: TurnItem[];
  toolCount: number;
  elapsedMs: number;
}

interface Draft {
  user?: SessionEvent;
  events: SessionEvent[];
}

/** Groups the flat event log into user turns, pairing each tool call with its result. */
export function buildTurns(events: SessionEvent[]): Turn[] {
  const drafts: Draft[] = [];
  for (const ev of events) {
    if (ev.kind === 'user/message') drafts.push({ user: ev, events: [] });
    else {
      if (drafts.length === 0) drafts.push({ events: [] });
      drafts[drafts.length - 1].events.push(ev);
    }
  }
  return drafts.map(toTurn).filter((t) => t.user || t.work.length || t.answer || t.after.length);
}

function toTurn({ user, events }: Draft): Turn {
  const items: TurnItem[] = [];
  const steps = new Map<string, ToolStep>();
  let answerIdx = -1;

  for (const ev of events) {
    const p = ev.payload || {};
    switch (ev.kind) {
      case 'assistant/message':
        if (p.content) items.push({ type: 'text', event: ev });
        if (p.content && !p.tool_calls?.length) answerIdx = items.length - 1;
        break;
      case 'tool/call': {
        const step: ToolStep = {
          type: 'tool', callId: p.tool_call_id, name: p.name, args: parseArgs(p.arguments),
          call: ev, failed: false, activity: [],
        };
        steps.set(step.callId, step);
        items.push(step);
        break;
      }
      case 'tool/result': {
        const step = steps.get(p.tool_call_id);
        if (step) {
          step.result = ev;
          step.failed = Boolean(p.is_error) || /\[exit error: [^\]]*\]\s*$/.test(p.content || '');
        }
        break;
      }
      case 'subagent/event':
      case 'pi/event': {
        const open = [...steps.values()].reverse().find((s) => !s.result);
        if (open) open.activity.push(ev);
        break;
      }
      case 'compaction/summary':
        items.push({ type: 'compaction', event: ev });
        break;
      case 'system/notice':
        items.push({ type: 'notice', event: ev });
        break;
      case 'run/interrupted':
        items.push({ type: 'interrupted', event: ev });
        break;
    }
  }

  const answerItem = answerIdx >= 0 ? (items[answerIdx] as EventItem) : undefined;
  const all = user ? [user, ...events] : events;
  // Elapsed time stops at the last model or tool event, so a later manual compaction does not inflate it.
  const lastWork = [...events].reverse().find((e) => /^(assistant|tool|run)\//.test(e.kind));
  return {
    key: all[0].seq,
    endSeq: all[all.length - 1].seq,
    user,
    work: answerItem ? items.slice(0, answerIdx) : items,
    answer: answerItem?.event,
    after: answerItem ? items.slice(answerIdx + 1) : [],
    toolCount: steps.size,
    elapsedMs: lastWork ? Date.parse(lastWork.created_at) - Date.parse(all[0].created_at) : 0,
  };
}
