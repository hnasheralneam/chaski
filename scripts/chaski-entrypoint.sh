#!/bin/sh
set -eu

# Named volumes created by earlier images are owned by root. Take ownership as root, then run Chaski as the
# unprivileged user so commands and tools inherit that user instead of root.
if [ "$(id -u)" = "0" ]; then
  mkdir -p "${CHASKI_HOME:-/data}" /projects
  chown -R chaski:chaski "${CHASKI_HOME:-/data}" /projects
  exec su-exec chaski "$@"
fi

exec "$@"
