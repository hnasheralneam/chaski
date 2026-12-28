#!/bin/sh
# Prepares the desktop's user, then hands over to the server that runs the desktop.
set -eu

# Files in /projects are shared with Chaski. On a bind mount, take the ID of the user on the host.
if [ -n "${DESKTOP_UID:-}" ] && [ "$DESKTOP_UID" != 0 ] && [ "$DESKTOP_UID" != "$(id -u user)" ]; then
  usermod --uid "$DESKTOP_UID" user
  chown -R user /home/user
fi
# In a container, Chaski writes as root. The desktop's user may change those files too.
uid="$(id -u user)"
if ! setpriv --reuid user --regid user --init-groups test -w /projects 2>/dev/null; then
  setfacl -m "u:$uid:rwX" -m "d:u:$uid:rwX" /projects 2>/dev/null || chown user /projects || true
fi

install -d -o user -m 700 "/run/user/$uid"
install -d -m 1777 /tmp/.X11-unix
rm -rf /tmp/.X1-lock /tmp/.X11-unix/X1 "/run/user/$uid"/*

exec setpriv --reuid user --regid user --init-groups env \
  HOME=/home/user USER=user LOGNAME=user SHELL=/bin/bash DISPLAY=:1 \
  XDG_RUNTIME_DIR="/run/user/$uid" DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" \
  chaski-desktop
