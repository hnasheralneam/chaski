import type { SessionEvent } from '../types';
import { parseArgs } from './format';
import { endingOf, unsentIn, type Ending, type Unsent } from './recovery';

export interface ToolStep {
  type: 'tool';
  callId: string;
  name: string;
  args: Record<string, any>;
  call: SessionEvent;
  result?: SessionEvent;
  failed: boolean;
  stopped: boolean;
  /** The approval this call needed: 'waiting' until someone answered. */
  approval?: string;
  activity: SessionEvent[];
}

export interface EventItem {
  type: 'thinking' | 'text' | 'notice' | 'interrupted' | 'compaction';
  event: SessionEvent;
}

export type TurnItem = ToolStep | EventItem;

export interface Turn {
  key: number;
  endSeq: number;
  /** How many events it was built from. */
  size: number;
  user?: SessionEvent;
  work: TurnItem[];
  answer?: SessionEvent;
  /** What belongs right above the answer: a first part that broke off, or the answer whose images were then corrected. */
  lead: TurnItem[];
  after: TurnItem[];
  /** Why the turn stopped short of a complete answer, if it did. */
  ending?: Ending;
  unsent: Unsent[];
  toolCount: number;
  elapsedMs: number;
}

interface Draft {
  user?: SessionEvent;
  events: SessionEvent[];
}

export interface Todo {
  content: string;
  status: 'pending' | 'in_progress' | 'completed';
}

/** Drops events that a later rewind took back, as the server does when it builds the model's context. */
export function activeEvents(events: SessionEvent[]): SessionEvent[] {
  if (!events.some((e) => e.kind === 'session/rewind')) return events;
  const out: SessionEvent[] = [];
  for (const ev of events) {
    if (ev.kind !== 'session/rewind') out.push(ev);
    else while (out.length && out[out.length - 1].seq >= ev.payload.from_seq) out.pop();
  }
  return out;
}

/** The agent's current task list: its newest one, unless that was finished before the latest message. */
export function currentTodos(events: SessionEvent[]): Todo[] {
  let messageAfter = false;
  for (let i = events.length - 1; i >= 0; i--) {
    const ev = events[i];
    if (ev.kind === 'user/message') messageAfter = true;
    if (ev.kind !== 'tool/call' || ev.payload.name !== 'todo_write') continue;
    const list = parseArgs(ev.payload.arguments).todos;
    const todos: Todo[] = Array.isArray(list) ? list.filter((t) => t && typeof t.content === 'string') : [];
    return messageAfter && todos.every((t) => t.status === 'completed') ? [] : todos;
  }
  return [];
}

/** Groups the flat event log into user turns, pairing each tool call with its result. */
export function buildTurns(events: SessionEvent[], before: Turn[] = []): Turn[] {
  const drafts: Draft[] = [];
  for (const ev of events) {
    if (ev.kind === 'user/message') drafts.push({ user: ev, events: [] });
    else {
      if (drafts.length === 0) drafts.push({ events: [] });
      drafts[drafts.length - 1].events.push(ev);
    }
  }
  // Turns from before that did not change stay the same objects, so their views need not render again.
  const known = new Map(before.map((t) => [t.key, t]));
  return drafts.map((d) => {
    const [first, last] = [d.user ?? d.events[0], d.events[d.events.length - 1] ?? d.user];
    const old = known.get(first!.seq);
    return old?.endSeq === last!.seq && old.size === d.events.length ? old : toTurn(d);
  }).filter((t) => t.user || t.work.length || t.answer || t.after.length);
}

function toTurn({ user, events }: Draft): Turn {
  const items: TurnItem[] = [];
  const steps = new Map<string, ToolStep>();
  let answerIdx = -1;
  let checkedIdx = -1; // the answer that the image check sent back for correction

  for (const ev of events) {
    const p = ev.payload || {};
    switch (ev.kind) {
      case 'assistant/message':
        if (p.reasoning) items.push({ type: 'thinking', event: ev });
        if (p.content) items.push({ type: 'text', event: ev });
        if (p.content && !p.tool_calls?.length) answerIdx = items.length - 1;
        break;
      case 'tool/call': {
        const step: ToolStep = {
          type: 'tool', callId: p.tool_call_id, name: p.name, args: parseArgs(p.arguments),
          call: ev, failed: false, stopped: false, activity: [],
        };
        steps.set(step.callId, step);
        items.push(step);
        break;
      }
      case 'tool/result': {
        const step = steps.get(p.tool_call_id);
        if (step) {
          step.result = ev;
          step.stopped = Boolean(p.interrupted);
          step.failed = !step.stopped && (Boolean(p.is_error) || /\[exit error: [^\]]*\]\s*$/.test(p.content || ''));
        }
        break;
      }
      case 'approval/request': {
        const step = steps.get(p.tool_call_id);
        if (step) step.approval = 'waiting';
        break;
      }
      case 'approval/decision': {
        const step = steps.get(p.tool_call_id);
        if (step) step.approval = p.decision;
        break;
      }
      case 'subagent/event':
      case 'coding_agent/event':
      case 'pi/event': {
        // A background run can report after its turn; that belongs to none of this turn's steps.
        const open = p.tool_call_id ? steps.get(p.tool_call_id) : [...steps.values()].reverse().find((s) => !s.result);
        if (open) open.activity.push(ev);
        break;
      }
      case 'run/resumed':
        if (p.image_check) checkedIdx = answerIdx;
        break;
      case 'compaction/summary':
        items.push({ type: 'compaction', event: ev });
        break;
      case 'file/undo':
      case 'file/edit':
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
  let leadIdx = Math.max(answerIdx, 0);
  for (let i = answerIdx - 1; i >= 0; i--) {
    const it = items[i];
    if (it.type === 'thinking' || it.type === 'notice') continue;
    if ((it.type === 'text' && it.event.payload.truncated) || (it.type === 'interrupted' && it.event.payload.partial_content)) leadIdx = i;
    else break;
  }
  if (checkedIdx >= 0 && checkedIdx < answerIdx) leadIdx = Math.min(leadIdx, checkedIdx);
  // Time spent stopped, waiting for the user to continue, is not work.
  let idleMs = 0;
  events.forEach((e, i) => {
    if (e.kind === 'run/resumed' && !e.payload.image_check && i > 0) idleMs += Date.parse(e.created_at) - Date.parse(events[i - 1].created_at);
  });
  // Elapsed time stops at the last model or tool event, so a later manual compaction does not inflate it.
  const lastWork = [...events].reverse().find((e) => /^(assistant|tool|run)\//.test(e.kind));
  return {
    key: all[0].seq,
    endSeq: all[all.length - 1].seq,
    size: events.length,
    user,
    work: answerItem ? items.slice(0, leadIdx) : items,
    answer: answerItem?.event,
    lead: answerItem ? items.slice(leadIdx, answerIdx) : [],
    after: answerItem ? items.slice(answerIdx + 1) : [],
    ending: endingOf(events),
    unsent: unsentIn(events),
    toolCount: items.filter((it) => it.type === 'tool').length,
    elapsedMs: lastWork ? Date.parse(lastWork.created_at) - Date.parse(all[0].created_at) - idleMs : 0,
  };
}
