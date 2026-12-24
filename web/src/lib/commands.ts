export type CommandName = 'btw' | 'goal';

/** What the composer offers after a slash. Anything else that starts with one is an ordinary message. */
export const COMMANDS: { name: CommandName; hint: string }[] = [
  { name: 'btw', hint: 'Ask on the side. Nothing is interrupted or saved.' },
  { name: 'goal', hint: 'Work on its own until this is reached. Or: pause, resume, clear.' },
];

/** The command a message starts with, once its name is complete, and what follows it. */
export function parseCommand(text: string): { name: CommandName; rest: string } | null {
  const [, name, rest] = /^\/([a-z]+)(?:\s+([\s\S]*))?$/.exec(text) ?? [];
  const command = COMMANDS.find((c) => c.name === name);
  return command ? { name: command.name, rest: rest?.trim() ?? '' } : null;
}

/** Commands whose name is still being typed. */
export const completions = (text: string) => (/^\/[a-z]*$/.test(text) ? COMMANDS.filter((c) => `/${c.name}`.startsWith(text)) : []);
