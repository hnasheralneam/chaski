import type { Streaming } from '../hooks/useSessions';
import { compactNumber } from './format.ts';

const QUIET_MS = 3000;

const WRITING: Record<string, string> = {
  write: 'Writing a file', edit: 'Writing an edit', execute: 'Writing a command', todo_write: 'Updating the plan', subagent: 'Briefing a subagent',
};

function size(bytes: number): string {
  return bytes < 1024 ? '' : ` ${(bytes / 1024).toFixed(1)} KB`;
}

/** What the model is doing while it shows no text. Before its first sign of life it is still reading the conversation. */
export function waitingLabel(s: Streaming, waitedMs: number, contextTokens: number): string {
  if (s.retry) return `${s.retry} Trying again…`;
  if (s.writing) return `${WRITING[s.writing.tool] ?? `Preparing ${s.writing.tool}`}…${size(s.writing.bytes)}`;
  if (s.thinking || waitedMs < QUIET_MS) return 'Thinking…';
  return contextTokens < 1000 ? 'Waiting for the model…' : `Reading ${compactNumber(contextTokens)} tokens…`;
}
