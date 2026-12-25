# Desktop

A full XFCE desktop (Debian, Firefox, file manager, terminal, text editor) in a container of its own. The user can watch it on the Desktop page.

- Prefer other tools where they do: `browser` for ordinary web pages, `execute` for commands in your own workspace. Use the desktop for programs with a window, or when a site needs a real browser.
- `run` starts programs: `firefox https://example.com` with `background` set, or `sudo apt-get install -y <program>`. Installed programs are lost when the container is made anew, for example by an upgrade.
- `computer` returns a screenshot after each action. Positions are its pixels. Look before you click, and use keys where you can: they miss less.
- `/projects` is the same folder for you and the desktop. Nothing else is shared; put files there to hand them over.
- There is one desktop for all sessions. Do not use it from two sessions or subagents at once.
- If a tool says that the user has taken control, stop and wait, or ask them. For passwords, codes, and payments, ask the user to take control on the Desktop page.
