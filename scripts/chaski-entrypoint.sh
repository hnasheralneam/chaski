#!/bin/sh
set -eu

# The image starts as the unprivileged chaski user. If a caller still starts it as root (with the capabilities a
# hardened runtime normally drops), take ownership of old root-owned volumes and drop privileges.
if [ "$(id -u)" = "0" ]; then
  mkdir -p "${CHASKI_HOME:-/data}" /projects
  chown -R chaski:chaski "${CHASKI_HOME:-/data}" /projects
  exec su-exec chaski "$@"
fi

exec "$@"
