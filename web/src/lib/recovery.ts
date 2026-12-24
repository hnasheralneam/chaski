import type { Attachment, SessionEvent } from '../types';

/** How a turn ended when it did not end with a complete answer. */
export interface Ending {
  seq: number;
  title: string;
  hint: string;
  /** The raw error, for people who want it. */
  detail?: string;
  /** Something went wrong, rather than the run being stopped or paused. */
  failed: boolean;
  /** Plan items the turn left unfinished when it reached the step limit. */
  planLeft?: number;
}

/** A queued message the server could not send before it stopped. */
export interface Unsent {
  text: string;
  attachments?: Attachment[];
}

const KEPT = 'Finished steps are kept.';

/** The sentence to show for a notice. Sessions from before errors were explained hold only the raw text. */
export function noticeText(message: string): string {
  if (/^LLM error: /.test(message)) return 'The model request failed.';
  return message.replace(/ Send "continue" [^.]*\.$/, '');
}

function noticeEnding(ev: SessionEvent): Ending | undefined {
  const { message = '', problem, detail, plan_left: planLeft } = ev.payload;
  const legacy = /^(LLM|Model) error: /.test(message);
  const paused = problem === 'paused' || /^Paused after \d+ steps/.test(message);
  if (!problem && !legacy && !paused) return undefined;
  return {
    seq: ev.seq,
    title: noticeText(message),
    hint: planLeft ? `${planLeft} plan ${planLeft === 1 ? 'item is' : 'items are'} left. ${KEPT}` : KEPT,
    planLeft,
    detail: detail ?? (legacy ? message : undefined),
    failed: !paused && problem !== 'truncated',
  };
}

/** Mirrors the server's rule for which turns can be continued. */
export function endingOf(events: SessionEvent[]): Ending | undefined {
  for (let i = events.length - 1; i >= 0; i--) {
    const ev = events[i];
    if (ev.kind === 'system/notice') {
      const ending = noticeEnding(ev);
      if (ending) return ending;
    } else if (ev.kind === 'run/interrupted') {
      const restart = ev.payload.reason === 'restart';
      return { seq: ev.seq, title: restart ? 'Chaski restarted during this run' : 'Stopped', hint: KEPT, failed: false };
    } else if (/^(user|assistant|tool|run)\//.test(ev.kind)) return undefined;
  }
  return undefined;
}

export function unsentIn(events: SessionEvent[]): Unsent[] {
  return events.flatMap((ev) => (ev.kind === 'system/notice' && ev.payload.unsent ? [ev.payload.unsent as Unsent] : []));
}
