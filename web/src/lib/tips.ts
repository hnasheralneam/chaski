/** A suggestion shown to users who don't know what to ask for, in their words. */
export interface Tip {
  /** What the button says, in everyday language. */
  label: string;
  /** The prompt a click puts in the composer, to review before sending. */
  prompt: string;
}

/**
 * Things a non-technical user might want, worded the way they would say it.
 * Prompts ask before changing or deleting anything: the agent runs with the
 * user's rights, so a tip must never lead to unattended destructive work.
 */
export const TIPS: Tip[] = [
  {
    label: 'Clean up my workspace',
    prompt: 'Check disk usage, large files, and old downloads in my workspace, and show me what can be cleaned up. Explain everything in plain language, and do not change or delete anything without asking me first.',
  },
  {
    label: 'Free up disk space',
    prompt: 'Find what is taking up the most space — large files, caches, old downloads — and give me a cleanup plan. Ask me before deleting anything.',
  },
  {
    label: 'Check what is running',
    prompt: 'Check what is using processor and memory right now, and summarize what is running in plain language. Suggest ways to speed things up before making any changes.',
  },
  {
    label: 'Organize my files',
    prompt: 'Look through my files and propose a simple way to organize them into folders. Show me the plan and ask me before moving anything.',
  },
  {
    label: 'Find a file I lost',
    prompt: 'Help me find a file I lost. Ask me its name or what was inside it, then search and show me where it is.',
  },
  {
    label: 'Back up my important files',
    prompt: 'Help me back up my important files and documents. Show me what would be copied and where it would go before anything happens.',
  },
  {
    label: 'Draft a checklist or plan',
    prompt: 'Help me turn a rough idea into a clear checklist with simple steps. Ask me a couple of quick questions first.',
  },
  {
    label: 'Set up a recurring task',
    prompt: 'Help me set up a task that runs automatically on a schedule, like a weekly backup or a reminder. Ask me what it should do and how often, then set it up.',
  },
  {
    label: 'Summarize a document',
    prompt: 'I’ll attach a document. Summarize it in plain language: the main points, and anything I need to do.',
  },
  {
    label: 'Understand an error message',
    prompt: 'I’ll paste an error message I saw. Explain what it means in plain language and how to fix it.',
  },
  {
    label: 'What are subagents?',
    prompt: 'Explain what subagents are in plain language: what they can do for me that a single chat cannot, with one simple example.',
  },
  {
    label: 'Show me a subagent in action',
    prompt: 'Show me how a subagent works by walking me through a small, safe example task, explaining each step in plain language. Do not run anything on my system yet.',
  },
  {
    label: 'Can subagents work in parallel?',
    prompt: 'Explain how subagents can work on several things at the same time, and when that would be useful for me, in plain language.',
  },
  {
    label: 'What else can you do?',
    prompt: 'Give me a short list of things you can help me with, in plain language, so I know what to ask for.',
  },
];

/** Picks `count` distinct tips at random, so each visit shows a fresh couple. */
export function pickTips(count: number, random: () => number = Math.random): Tip[] {
  const pool = [...TIPS];
  const picked: Tip[] = [];
  while (picked.length < count && pool.length > 0) {
    picked.push(pool.splice(Math.floor(random() * pool.length), 1)[0]);
  }
  return picked;
}
