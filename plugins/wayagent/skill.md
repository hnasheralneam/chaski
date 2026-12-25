# Wayagent Plugin

Use these tools to spin up and drive isolated `wayagent` headless Wayland desktop containers for testing:

- `wayagent_start`: Start a container (default `ghcr.io/hnasheralneam/wayagent:debian`, or pass a custom/derived image with GUI apps installed). Publishes a loopback human-takeover viewer URL by default and mounts `/tmp/rt/wayagent.sock` inside the container.
- `wayagent_list`: Inspect running and stopped wayagent containers managed by this plugin.
- `wayagent_exec`: Run commands inside a running container with `WAYAGENT_SOCKET=/tmp/rt/wayagent.sock` already set (e.g. `["wayagent", "ctl", "launch", "..."]`, `["wayagent", "ctl", "state", "--bboxes"]`).
- `wayagent_logs`: Read recent `wayagentd` logs to diagnose startup or compositor issues.
- `wayagent_stop` / `wayagent_remove`: Clean up containers when tests finish. Only containers labeled `chaski.plugin=wayagent` can be touched.

## Good practices
- Pass a short `note` when starting a container so it is easy to identify on the Wayagent page.
- Stop and remove temporary test containers once testing is done unless the user asked to keep them running.
