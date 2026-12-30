#!/usr/bin/env sh
# Installs or upgrades Chaski, in a container or directly on this machine:
#   curl -fsSL https://mychaski.dev/install.sh | sh
#
# It shows what it is going to do, installs what is missing, and picks up where it stopped when it is run again.
# Options go after "sh -s --", as in: curl ... | sh -s -- --yes --port 8090. See usage() below, or --help.
# For testing and forks:
#   CHASKI_REPO, CHASKI_IMAGE, CHASKI_DESKTOP_IMAGE, CHASKI_DOWNLOAD_URL (a folder with the binaries and SHA256SUMS), CHASKI_PROJECT (the name
#   of the containers and volumes), CHASKI_WAIT (seconds to wait for the first answer), CHASKI_PI_URL (a folder with Pi and SHA256SUMS), CHASKI_COMPOSE_URL
set -eu

usage() {
  cat <<'USAGE'
Installs or upgrades Chaski.

  curl -fsSL https://mychaski.dev/install.sh | sh
  curl -fsSL https://mychaski.dev/install.sh | sh -s -- [options]

Option                 Variable               Meaning
  -y, --yes            CHASKI_YES=yes         ask nothing: take the defaults, and install missing programs
  --container          CHASKI_MODE=container  run in a container (default)
  --direct             CHASKI_MODE=direct     run directly on this machine; only for virtual machines
  --dir FOLDER         CHASKI_DIR             where to install (default: ~/chaski)
  --port PORT          CHASKI_PORT            the port to listen on (default: 8085)
  --lan                CHASKI_LAN=yes         let other machines open Chaski
  --desktop            CHASKI_DESKTOP=yes     add a desktop for the agent, also to an existing installation
  --database URL       CHASKI_DATABASE_URL    direct: use this PostgreSQL instead of one in a container
  --engine ENGINE      CHASKI_ENGINE          podman (default on Linux) or docker, for a new installation
  --start HOW          CHASKI_START           direct: service (in the background), yes (in this terminal), or no
  --bin-dir FOLDER     CHASKI_INSTALL_DIR     direct: where the program goes
  --version VERSION    CHASKI_VERSION         a release such as v0.2.0, or latest
  --channel CHANNEL    CHASKI_CHANNEL         release (default), or git for the newest build of main
  --auto-patch         CHASKI_AUTO_PATCH=yes  install patch releases every night (also in Settings, Updates)
                       CHASKI_UPDATE_CHECKS   no turns off the daily check for updates
  -h, --help                                  show this
USAGE
}

MARK="# Written by Chaski's install.sh, which replaces this file on upgrades. Put changes in docker-compose.override.yml."

# --- Output ------------------------------------------------------------------

have() { command -v "$1" >/dev/null 2>&1; }
say() { printf '%s\n' "$*"; }
warn() { printf '%s\n' "$*" >&2; }
die() { stop_spinner; printf '\n%serror:%s %s\n' "$RED" "$OFF" "$*" >&2; exit 1; }

BOLD="" DIM="" RED="" GREEN="" YELLOW="" OFF="" FANCY=no
OK_MARK="ok:" BAD_MARK="failed:" NOTE_MARK="note:"
set_style() {
  [ -t 1 ] && [ "${TERM:-dumb}" != dumb ] || return 0
  FANCY=yes
  if [ -z "${NO_COLOR:-}" ]; then
    esc="$(printf '\033')"
    BOLD="${esc}[1m" DIM="${esc}[2m" RED="${esc}[31m" GREEN="${esc}[32m" YELLOW="${esc}[33m" OFF="${esc}[0m"
  fi
  case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in *UTF-8*|*utf8*|*utf-8*|*UTF8*) OK_MARK="✓" BAD_MARK="✗" NOTE_MARK="!" ;; esac
}
ok() { say "  $GREEN$OK_MARK$OFF $*"; }
note() { say "  $YELLOW$NOTE_MARK$OFF $*"; }

SPINNER=""
start_spinner() {
  if [ "$FANCY" = no ]; then say "  $1..."; return 0; fi
  (
    trap 'exit 0' TERM
    trap '' INT
    began="$(date +%s)"
    while kill -0 "$$" 2>/dev/null; do
      took=$(($(date +%s) - began))
      if [ "$took" -ge 5 ]; then took=" (${took}s)"; else took=""; fi
      for frame in '|' '/' '-' "\\"; do
        printf '\r  %s %s%s' "$frame" "$1" "$took"
        sleep 0.2 2>/dev/null || sleep 1
      done
    done
  ) &
  SPINNER=$!
}
stop_spinner() {
  [ -n "$SPINNER" ] || return 0
  kill "$SPINNER" 2>/dev/null || true
  wait "$SPINNER" 2>/dev/null || true
  SPINNER=""
  printf '\r\033[K'
}

# must LABEL COMMAND...: runs a step. If it fails, says why, and tries again as often as the user likes.
# Steps return 1 rather than exit, and may set WHY. SHOW=yes lets one write to the terminal, else that goes to the log.
WHY="" SHOW=no
must() {
  label="$1"
  shift
  while :; do
    WHY=""
    if [ "$SHOW" = yes ]; then
      say "  $label..."
      if "$@"; then ok "$label"; return 0; fi
      warn "  $RED$BAD_MARK$OFF $label"
    else
      printf '\n== %s\n' "$label" >>"$LOG"
      logged="$(($(wc -l <"$LOG")))"
      start_spinner "$label"
      if "$@" >>"$LOG" 2>&1 </dev/null; then stop_spinner; ok "$label"; return 0; fi
      stop_spinner
      warn "  $RED$BAD_MARK$OFF $label"
      sed "1,${logged}d" "$LOG" | tail -n 40 | sed 's/^/    /' >&2
    fi
    if [ -n "$WHY" ]; then warn "  $WHY"; fi
    if [ "$ASKING" = no ]; then
      KEEP_LOG=yes
      die "$label: this did not work. Run this script again to continue from here. Full log: $LOG"
    fi
    ask "  Press Enter to try again, or q to stop:" ""
    case "$REPLY" in q|Q|quit|n|no) quit ;; esac
  done
}

quit() {
  say ""
  if [ -f "${DIR:-/nonexistent}/.installing" ]; then
    say "Stopped. Your choices are saved: run this script again to continue."
  else
    say "Stopped. Chaski was not installed."
  fi
  exit 1
}

LOG="" TMP_DIR="" KEEP_LOG=no PATCH_LOCK_DIR=""
clean_up() {
  stop_spinner
  if [ -n "$PATCH_LOCK_DIR" ]; then rmdir "$PATCH_LOCK_DIR" 2>/dev/null || true; fi
  if [ -n "$TMP_DIR" ]; then rm -rf "$TMP_DIR"; fi
  if [ -n "$LOG" ] && [ "$KEEP_LOG" = no ]; then rm -f "$LOG"; fi
}

# --- Questions ---------------------------------------------------------------

# The script itself may be arriving on stdin, so questions go to the terminal.
TTY=no
if (: </dev/tty >/dev/tty) 2>/dev/null; then TTY=yes; fi

# ask QUESTION DEFAULT sets REPLY.
ask() {
  if [ -n "$2" ]; then printf '%s [%s] ' "$1" "$2" >/dev/tty; else printf '%s ' "$1" >/dev/tty; fi
  IFS= read -r REPLY </dev/tty || quit
  REPLY="${REPLY:-$2}"
}

# is_yes VALUE NAME
is_yes() {
  case "$1" in
    y|Y|yes|Yes|YES|true|1) return 0 ;;
    n|N|no|No|NO|false|0|'') return 1 ;;
  esac
  die "$2 must be yes or no, not \"$1\""
}
yes_or_no() { if is_yes "$1" "$2"; then printf yes; else printf no; fi; }

# --- Helpers -----------------------------------------------------------------

fetch() { # fetch URL FILE
  if have curl; then curl -fsSL "$1" -o "$2" --retry 2 --connect-timeout 20 </dev/null; else wget -qO "$2" "$1" </dev/null; fi
}

fetch_quietly() { # prints the page, if it answers soon
  if have curl; then curl -fsS --max-time 3 "$1" </dev/null 2>/dev/null; else wget -qO- -T 3 -t 1 "$1" </dev/null 2>/dev/null; fi
}

checksum() {
  if have sha256sum; then sha256sum "$1" | cut -d ' ' -f 1; else shasum -a 256 "$1" | cut -d ' ' -f 1; fi
}

# fetch_checked URL_OF_FOLDER FILE SUMS_FILE TARGET
fetch_checked() {
  fetch "$1/$2" "$4" || { WHY="Could not download $1/$2"; return 1; }
  fetch "$1/$3" "$TMP_DIR/sums" || { WHY="Could not download $1/$3"; return 1; }
  want="$(awk -v f="$2" '$2 == f || $2 == "*" f { print $1 }' "$TMP_DIR/sums")"
  if [ -z "$want" ] || [ "$want" != "$(checksum "$4")" ]; then
    rm -f "$4"
    WHY="The download does not match its published checksum, so it was thrown away."
    return 1
  fi
}

valid_port() {
  case "$1" in ''|*[!0-9]*|0*|??????*) return 1 ;; esac
  [ "$1" -le 65535 ]
}

port_reserved() { # ports that only root may use
  [ "$(id -u)" != 0 ] && [ "$ENGINE" = podman ] && [ "$1" -lt "$(cat /proc/sys/net/ipv4/ip_unprivileged_port_start 2>/dev/null || echo 1024)" ]
}

port_busy() {
  if have ss; then
    [ -n "$(ss -Hltn "sport = :$1" 2>/dev/null)" ]
  elif have lsof && lsof -v 2>&1 </dev/null | grep -q revision; then # BusyBox has one that ignores all options
    lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1
  elif have curl; then
    code=0
    curl -s --max-time 2 -o /dev/null "http://127.0.0.1:$1/" </dev/null || code=$?
    [ "$code" -ne 7 ] # 7: the connection was refused
  else
    return 1
  fi
}

free_port() { # prints the first free port from $1 on
  p="$1"
  while [ "$p" -lt $(($1 + 200)) ] && port_busy "$p"; do p=$((p + 1)); done
  printf '%s' "$p"
}

new_secret() {
  secret="$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')"
  [ "${#secret}" -eq 48 ] || die "could not read random bytes for the sign-in token"
  printf '%s' "$secret"
}

env_value() { # env_value FILE NAME: the first entry counts, as in Chaski
  [ -f "$1" ] || return 0
  sed -n "s/^[[:space:]]*$2[[:space:]]*=[[:space:]]*//p" "$1" | sed -n '1{s/[[:space:]]*$//;s/^["'\'']//;s/["'\'']$//;p;}'
}

# set_env FILE NAME VALUE replaces an entry or adds it.
set_env() {
  if grep -q "^$2=" "$1"; then
    changed="$(NAME="$2" VALUE="$3" awk 'index($0, ENVIRON["NAME"] "=") == 1 { print ENVIRON["NAME"] "=" ENVIRON["VALUE"]; next } { print }' "$1")"
    printf '%s\n' "$changed" >"$1" # writing in place keeps the permissions
  else
    if [ -n "$(tail -c 1 "$1")" ]; then echo >>"$1"; fi
    printf '%s\n' "$2=$3" >>"$1"
  fi
}

quoted() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"; }

short() { # a path as people write it
  case "$1" in "${HOME:-/nonexistent}"/*) printf '~%s' "${1#"$HOME"}" ;; *) printf '%s' "$1" ;; esac
}

machine_address() {
  addr=""
  if have ip; then addr="$(ip route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | sed -n 1p)"; fi
  if [ -z "$addr" ] && have ipconfig; then addr="$(ipconfig getifaddr en0 2>/dev/null || true)"; fi
  if [ -z "$addr" ] && have hostname; then addr="$(hostname 2>/dev/null || true)"; fi
  printf '%s' "${addr:-<address of this machine>}"
}

web_address() { # web_address LISTENING_HOST PORT
  case "$1" in
    127.*|localhost|::1) printf 'http://localhost:%s' "$2" ;;
    0.0.0.0|::|'[::]'|'') printf 'http://%s:%s' "$(machine_address)" "$2" ;;
    *) printf 'http://%s:%s' "$1" "$2" ;;
  esac
}

local_address() { # where this script reaches Chaski
  case "$BIND" in 0.0.0.0|::|'[::]'|'') printf 'http://127.0.0.1:%s' "$PORT" ;; *) printf 'http://%s:%s' "$BIND" "$PORT" ;; esac
}

wait_for_chaski() {
  limit="${CHASKI_WAIT:-90}"
  waited=0 answers=0
  while [ "$waited" -lt "$limit" ]; do
    case "$(fetch_quietly "$(local_address)/api/auth/status" || true)" in *'"required"'*) answers=$((answers + 1)) ;; *) answers=0 ;; esac
    if [ "$answers" -ge 2 ]; then return 0; fi # twice, as an old container may be about to stop
    sleep 1
    waited=$((waited + 1))
  done
  "$@" || true # shows the latest messages
  WHY="Chaski is not answering on port $PORT. Its latest messages are above."
  return 1
}

# --- Podman and Docker -------------------------------------------------------

# New installations on Linux use Podman, without root where possible. Macs use Docker Desktop, and installations that
# were made with Docker stay there, as that is where their data is.
COMPOSE_VERSION=v2.36.2
DOCKER_SUDO=no
dk() {
  if [ "$ENGINE" = podman ]; then podman "$@"
  elif [ "$DOCKER_SUDO" = yes ]; then as_root docker "$@"
  else docker "$@"
  fi
}
compose() {
  if [ "$ENGINE" = podman ]; then "$DIR/compose" "$@" </dev/null; else (cd "$DIR" && dk compose "$@" </dev/null); fi
}

choose_engine() { # needs SETTINGS and STATE
  recorded="$(env_value "$SETTINGS" CHASKI_ENGINE)"
  ENGINE="${CHASKI_ENGINE:-$recorded}"
  if [ -z "$ENGINE" ]; then ENGINE=podman; if [ "$OS" = darwin ]; then ENGINE=docker; fi; fi
  case "$ENGINE" in podman|docker) ;; *) die "CHASKI_ENGINE must be podman or docker, not \"$ENGINE\"" ;; esac
  if [ "$ENGINE" = podman ] && [ "$OS" = darwin ]; then die "on a Mac, Chaski needs CHASKI_ENGINE=docker."; fi
  if [ "$STATE" = upgrade ] && [ -n "$recorded" ] && [ "$ENGINE" != "$recorded" ]; then
    die "$DIR runs on $recorded, and its data is there. Set CHASKI_DIR to another folder for a new installation on $ENGINE."
  fi
  ENGINE_NAME=Podman COMPOSE_SAY="./compose"
  if [ "$ENGINE" = docker ]; then ENGINE_NAME=Docker COMPOSE_SAY="docker compose"; fi
  look_at_engine
}

# look_at_engine sets READY to ok or to what is wrong.
look_at_engine() {
  if ! have "$ENGINE"; then READY=missing; return 0; fi
  if [ "$ENGINE" = podman ]; then
    major="$(podman --version 2>/dev/null </dev/null | sed -n 's/^[^0-9]*\([0-9]*\)\..*/\1/p')"
    if [ "${major:-0}" -lt 4 ]; then READY=old
    elif [ "$(id -u)" = 0 ]; then READY=ok
    elif ! have newuidmap; then READY=missing
    elif ! grep -Eq "^($(id -un)|$(id -u)):" /etc/subuid 2>/dev/null || ! grep -Eq "^($(id -un)|$(id -u)):" /etc/subgid 2>/dev/null; then READY=ids
    else READY=ok
    fi
    return 0
  fi
  if said="$(dk info 2>&1 </dev/null)"; then
    if dk compose version >/dev/null 2>&1 </dev/null; then READY=ok; else READY=compose; fi
    return 0
  fi
  case "$said" in *"ermission denied"*) READY=denied ;; *) READY=stopped ;; esac
}
engine_works() { [ "$READY" = ok ]; }
engine_problem() {
  case "$READY" in
    missing) printf '%s is not installed' "$ENGINE_NAME" ;;
    old) printf 'Podman here is older than 4.0' ;;
    ids) printf 'your user has no range of user IDs for containers' ;;
    compose) printf 'Docker has no Compose plugin' ;;
    stopped) printf 'Docker is not running' ;;
    denied) printf 'your user is not allowed to use Docker' ;;
  esac
}

podman_packages() {
  case "$MANAGER" in
    apt-get) printf 'podman uidmap slirp4netns' ;;
    pacman|zypper) printf 'podman aardvark-dns' ;;
    apk) printf 'podman shadow-uidmap' ;;
    *) printf 'podman' ;;
  esac
}

add_ids() { # a range of IDs behind all others
  next="$(cat /etc/subuid /etc/subgid 2>/dev/null | awk -F: 'BEGIN { m = 100000 } $2 + $3 > m { m = $2 + $3 } END { printf "%d", m }')"
  user="$(id -un)"
  if have usermod; then as_root usermod --add-subuids "$next-$((next + 65535))" --add-subgids "$next-$((next + 65535))" "$user"
  else
    printf '%s\n' "$user:$next:65536" | as_root tee -a /etc/subuid && printf '%s\n' "$user:$next:65536" | as_root tee -a /etc/subgid
  fi && podman system migrate && return 0
  WHY="See https://github.com/containers/podman/blob/main/docs/tutorials/rootless_tutorial.md"
  return 1
}

try_podman() {
  podman info && return 0
  WHY="Podman does not work here yet. Its message is above."
  return 1
}

# write_compose_command makes ./compose: Compose for Chaski's folder, on Podman.
write_compose_command() {
  cat >"$DIR/compose" <<COMMAND
#!/bin/sh
# Written by Chaski's install.sh: Compose for this folder, on Podman. For example: ./compose ps
set -eu
cd $(quoted "$DIR")
COMMAND
  cat >>"$DIR/compose" <<'COMMAND'
socket="$(podman info --format '{{.Host.RemoteSocket.Path}}' 2>/dev/null)"
socket="${socket#unix://}"
scope=--user
if [ "$(id -u)" = 0 ]; then scope=--system; fi
answers() { podman --remote --url "unix://$socket" version >/dev/null 2>&1; }
if ! systemctl $scope start podman.socket >/dev/null 2>&1 || ! answers; then
  # No systemd: Podman listens for as long as it is needed, apart from where others expect it.
  socket="${socket%/*}/chaski.sock"
  mkdir -p "${socket%/*}"
fi
if ! answers; then
  apart=""
  if command -v setsid >/dev/null 2>&1; then apart=setsid; fi
  # From /, as it serves other folders too, and this one may be deleted meanwhile.
  # The redirections are for all of it, or whoever reads the output of this command would wait for the service to end.
  (cd / && exec nohup $apart podman system service --time 60 "unix://$socket") >/dev/null 2>&1 </dev/null 3>&- 4>&- 8>&- &
  tries=0
  until answers; do
    tries=$((tries + 1))
    if [ "$tries" -gt 20 ]; then echo "Podman does not answer on $socket" >&2; exit 1; fi
    sleep 0.5 2>/dev/null || sleep 1
  done
fi
unset DOCKER_CONTEXT
export DOCKER_HOST="unix://$socket"
exec ./runtime/docker-compose "$@"
COMMAND
  chmod 755 "$DIR/compose"
}

get_compose() {
  case "$ARCH" in amd64) asset=docker-compose-linux-x86_64 want=9040bd35b2cc0783ce6c5de491de7e52e24d4137dbfc5de8a524f718fc23556c ;;
    *) asset=docker-compose-linux-aarch64 want=d1148609319706a57b755ff0f61d604a63a8cf57adb24c17535baa766ff14b4f ;; esac
  mkdir -p "$DIR/runtime"
  if [ -f "$DIR/runtime/docker-compose" ] && [ "$(checksum "$DIR/runtime/docker-compose")" = "$want" ]; then return 0; fi
  from="${CHASKI_COMPOSE_URL:-https://github.com/docker/compose/releases/download/$COMPOSE_VERSION}"
  fetch "$from/$asset" "$TMP_DIR/docker-compose" || { WHY="Could not download $from/$asset"; return 1; }
  if [ "$(checksum "$TMP_DIR/docker-compose")" != "$want" ]; then WHY="The download does not match its checksum, so it was thrown away."; return 1; fi
  chmod 755 "$TMP_DIR/docker-compose" && mv -f "$TMP_DIR/docker-compose" "$DIR/runtime/docker-compose"
}

# set_up_compose comes once the folder is there.
set_up_compose() {
  [ "$ENGINE" = podman ] && uses_engine || return 0
  must "Download Compose" get_compose
  if [ -z "$(env_value "$SETTINGS" CHASKI_ENGINE)" ]; then set_env "$SETTINGS" CHASKI_ENGINE podman; fi
  write_compose_command
}

# start_at_boot does what Docker's service would: Podman has none. Without lingering, systemd stops everything at logout.
start_at_boot() {
  [ "$ENGINE" = podman ] || return 0
  BOOT_NOTE="After a restart of this machine, start the containers with: $(short "$DIR")/compose up -d"
  case "$DIR" in *[\"\'\%\\]*) return 0 ;; esac
  boot="$UNITS" scope=--user
  if [ "$(id -u)" = 0 ]; then
    boot=/etc/systemd/system scope=--system
    [ -d /run/systemd/system ] || return 0
  elif ! systemd_user; then return 0
  fi
  mkdir -p "$boot"
  cat >"$boot/$UNIT-containers.service" <<UNIT
[Unit]
Description=Containers of the Chaski in $DIR

[Service]
Type=oneshot
RemainAfterExit=yes
KillMode=process
WorkingDirectory=$DIR
ExecStart="$DIR/compose" up -d

[Install]
WantedBy=default.target
UNIT
  if systemctl $scope daemon-reload >/dev/null 2>&1 && systemctl $scope enable "$UNIT-containers.service" >/dev/null 2>&1; then BOOT_NOTE=""; fi
  if [ "$scope" = --user ]; then keep_running; fi
}

# keep_running lets the services of this user go on after logout.
LINGER_NOTE=""
keep_running() {
  me="$(id -un)"
  if [ "$(loginctl show-user "$me" --property Linger 2>/dev/null </dev/null)" = Linger=yes ]; then return 0; fi
  if loginctl enable-linger "$me" >/dev/null 2>&1 </dev/null; then return 0; fi
  if have sudo; then
    if [ "$ASKING" = yes ]; then say "  Chaski should keep running after you log out. That needs administrator rights once."; fi
    if as_root loginctl enable-linger "$me" 2>/dev/null; then return 0; fi
  fi
  LINGER_NOTE="Chaski stops when you log out. To keep it running: sudo loginctl enable-linger $me"
}

# --- Missing programs --------------------------------------------------------

as_root() {
  if [ "$(id -u)" = 0 ]; then "$@"; elif [ "$TTY" = yes ]; then sudo "$@"; else sudo -n "$@"; fi
}
can_be_root() { [ "$(id -u)" = 0 ] || have sudo; }

# unlock_root lets sudo ask for the password now, rather than in the middle of a step.
unlock_root() {
  [ "$(id -u)" != 0 ] || return 0
  have sudo || die "this needs root, and there is no sudo here. Run it as root, or install the programs yourself."
  if sudo -n true 2>/dev/null </dev/null; then return 0; fi
  [ "$TTY" = yes ] || die "this needs sudo without a password, or a terminal to ask for it on."
  say "  Administrator rights are needed for this step."
  sudo -v </dev/tty || die "sudo did not work."
}

find_package_manager() {
  MANAGER=""
  if [ "$OS" = darwin ]; then
    if have brew; then MANAGER=brew; fi
    return 0
  fi
  can_be_root || return 0
  for m in apt-get dnf yum pacman zypper apk; do
    if have "$m"; then MANAGER="$m"; return 0; fi
  done
}

package_command() { # what $MANAGER is called with
  case "$MANAGER" in
    apt-get) printf 'apt-get install -y' ;;
    dnf|yum) printf '%s install -y' "$MANAGER" ;;
    pacman) printf 'pacman -S --needed --noconfirm' ;;
    zypper) printf 'zypper --non-interactive install' ;;
    apk) printf 'apk add' ;;
    brew) printf 'brew install' ;;
  esac
}

install_packages() {
  # shellcheck disable=SC2046,SC2086 # lists of words
  case "$MANAGER" in
    brew) brew install "$@" ;;
    apt-get)
      as_root apt-get update || true # one broken source must not stop the rest
      as_root env DEBIAN_FRONTEND=noninteractive $(package_command) "$@" ;;
    *) as_root $(package_command) "$@" ;;
  esac && return 0
  WHY="You can also install these yourself in another terminal, then try again: $*"
  return 1
}

node_ready() {
  have node && node -e 'const [a, b] = process.versions.node.split(".").map(Number); process.exit(a > 22 || (a === 22 && b >= 19) ? 0 : 1)' >/dev/null 2>&1 </dev/null
}

# use_runtime puts the programs that Chaski has for itself first.
FIRST_PATH="$PATH"
use_runtime() {
  PATH="$FIRST_PATH"
  if [ "$MODE" = direct ] && [ -d "$DIR/runtime/bin" ]; then PATH="$DIR/runtime/bin:$PATH"; fi
  export PATH
}

uses_engine() {
  [ "$MODE" = container ] || [ "$DESKTOP" = yes ] || { [ "$STATE" != upgrade ] && [ -z "$DATABASE" ]; }
}

# look_for_missing sets PACKAGES and NEED_NODE for the plan, and FIXES, which says it in words.
look_for_missing() {
  PACKAGES="" NEED_NODE=no FIXES=""
  use_runtime
  if [ "$MODE" = direct ]; then
    for c in git bash tar gzip; do have "$c" || PACKAGES="$PACKAGES $c"; done
    have rg || PACKAGES="$PACKAGES ripgrep"
    if [ "$CHANNEL" = git ] && ! have go; then
      case "$MANAGER" in apt-get) PACKAGES="$PACKAGES golang-go" ;; dnf|yum) PACKAGES="$PACKAGES golang" ;; *) PACKAGES="$PACKAGES go" ;; esac
    fi
    # Pi's own build needs no Node.js, but glibc. Building Chaski itself does need Node.js.
    if [ -f /etc/alpine-release ]; then
      if ! have npm && { ! have pi || [ "$CHANNEL" = git ]; }; then PACKAGES="$PACKAGES nodejs npm"; fi
    elif [ "$CHANNEL" = git ] && ! { node_ready && have npm; }; then NEED_NODE=yes
    fi
  fi
  if uses_engine; then
    look_at_engine
    if [ "$ENGINE" = podman ] && [ "$READY" = missing ]; then PACKAGES="$PACKAGES $(podman_packages)"; fi
  fi
  PACKAGES="${PACKAGES# }"
  if [ -n "$PACKAGES" ]; then FIXES="$PACKAGES"; fi
  if uses_engine && ! engine_works; then
    case "$ENGINE $READY" in "podman ids"|"docker missing"|"docker compose"|"docker stopped") FIXES="${FIXES:+$FIXES, }$(engine_problem)" ;; esac
  fi
}

on_mac_ask_for_docker() {
  [ "$OS" = darwin ] || return 1
  if [ "$READY" = stopped ]; then open -a Docker 2>/dev/null || true; fi
  [ "$ASKING" = yes ] || die "$(engine_problem). Install and open Docker Desktop, then run this again."
  while ! engine_works; do
    say ""
    note "$(engine_problem). Get Docker Desktop from https://docs.docker.com/desktop/ and open it."
    ask "  Press Enter once it is running, or q to stop:" ""
    case "$REPLY" in q|Q) quit ;; esac
    look_at_engine
  done
}

start_docker() {
  if have systemctl && [ -d /run/systemd/system ]; then as_root systemctl enable --now docker
  elif have rc-service; then as_root rc-update add docker default || true; as_root rc-service docker start
  elif have service; then as_root service docker start
  else WHY="Start Docker in another terminal, then try again."; return 1
  fi || { WHY="Docker did not start. \"journalctl -u docker\" may say why."; return 1; }
  tries=0
  while [ "$tries" -lt 30 ]; do
    look_at_engine
    case "$READY" in ok|denied|compose) return 0 ;; esac
    sleep 1
    tries=$((tries + 1))
  done
  WHY="Docker was started but does not answer."
  return 1
}

prepare_engine() {
  uses_engine || return 0
  look_at_engine
  if [ "$ENGINE" = podman ]; then
    if [ "$READY" = ids ]; then
      unlock_root
      must "Give your user IDs for containers" add_ids
      look_at_engine
    fi
    [ "$READY" != old ] || die "$(engine_problem), and there is no newer one for this system. Use a newer release of it, or install Docker and set CHASKI_ENGINE=docker."
    engine_works || die "$(engine_problem). Install it, then run this script again."
    must "Check Podman" try_podman
    return 0
  fi
  if engine_works; then return 0; fi
  if on_mac_ask_for_docker; then return 0; fi
  if [ "$READY" = stopped ]; then
    unlock_root
    must "Start Docker" start_docker
  fi
  if [ "$READY" = denied ]; then
    unlock_root
    DOCKER_SUDO=yes
    look_at_engine
    if [ "$READY" = stopped ]; then must "Start Docker" start_docker; fi
  fi
  engine_works || die "$(engine_problem). See https://docs.docker.com/engine/install/ and run this script again."
}

# prepare makes everything available that the plan needs.
prepare() {
  if [ -n "$PACKAGES" ]; then
    while [ -z "$MANAGER" ]; do
      [ "$ASKING" = yes ] || die "Chaski needs these programs, and no package manager was found to install them: $PACKAGES"
      note "Please install these programs in another terminal: $PACKAGES"
      ask "  Press Enter when that is done, or q to stop:" ""
      case "$REPLY" in q|Q) quit ;; esac
      look_for_missing
      if [ -z "$PACKAGES" ]; then break; fi
    done
  fi
  if [ -n "$PACKAGES" ]; then
    if [ "$MANAGER" != brew ]; then unlock_root; fi
    # shellcheck disable=SC2086 # a list of words
    must "Install $PACKAGES" install_packages $PACKAGES
    look_for_missing
    [ -z "$PACKAGES" ] || die "still missing after the installation: $PACKAGES"
  fi
  prepare_engine
  if [ "$AUTO" = yes ] && [ "$MODE" = container ] && [ "$DOCKER_SUDO" = yes ]; then
    [ "$PLANNED" = yes ] || die "automatic patches need a user who may use Docker. Run: sudo usermod -aG docker $(id -un), log in again, then run this again."
    AUTO=no
    note "Automatic patches stay off, because your user may not use Docker without sudo."
  fi
}

# --- What is there already ---------------------------------------------------

# installed_mode FOLDER prints how Chaski is installed there, or nothing.
installed_mode() {
  if [ "$(env_value "$1/.env" CHASKI_MODE)" = container ]; then
    printf container
  elif [ -f "$1/data/config.yaml" ] || [ -f "$1/data/.env" ]; then
    printf direct
  fi
}

in_the_way() { # is FOLDER in use for something else?
  [ -e "$1" ] && [ ! -f "$1/.installing" ] && [ -z "$(installed_mode "$1")" ] && { [ ! -d "$1" ] || [ -n "$(ls -A "$1")" ]; }
}

absolute() {
  # shellcheck disable=SC2088 # typed by a person, or quoted in a variable
  case "$1" in /*) printf '%s' "$1" ;; '~') printf '%s' "$HOME" ;; '~/'*) printf '%s/%s' "$HOME" "${1#??}" ;; *) printf '%s/%s' "$PWD" "$1" ;; esac
}

containers_folder() { # where the containers of project $1 were set up from
  for e in podman docker; do
    if have "$e"; then
      "$e" ps -a --filter "label=com.docker.compose.project=$1" --format '{{.Label "com.docker.compose.project.working_dir"}}' </dev/null 2>/dev/null || true
    fi
  done | sort -u | sed -n 1p
}

# use_found asks before an installation is upgraded that is not where new ones go.
use_found() {
  [ "$ASKING" = yes ] || return 0
  ask "Press Enter to upgrade it, n for a new one elsewhere, or q to stop:" ""
  case "$REPLY" in q|Q) quit ;; n|N|no) ;; *) return 0 ;; esac
  if in_the_way "$DIR"; then DIR="$HOME/chaski-app"; fi
  return 1
}

# find_installation sets DIR and STATE: fresh, resume (an installation that was not finished), or upgrade.
find_installation() {
  if [ -n "${CHASKI_DIR:-}" ]; then
    DIR="$(absolute "$CHASKI_DIR")"
  else
    [ -n "${HOME:-}" ] || die "HOME is not set. Set CHASKI_DIR to the folder to install to."
    DIR="$HOME/chaski"
    if [ -z "$(installed_mode "$DIR")" ] && [ ! -f "$DIR/.installing" ]; then
      other="$(containers_folder "${CHASKI_PROJECT:-chaski-app}")"
      if [ -f "$HOME/chaski-app/.installing" ] || [ -n "$(installed_mode "$HOME/chaski-app")" ]; then
        DIR="$HOME/chaski-app"
      # Earlier versions were started with --home ./data from any folder.
      elif [ "${CHASKI_MODE:-}" != container ] && [ -f "$PWD/data/config.yaml" ]; then
        say "Found an installation in $PWD/data."
        if use_found; then DIR="$PWD"; fi
      elif [ "${CHASKI_MODE:-}" != direct ] && [ -n "$other" ] && [ "$(installed_mode "$other")" = container ]; then
        say "Found an installation in $other."
        if use_found; then DIR="$other"; fi
      elif in_the_way "$DIR" && [ "$ASKING" = yes ] && ! in_the_way "$HOME/chaski-app"; then
        DIR="$HOME/chaski-app" # ~/chaski is often a clone of the source
      fi
    fi
  fi
  STATE=fresh
  if [ -f "$DIR/.installing" ]; then STATE=resume
  elif [ -n "$(installed_mode "$DIR")" ]; then STATE=upgrade
  elif in_the_way "$DIR" && [ "$ASKING" = no ]; then
    die "$DIR exists and is not a Chaski installation. Set CHASKI_DIR to another folder."
  fi
}

# load_settings: an answer given ahead counts most, then what the installation has, then the default.
load_settings() {
  installed="$(installed_mode "$DIR")"
  MODE="${CHASKI_MODE:-}"
  case "$MODE" in ''|container|direct) ;; *) die "CHASKI_MODE must be container or direct, not \"$MODE\"" ;; esac
  if [ "$STATE" = upgrade ]; then
    [ -z "$MODE" ] || [ "$MODE" = "$installed" ] || die "$DIR already holds a $installed installation. Set CHASKI_DIR to another folder for a $MODE one."
    MODE="$installed"
  fi
  MODE_GIVEN="${MODE:-$installed}"
  MODE="${MODE_GIVEN:-container}"
  settings_file
  choose_engine

  PORT="" BIND="" TOKEN="" DATABASE=""
  if [ "$MODE" = container ]; then
    PORT="$(env_value "$SETTINGS" CHASKI_PORT)"
    BIND="$(env_value "$SETTINGS" CHASKI_BIND)"
  else
    listen="$(env_value "$SETTINGS" CHASKI_LISTEN_ADDR)"
    if [ -n "$listen" ]; then PORT="${listen##*:}" BIND="${listen%:*}"; fi
  fi
  if [ "$STATE" != upgrade ]; then
    TOKEN="$(env_value "$SETTINGS" AUTH_TOKEN)"
    if [ "$MODE" = direct ]; then
      DATABASE="${CHASKI_DATABASE_URL:-$(env_value "$SETTINGS" DATABASE_URL)}"
      # The one in Docker is set up again rather than taken for the user's own.
      if [ -z "${CHASKI_DATABASE_URL:-}" ] && [ -f "$DIR/docker-compose.yml" ]; then
        case "$DATABASE" in postgres://chaski:chaski@localhost:*) DATABASE="" ;; esac
      fi
      case "$DATABASE" in ''|postgres://*|postgresql://*) ;; *) die "the database address must start with postgres://" ;; esac
    fi
    PORT="${CHASKI_PORT:-$PORT}"
    if [ -n "${CHASKI_LAN:-}" ]; then
      if is_yes "$CHASKI_LAN" CHASKI_LAN; then BIND=0.0.0.0; else BIND=127.0.0.1; fi
    fi
  fi
  PORT="${PORT:-8085}"
  valid_port "$PORT" || die "CHASKI_PORT must be a port number, not \"$PORT\""
  if [ "$STATE" != upgrade ] && port_reserved "$PORT"; then die "port $PORT is reserved for root. Set CHASKI_PORT to one from 1024 on."; fi
  BIND="${BIND:-127.0.0.1}"

  case "$(env_value "$DIR/.env" COMPOSE_PROFILES)," in desktop,*|*,desktop,*) HAD_DESKTOP=yes ;; *) HAD_DESKTOP=no ;; esac
  DESKTOP="$HAD_DESKTOP"
  if [ "$DESKTOP" = no ] && is_yes "${CHASKI_DESKTOP:-}" CHASKI_DESKTOP; then DESKTOP=yes; fi

  case "${CHASKI_START:-}" in
    service) START=service ;;
    '') START=no; if [ "$ASKING" = yes ]; then START=yes; if service_possible; then START=service; fi; fi ;;
    *) START="$(yes_or_no "$CHASKI_START" CHASKI_START)" ;;
  esac
  load_updates
}

settings_file() {
  SETTINGS="$DIR/.env"
  if [ "$MODE" = direct ]; then SETTINGS="$DIR/data/.env"; fi
  UNIT="chaski-$(printf '%s' "$DIR" | cksum | cut -d ' ' -f1)"
  if [ "$(id -u)" = 0 ] && [ "$OS" = linux ] && [ -d /run/systemd/system ]; then
    UNITS=/etc/systemd/system
    SC_SCOPE=""
    SC_TARGET=multi-user.target
  else
    UNITS="${XDG_CONFIG_HOME:-${HOME:-$DIR}/.config}/systemd/user"
    SC_SCOPE=--user
    SC_TARGET=default.target
  fi
  LAUNCH_AGENTS="${HOME:-$DIR}/Library/LaunchAgents"
}

# --- Updates -----------------------------------------------------------------

systemd_user() { [ "$OS" = linux ] && have systemctl && systemctl --user show-environment >/dev/null 2>&1 </dev/null; }
systemd_system() { [ "$(id -u)" = 0 ] && [ "$OS" = linux ] && have systemctl && [ -d /run/systemd/system ]; }
systemd_ok() { systemd_system || systemd_user; }
has_launchd() { [ "$OS" = darwin ] && have launchctl; }
has_cron() { have crontab; }
patch_scheduler() {
  if systemd_ok; then printf systemd
  elif has_launchd; then printf launchd
  elif has_cron; then printf cron
  fi
}

service_possible() {
  case "$DIR:$PATH" in *[\"\'\%\\]*) return 1 ;; esac
  systemd_ok
}

auto_possible() { # WHY says why not
  WHY="automatic patches need an unpinned release, update checks, and a scheduler (systemd, launchd, or cron)"
  if [ "$CHECKS" = no ] || [ "$CHANNEL" != release ] || [ -n "$PIN" ] ||
     [ -n "${CHASKI_IMAGE:-}${CHASKI_DOWNLOAD_URL:-}" ] || [ -z "$(patch_scheduler)" ]; then return 1; fi
  case "$REPO" in
    */*/*|''|/*|*/|*[!a-zA-Z0-9._/-]*) WHY="automatic patches need a valid owner/repo in CHASKI_REPO"; return 1 ;;
    */*) ;;
    *) WHY="automatic patches need a valid owner/repo in CHASKI_REPO"; return 1 ;;
  esac
  WHY="automatic patches need curl and a SHA-256 tool (sha256sum, shasum, or sha256)"
  have curl && (have sha256sum || have shasum || have sha256) || return 1
  WHY="automatic patches need a folder and a PATH without quotes, % and backslashes"
  case "$DIR:$PATH" in *[\"\'\%\\]*) return 1 ;; esac
}

load_updates() {
  VERSION="${CHASKI_VERSION:-latest}"
  CHANNEL="${CHASKI_CHANNEL:-$(env_value "$SETTINGS" CHASKI_CHANNEL)}"
  CHANNEL="${CHANNEL:-release}"
  if [ "$VERSION" = main ]; then CHANNEL=git
  elif [ -n "${CHASKI_VERSION:-}" ] && [ -z "${CHASKI_CHANNEL:-}" ]; then CHANNEL=release
  fi
  PIN=""
  case "$CHANNEL" in
    release)
      if [ -z "${CHASKI_VERSION:-}" ]; then PIN="$(env_value "$SETTINGS" CHASKI_PIN)"
      elif [ "$VERSION" != latest ]; then PIN="$VERSION"; fi
      VERSION="${PIN:-latest}" ;;
    git)
      [ "$VERSION" = latest ] || [ "$VERSION" = main ] || die "A release pin requires CHASKI_CHANNEL=release."
      VERSION=main ;;
    *) die "CHASKI_CHANNEL must be release or git, not \"$CHANNEL\"" ;;
  esac
  case "$PIN" in *[!a-zA-Z0-9._-]*) die "Invalid CHASKI_VERSION." ;; esac
  CHECKS="${CHASKI_UPDATE_CHECKS:-$(env_value "$SETTINGS" CHASKI_UPDATE_CHECKS)}"
  CHECKS="$(yes_or_no "${CHECKS:-yes}" CHASKI_UPDATE_CHECKS)"
  AUTO="$(yes_or_no "${CHASKI_AUTO_PATCH:-$(env_value "$SETTINGS" CHASKI_AUTO_PATCH)}" CHASKI_AUTO_PATCH)"
  AUTO_GIVEN="${CHASKI_AUTO_PATCH:+yes}"
  IN_APP=no
  if [ "$MODE" = direct ] && [ -z "$AUTO_GIVEN" ] && [ "$(env_value "$SETTINGS" CHASKI_HOST_UPDATER)" = no ]; then
    IN_APP=yes # Settings in Chaski decides, and Chaski installs the patches itself
  elif [ "$AUTO" = yes ] && ! auto_possible; then
    if is_yes "${CHASKI_AUTO_PATCH:-}" CHASKI_AUTO_PATCH; then die "$WHY."; fi
    AUTO=no # the pin, the channel, or the machine has changed since
  fi
}

updates_in_words() {
  if [ -n "$PIN" ]; then printf 'stay on %s' "$PIN"
  elif [ "$CHANNEL" = git ]; then printf 'newest development build'
  elif [ "$AUTO" = yes ]; then printf 'stable releases, patches install themselves at night'
  else printf 'stable releases'
  fi
  if [ "$CHECKS" = no ]; then printf ', no checks for new ones'; elif [ "$AUTO" = no ]; then printf ', tell me about new ones'; fi
}

save_updates() {
  [ -f "$SETTINGS" ] || (umask 077; : >"$SETTINGS")
  set_env "$SETTINGS" CHASKI_CHANNEL "$CHANNEL"
  set_env "$SETTINGS" CHASKI_PIN "$PIN"
  set_env "$SETTINGS" CHASKI_UPDATE_CHECKS "$CHECKS"
  set_env "$SETTINGS" CHASKI_AUTO_PATCH "$AUTO"
  set_env "$SETTINGS" CHASKI_HOST_UPDATER "$UPDATER"
  if [ "$MODE" = container ] && grep -q '^CHASKI_PATCH_IMAGE=' "$SETTINGS"; then
    set_env "$SETTINGS" CHASKI_PATCH_IMAGE ""
  fi
}

# choose_updater sets UPDATER: whether a timer here installs the patches. A container cannot replace itself, so it always
# gets one where that is possible. The timer does nothing until automatic patches are on, here or in Chaski's settings.
choose_updater() {
  UPDATER="$AUTO"
  if [ "$IN_APP" = yes ]; then UPDATER=no; fi
  if [ "$MODE" = container ] && [ "$DOCKER_SUDO" != yes ] && auto_possible; then UPDATER=yes; fi
}

# hold_patches keeps the nightly update from running at the same time.
hold_patches() {
  plist="$LAUNCH_AGENTS/io.chaski.$UNIT.patch.plist"
  has_patcher=no
  if [ -f "$UNITS/$UNIT-patch.timer" ] || [ -f "$plist" ]; then
    has_patcher=yes
  elif has_cron && crontab -l 2>/dev/null | grep -q "# chaski-patch:$UNIT\$"; then
    has_patcher=yes
  fi
  [ "$has_patcher" = yes ] || return 0
  if have flock; then
    exec 8>"$DIR/.patch.lock"
    flock -n 8 || die "A patch is being installed right now. Run this script again in a few minutes."
  else
    mkdir "$DIR/.patch.lock.d" 2>/dev/null || die "A patch is being installed right now. Run this script again in a few minutes."
    PATCH_LOCK_DIR="$DIR/.patch.lock.d"
  fi
  if [ "$UPDATER" = no ]; then
    if [ -f "$UNITS/$UNIT-patch.timer" ]; then
      systemctl $SC_SCOPE disable --now "$UNIT-patch.timer" >/dev/null 2>&1 || true
    fi
    if [ -f "$plist" ]; then
      if has_launchd; then
        launchctl bootout "gui/$(id -u)" "$plist" >/dev/null 2>&1 || launchctl unload "$plist" >/dev/null 2>&1 || true
      fi
      rm -f "$plist"
    fi
    if has_cron && crontab -l 2>/dev/null | grep -q "# chaski-patch:$UNIT\$"; then
      filtered="$(crontab -l 2>/dev/null | grep -v "# chaski-patch:$UNIT\$" || true)"
      if [ -n "$filtered" ]; then printf '%s\n' "$filtered" | crontab - >/dev/null 2>&1 || true
      else crontab -r >/dev/null 2>&1 || true
      fi
    fi
  fi
}

# --- The plan ----------------------------------------------------------------

row() { printf '   %s%s%s  %-12s %s\n' "$BOLD" "$1" "$OFF" "$2" "$3"; }

show_plan() {
  say ""
  if [ "$STATE" = resume ]; then say "${BOLD}Continue installing Chaski$OFF"; else say "${BOLD}Install Chaski$OFF"; fi
  say ""
  if [ "$MODE" = container ]; then row 1 "Runs" "in a container"; else row 1 "Runs" "directly on this machine"; fi
  row 2 "Folder" "$(short "$DIR")"
  row 3 "Port" "$PORT${PORT_NOTE:+  $DIM($PORT_NOTE)$OFF}"
  if [ "$BIND" = 127.0.0.1 ]; then row 4 "Open from" "this machine only"; else row 4 "Open from" "any machine on your network, without encryption"; fi
  if [ "$DESKTOP" = yes ]; then row 5 "Desktop" "yes, about 400 MB"; else row 5 "Desktop" "no  $DIM(a Linux desktop the agent can use while you watch)$OFF"; fi
  row 6 "Updates" "$(updates_in_words)"
  if [ "$MODE" = direct ]; then
    if [ -n "$DATABASE" ]; then row 7 "Database" "$(printf '%s' "$DATABASE" | sed 's|\(://[^:/@]*\):[^@]*@|\1:***@|')"; else row 7 "Database" "PostgreSQL in a container"; fi
    case "$START" in
      service) row 8 "Start" "in the background, also after a restart" ;;
      yes) row 8 "Start" "in this terminal, until Ctrl+C" ;;
      no) row 8 "Start" "not now" ;;
    esac
  fi
  say ""
  if [ -n "$PACKAGES" ]; then
    if [ -n "$MANAGER" ]; then
      if [ "$MANAGER" = brew ] || [ "$(id -u)" = 0 ]; then with=""; else with="sudo "; fi
      note "Will install first: $with$(package_command) $PACKAGES"
    else note "Missing here: $PACKAGES"; fi
  fi
  if uses_engine; then
    case "$READY" in
      ids) note "Will give your user a range of user IDs for containers, with sudo." ;;
      old) note "Podman here is too old for Chaski, which needs 4.0." ;;
      denied) note "Will use sudo for Docker, because your user may not use it." ;;
      stopped) note "Docker is not running. Will start it." ;;
      missing) if [ "$ENGINE" = docker ]; then note "Docker is missing. Please install it first."; fi ;;
      compose) note "Docker has no Compose plugin. Please install it first." ;;
    esac
  fi
  if [ "$NEED_NODE" = yes ]; then note "Building Chaski needs Node.js 22.19 or newer. Will put a copy in Chaski's folder."; fi
  if [ "$MODE" = direct ]; then
    note "The agent runs commands with your rights here. Approval rules catch mistakes, but"
    say  "    they are not a sandbox. Do this only inside a virtual machine."
  fi
  if [ -n "${SSH_CONNECTION:-}" ] && [ "$BIND" = 127.0.0.1 ]; then
    note "You are connected over SSH. Choose 4 to open Chaski from your own computer."
  fi
  say ""
}

pick_port() { # moves an occupied port on, and says so
  PORT_NOTE=""
  if port_busy "$PORT"; then
    busy="$PORT"
    PORT="$(free_port $((busy < 65000 ? busy + 1 : 8085)))"
    PORT_NOTE="$busy is in use"
  fi
}

change() {
  case "$1" in
    1) if [ "$MODE" = container ]; then MODE=direct; else MODE=container; fi
       MODE_GIVEN="$MODE"
       settings_file
       if [ "$AUTO" = yes ] && ! auto_possible; then AUTO=no; fi ;;
    2) ask "Folder:" "$(short "$DIR")"
       new="$(absolute "$REPLY")"
       if [ "$new" = "$DIR" ]; then return 0; fi
       if [ -n "$(installed_mode "$new")" ] || [ -f "$new/.installing" ]; then
         warn "Chaski is already there. To upgrade it, stop here and run this with CHASKI_DIR=$new"
       elif in_the_way "$new"; then warn "$new is in use for something else."
       else
         if [ "$STATE" = resume ]; then STATE=fresh TOKEN=""; fi
         DIR="$new"
         settings_file
       fi ;;
    3) ask "Port:" "$PORT"
       if valid_port "$REPLY" && port_reserved "$REPLY"; then warn "Ports below 1024 are reserved for root."
       elif valid_port "$REPLY"; then PORT="$REPLY"; pick_port; else warn "Please enter a number from 1 to 65535."; fi ;;
    4) if [ "$BIND" = 127.0.0.1 ]; then BIND=0.0.0.0; else BIND=127.0.0.1; fi ;;
    5) if [ "$DESKTOP" = yes ]; then DESKTOP=no; else DESKTOP=yes; fi ;;
    6) change_updates ;;
    7) ask "Address, as in postgres://user:password@localhost:5432/chaski (empty: run one in a container):" ""
       case "$REPLY" in ''|postgres://*|postgresql://*) DATABASE="$REPLY" ;; *) warn "The address must start with postgres://" ;; esac ;;
    8) case "$START" in
         service) START=yes ;;
         yes) START=no ;;
         no) START=yes; if service_possible; then START=service; fi ;;
       esac ;;
  esac
}

change_updates() {
  say ""
  say "   1  Stable releases, and tell me about new ones"
  say "   2  Stable releases, and never check for new ones"
  say "   3  Newest development build"
  old="$PIN" PIN="" CHANNEL=release CHECKS=yes
  if auto_possible; then patches=yes; say "   4  Stable releases, and install patches at night by itself"; else patches=no; fi
  ask "Updates:" 1
  AUTO=no VERSION=latest AUTO_GIVEN=yes IN_APP=no
  case "$REPLY$patches" in
    1*) ;;
    2*) CHECKS=no ;;
    3*) CHANNEL=git VERSION=main ;;
    4yes) AUTO=yes ;;
    *) PIN="$old" VERSION="${old:-latest}"; warn "Please choose one of the numbers." ;;
  esac
}

# make_plan shows everything on one screen, where Enter is enough.
make_plan() {
  PLANNED=yes
  if [ "$STATE" = resume ]; then stop_unfinished; fi
  pick_port
  while :; do
    look_for_missing
    show_plan >/dev/tty
    if [ "$MODE" = direct ]; then last=8; else last=6; fi
    ask "Press Enter to install, 1-$last to change something, or q to stop:" ""
    case "$REPLY" in
      '')
        if in_the_way "$DIR"; then warn "$DIR is in use for something else. Choose 2 for another folder."; continue; fi
        if port_busy "$PORT"; then pick_port; warn "The port has just been taken. Please look again."; continue; fi
        return 0 ;;
      q|Q|quit) quit ;;
      [1-6]) change "$REPLY" ;;
      [78]) if [ "$MODE" = direct ]; then change "$REPLY"; fi ;;
      *) warn "Please press Enter, or type a number from 1 to $last." ;;
    esac
  done
}

# check_plan stands in for the plan where nobody is asked. Nothing has changed yet.
check_plan() {
  if [ "$STATE" = resume ]; then stop_unfinished; fi
  if [ "$STATE" != upgrade ] && port_busy "$PORT"; then
    die "port $PORT is in use. Set CHASKI_PORT to a free one, such as $(free_port $((PORT < 65000 ? PORT + 1 : 8085)))."
  fi
  look_for_missing
  [ "$YES" = no ] || return 0
  if uses_engine && ! engine_works; then
    [ "$READY" != old ] || prepare_engine # says what to do
    hint="Run this in a terminal, or with --yes, to have that fixed."
    if [ -z "$MODE_GIVEN" ]; then
      die "$(engine_problem). $hint Or set CHASKI_MODE=direct to install on this machine itself; the agent can then run commands on it."
    elif [ "$MODE" = direct ] && [ "$DESKTOP" = no ]; then
      die "Chaski needs PostgreSQL, and $(engine_problem). $hint Or set CHASKI_DATABASE_URL, as in postgres://user:password@localhost:5432/chaski"
    fi
    die "$(engine_problem). $hint"
  fi
  if [ -n "$PACKAGES" ]; then
    die "Chaski needs these programs, which are missing here: $PACKAGES
Run this in a terminal, or with --yes, to have them installed${MANAGER:+ (with $(package_command))}. Nothing was changed."
  fi
}

# stop_unfinished frees the ports that an unfinished installation holds. Its data stays.
stop_unfinished() {
  if [ -f "$DIR/docker-compose.yml" ] && engine_works && { [ "$ENGINE" = docker ] || [ -x "$DIR/compose" ]; }; then compose down >/dev/null 2>&1 || true; fi # volumes stay
  if [ -f "$UNITS/$UNIT.service" ]; then systemctl $SC_SCOPE stop "$UNIT.service" >/dev/null 2>&1 || true; fi
}

# save_plan is the first change to the folder. From here on, another run continues.
save_plan() {
  mkdir -p "$DIR" 2>/dev/null || die "cannot create $DIR. Set CHASKI_DIR to a folder you can write to."
  : >"$DIR/.installing" || die "cannot write to $DIR. Set CHASKI_DIR to a folder you can write to."
  TOKEN="${TOKEN:-$(new_secret)}"
  if [ "$MODE" = container ]; then
    rm -f "$DIR/data/.env" # of an unfinished direct installation
    if [ ! -f "$SETTINGS" ] || [ "$(env_value "$SETTINGS" CHASKI_MODE)" != container ]; then
      rm -f "$SETTINGS"
      (umask 077; cat >"$SETTINGS" <<ENV
# Settings of this Chaski installation. After a change, run in this folder: $COMPOSE_SAY up -d
CHASKI_MODE=container
# Asked for when you open Chaski in a browser.
AUTH_TOKEN=
# 127.0.0.1 is this machine only; 0.0.0.0 lets other machines connect.
CHASKI_BIND=
CHASKI_PORT=
ENV
      )
    fi
    set_env "$SETTINGS" CHASKI_BIND "$BIND"
    set_env "$SETTINGS" CHASKI_PORT "$PORT"
  else
    if [ "$(env_value "$DIR/.env" CHASKI_MODE)" = container ]; then rm -f "$DIR/.env"; fi
    mkdir -p "$DIR/data"
    if [ ! -f "$SETTINGS" ]; then
      (umask 077; cat >"$SETTINGS" <<ENV
# Settings of this Chaski installation. Restart Chaski after a change.
DATABASE_URL=
# Asked for when you open Chaski in a browser.
AUTH_TOKEN=
# 127.0.0.1 is this machine only; 0.0.0.0 lets other machines connect.
CHASKI_LISTEN_ADDR=

# Optional: Discord bridge, web search, and web reading.
DISCORD_BOT_TOKEN=
DISCORD_CHANNEL_ID=
SEARXNG_URL=
FIRECRAWL_URL=
FIRECRAWL_API_KEY=
ENV
      )
    fi
    set_env "$SETTINGS" DATABASE_URL "$DATABASE"
    set_env "$SETTINGS" CHASKI_LISTEN_ADDR "$BIND:$PORT"
  fi
  set_env "$SETTINGS" AUTH_TOKEN "$TOKEN"
  set_env "$SETTINGS" CHASKI_ENGINE "$ENGINE"
  if [ "$STATE" = resume ] && [ "$DESKTOP" = no ] && [ "$HAD_DESKTOP" = yes ]; then set_env "$DIR/.env" COMPOSE_PROFILES ""; fi
}

# --- The desktop -------------------------------------------------------------

desktop_image() {
  desktop_tag="${VERSION#v}"
  if [ "$CHANNEL" = git ]; then desktop_tag=latest; fi
  DESKTOP_IMAGE="${CHASKI_DESKTOP_IMAGE:-ghcr.io/$REPO-desktop:$desktop_tag}"
}

adding_desktop() { [ "$DESKTOP" = yes ] && [ "$HAD_DESKTOP" = no ]; }

# save_desktop URL: Compose reads .env, Chaski reads SETTINGS. They are the same file in a container installation.
save_desktop() {
  view="$(free_port 6080)"
  address="$(web_address "$BIND" "$view")"
  profiles="$(env_value "$DIR/.env" COMPOSE_PROFILES)"
  if [ ! -f "$DIR/.env" ]; then (umask 077; echo "# Settings of the desktop. What Chaski needs of them is in $SETTINGS." >"$DIR/.env"); fi
  secret="$(new_secret)"
  set_env "$DIR/.env" COMPOSE_PROFILES "${profiles:+$profiles,}desktop"
  set_env "$DIR/.env" DESKTOP_BIND "$BIND"
  set_env "$DIR/.env" DESKTOP_VIEW_PORT "$view"
  set_env "$DIR/.env" DESKTOP_TOKEN "$secret"
  set_env "$SETTINGS" DESKTOP_TOKEN "$secret"
  set_env "$SETTINGS" DESKTOP_URL "$1"
  set_env "$SETTINGS" DESKTOP_VIEW_URL "ws://${address#http://}"
}

# start_desktop downloads and starts the desktop while Chaski is already in use, and goes on when this script ends.
# PLUGIN says whether its plugin could be installed.
start_desktop() {
  [ "$DESKTOP" = yes ] || return 0
  apart=""
  if have setsid; then apart=setsid; fi # or Ctrl+C in this terminal would stop the download
  if [ "$DOCKER_SUDO" = yes ]; then apart="sudo $apart"; fi
  # shellcheck disable=SC2016,SC2086 # for the inner shell to expand; no word at all when empty
  (cd "$DIR" && nohup $apart sh -c '
    compose() { if [ "$2" = podman ]; then shift 2; ./compose "$@"; else shift 2; docker compose "$@"; fi; }
    up_args=""
    if [ "$2" = docker ]; then up_args="--pull never"; fi
    delay=10
    max_tries=12
    try=1
    while [ "$try" -le "$max_tries" ]; do
      if "$2" image inspect "$1" >/dev/null 2>&1 || compose - "$2" pull --quiet desktop; then
        # shellcheck disable=SC2086 # empty for podman, two words for docker
        if compose - "$2" up -d --no-deps $up_args desktop; then echo "The desktop is running."; exit; fi
      fi
      if [ "$try" -eq "$max_tries" ]; then break; fi
      sleep "$delay"
      delay=$((delay * 2))
      if [ "$delay" -gt 60 ]; then delay=60; fi
      try=$((try + 1))
    done
    echo "The desktop could not be started. Try again with: $3 up -d desktop"' sh "$DESKTOP_IMAGE" "$ENGINE" "$COMPOSE_SAY" </dev/null >desktop.log 2>&1 3>&- 4>&- 8>&- &)
  say ""
  say "The desktop is downloaded in the background. See how it goes in $DIR/desktop.log"
  if [ "$HAD_DESKTOP" = yes ] && [ "$STATE" = upgrade ]; then return 0; fi
  if [ "$PLUGIN" = no ]; then say "Install the Desktop plugin on Chaski's Tools page."; fi
  say "To turn it on, approve the Desktop plugin's addresses on Chaski's Tools page."
}

postgres_health() {
  [ "$ENGINE" = docker ] || return 0
  cat <<YAML
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U chaski -d chaski"]
      interval: 3s
      timeout: 3s
      retries: 20
YAML
}

# desktop_service prints the service for docker-compose.yml. The caller adds ports, volumes, and networks.
desktop_service() {
  cat <<YAML

  # A desktop for the agent. It is on while COMPOSE_PROFILES in .env contains desktop.
  desktop:
    image: $DESKTOP_IMAGE
    profiles: [desktop]
    restart: unless-stopped
    hostname: desktop
    shm_size: 1gb
    environment:
      DESKTOP_TOKEN: \${DESKTOP_TOKEN:-}
      DESKTOP_SIZE: \${DESKTOP_SIZE:-1280x800}
YAML
}

# --- Container ---------------------------------------------------------------

container_compose_file() {
  after=service_healthy
  wait_first=""
  if [ "$ENGINE" = podman ]; then # its health checks need systemd, and it restarts what fails without a pause
    after=service_started
    wait_first="
    entrypoint: [tini, -g, --, sh, -c, 'trap exit TERM; sleep 1; until nc -z postgres 5432; do sleep 1; done; exec /usr/local/bin/chaski-entrypoint.sh chaski --home /data']
    command: []"
  fi
  cat <<YAML
$MARK
# Settings are in .env next to it. After a change there: $COMPOSE_SAY up -d
name: $PROJECT
services:
  chaski:
    image: \${CHASKI_PATCH_IMAGE:-$IMAGE}$wait_first
    restart: unless-stopped
    depends_on:
      postgres:
        condition: $after
    environment:
      CHASKI_CHANNEL: "\${CHASKI_CHANNEL:-release}"
      CHASKI_UPDATE_CHECKS: "\${CHASKI_UPDATE_CHECKS:-yes}"
      CHASKI_PIN: "\${CHASKI_PIN:-}"
      CHASKI_AUTO_PATCH: "\${CHASKI_AUTO_PATCH:-no}"
      CHASKI_HOST_UPDATER: "\${CHASKI_HOST_UPDATER:-no}"
      DATABASE_URL: postgres://chaski:chaski@postgres:5432/chaski?sslmode=disable
      AUTH_TOKEN: \${AUTH_TOKEN:?is missing from .env}
      LITELLM_BASE_URL: \${LITELLM_BASE_URL:-}
      LITELLM_MODEL: \${LITELLM_MODEL:-}
      LITELLM_API_KEY: \${LITELLM_API_KEY:-}
      DESKTOP_URL: \${DESKTOP_URL:-}
      DESKTOP_VIEW_URL: \${DESKTOP_VIEW_URL:-}
      DESKTOP_TOKEN: \${DESKTOP_TOKEN:-}
    ports:
      - "\${CHASKI_BIND:-127.0.0.1}:\${CHASKI_PORT:-8085}:8085"
    volumes:
      - data:/data
      - projects:/projects
    networks: [default, desktop]

  # Reachable only for Chaski.
  postgres:
    image: $POSTGRES_IMAGE
    restart: unless-stopped
    environment:
      POSTGRES_USER: chaski
      POSTGRES_PASSWORD: chaski
      POSTGRES_DB: chaski
    volumes:
      - pgdata:/var/lib/postgresql/data
YAML
  postgres_health
  cat <<YAML

YAML
  desktop_service
  cat <<YAML
    ports:
      - "\${DESKTOP_BIND:-127.0.0.1}:\${DESKTOP_VIEW_PORT:-6080}:6080"
    volumes:
      - projects:/projects
      - desktop_home:/home/user
    networks: [desktop] # not the one of PostgreSQL

networks:
  desktop:

volumes:
  data:
  pgdata:
  projects:
  desktop_home:
YAML
}

# choose_project sets PROJECT, which names the containers and volumes.
choose_project() {
  PROJECT=""
  if [ -f "$DIR/docker-compose.yml" ]; then PROJECT="$(sed -n 's/^name: *//p' "$DIR/docker-compose.yml" | sed -n 1p)"; fi
  if [ -z "$PROJECT" ]; then
    PROJECT="${CHASKI_PROJECT:-chaski-app}"
    other="$(containers_folder "$PROJECT")"
    if [ -n "$other" ] && [ "$other" != "$DIR" ] && [ -f "$other/docker-compose.yml" ]; then
      die "Chaski's containers already exist, set up from $other. Set CHASKI_DIR=$other to upgrade them, or CHASKI_PROJECT to another name for a second installation."
    fi
    # Without its folder, an earlier installation is only known by its volumes. They are never deleted here.
    if dk volume inspect "${PROJECT}_pgdata" </dev/null >/dev/null 2>&1; then
      note "Data of an earlier installation was found and is used again (volumes ${PROJECT}_data and ${PROJECT}_pgdata)."
    fi
  fi
}

# Podman wants the full name; Docker installations keep the one they have.
postgres_image() {
  POSTGRES_IMAGE=postgres:17-alpine
  if [ "$ENGINE" = podman ]; then POSTGRES_IMAGE="docker.io/library/$POSTGRES_IMAGE"; fi
}

# write_compose_file GENERATOR keeps a copy of a file that was changed by hand.
write_compose_file() {
  postgres_image
  file="$DIR/docker-compose.yml"
  "$1" >"$file.new"
  if [ -f "$file" ] && [ "$(cat "$file")" != "$(cat "$file.new")" ]; then
    cp "$file" "$file.bak"
    if [ "$STATE" = upgrade ]; then note "The previous docker-compose.yml is kept as docker-compose.yml.bak."; fi
  fi
  mv "$file.new" "$file"
}

pull_images() {
  # The desktop comes later, so that nobody waits for it.
  services="$(compose config --services | grep -vx desktop)" || { WHY="Compose cannot read $DIR/docker-compose.yml."; return 1; }
  quiet=--quiet
  if [ "$SHOW" = yes ]; then quiet=""; fi
  # shellcheck disable=SC2086 # several words, or none
  if compose pull $quiet $services; then return 0; fi
  if dk image inspect "$IMAGE" </dev/null >/dev/null 2>&1; then
    warn "Could not download everything; using the images that are here."
    return 0
  fi
  WHY="Could not download $IMAGE. Is this machine online?"
  return 1
}

start_containers() {
  # shellcheck disable=SC2086 # several words
  compose up -d --quiet-pull $services && return 0
  if [ "$ENGINE" = podman ]; then
    stale="$(podman ps -a --filter "label=com.docker.compose.project=$PROJECT" --format '{{.ID}} {{.Names}}' 2>/dev/null | awk '$2 ~ /^[0-9a-f]+_/ {print $1}' | tr '\n' ' ')"
    if [ -n "${stale:-}" ]; then
      WHY="$ENGINE_NAME failed while replacing containers (leftover: $stale). Remove them with 'podman rm -f $stale' and re-run '$COMPOSE_SAY up -d'. If host ports still refuse connections, clear stale rules in 'nft list table inet netavark'."
      return 1
    fi
  fi
  WHY="$ENGINE_NAME could not start Chaski. Settings such as the port are in $SETTINGS"
  return 1
}

install_container() {
  IMAGE="${CHASKI_IMAGE:-ghcr.io/$REPO:${VERSION#v}}"
  if adding_desktop; then save_desktop http://desktop:9000; fi
  if [ "$UPDATER" = yes ] && [ "$AUTO" = no ]; then write_patcher; fi # first, as it may turn out not to work here
  save_updates
  write_compose_file container_compose_file
  if [ "$FANCY" = yes ] && [ -t 2 ]; then SHOW=yes; fi # Compose shows its progress on a terminal
  must "Download Chaski and PostgreSQL (about 500 MB the first time)" pull_images
  SHOW=no
  must "Start Chaski" start_containers
  must "Wait until Chaski answers" wait_for_chaski compose logs --no-color --tail 30 chaski
  start_at_boot
  # A choice made for this run replaces the one made in Chaski's settings.
  if [ -n "$AUTO_GIVEN" ]; then compose exec -T --user chaski chaski sed -i '/^CHASKI_AUTO_PATCH=/d' /data/.env </dev/null >/dev/null 2>&1 || true; fi
  if [ "$AUTO" = yes ]; then write_patcher; fi
  PLUGIN=no
  if adding_desktop && compose exec -T --user chaski chaski chaski plugin install -home /data desktop >/dev/null 2>&1; then PLUGIN=yes; fi
  rm -f "$DIR/.installing"
  finish "Chaski is running."
  if [ "$ENGINE" = podman ]; then
    say "Stop it with:   $(short "$DIR")/compose stop"
    say "Start it with:  $(short "$DIR")/compose up -d"
  else
    say "Stop it with:   cd $(short "$DIR") && ${DOCKER_SAY}docker compose stop"
    say "Start it with:  cd $(short "$DIR") && ${DOCKER_SAY}docker compose up -d"
  fi
  start_desktop
}

# finish HEADLINE says where to go on.
finish() {
  address="$(web_address "$BIND" "$PORT")"
  DOCKER_SAY=""
  if [ "$DOCKER_SUDO" = yes ]; then DOCKER_SAY="sudo "; fi
  say ""
  say "$BOLD$1$OFF"
  say ""
  if [ -n "$TOKEN" ]; then
    say "  Open:           $BOLD$address$OFF"
    say "  Sign-in token:  $BOLD$TOKEN$OFF"
    say ""
    say "The page helps you choose a model. The token is also saved in $(short "$SETTINGS")."
  else
    say "  Open:  $BOLD$address$OFF"
    say ""
    if [ -n "$(env_value "$SETTINGS" AUTH_TOKEN)" ]; then say "The sign-in token is AUTH_TOKEN in $(short "$SETTINGS")."; fi
  fi
  if [ "$BIND" = 0.0.0.0 ]; then
    say "Other machines can connect, without encryption. Use this only on a network you trust."
  elif [ -n "${SSH_CONNECTION:-}" ]; then
    say "To open it from your own computer, run there: ssh -L $PORT:localhost:$PORT $(id -un)@$(machine_address)"
  fi
  if [ -n "$LINGER_NOTE" ]; then say "$LINGER_NOTE"; fi
  if [ -n "${BOOT_NOTE:-}" ]; then say "$BOOT_NOTE"; fi
  if [ "$DOCKER_SUDO" = yes ]; then
    say "To use Docker without sudo: sudo usermod -aG docker $(id -un), then log in again. That user is then as powerful as root."
  fi
}

# --- Directly on this machine ------------------------------------------------

# install_node is for building Chaski. Distributions often have an old one, and this needs no root.
install_node() {
  node_arch="$ARCH"
  if [ "$node_arch" = amd64 ]; then node_arch=x64; fi
  from="https://nodejs.org/dist/latest-v24.x"
  fetch "$from/SHASUMS256.txt" "$TMP_DIR/node-sums" || { WHY="Could not download $from/SHASUMS256.txt"; return 1; }
  archive="$(awk -v end="-$OS-$node_arch.tar.gz" 'index($2, "node-v") == 1 && substr($2, length($2) - length(end) + 1) == end { print $2; exit }' "$TMP_DIR/node-sums")"
  [ -n "$archive" ] || { WHY="There is no Node.js for $OS on $ARCH at $from"; return 1; }
  fetch_checked "$from" "$archive" SHASUMS256.txt "$TMP_DIR/node.tar.gz" || return 1
  mkdir -p "$DIR/runtime" && tar -xzf "$TMP_DIR/node.tar.gz" -C "$DIR/runtime" --strip-components 1 || return 1
  use_runtime
  if node_ready; then return 0; fi
  WHY="The downloaded Node.js does not run here. Install Node.js 22.19 or newer yourself, then try again."
  return 1
}

# Pi's own build brings everything it needs. It has none for musl, so Alpine gets the package from npm.
PI_VERSION=1.12.0
install_pi() {
  if [ -f /etc/alpine-release ]; then
    npm install -g --no-fund --no-audit --prefix "$DIR/runtime" "@earendil-works/pi-coding-agent@$PI_VERSION" || { WHY="Pi could not be installed. Chaski does not start without it."; return 1; }
  else
    pi_arch="$ARCH"
    if [ "$pi_arch" = amd64 ]; then pi_arch=x64; fi
    fetch_checked "${CHASKI_PI_URL:-https://github.com/earendil-works/pi/releases/download/v$PI_VERSION}" "pi-$OS-$pi_arch.tar.gz" SHA256SUMS "$TMP_DIR/pi.tar.gz" || return 1
    mkdir -p "$DIR/runtime/bin" "$TMP_DIR/pi" && tar -xzf "$TMP_DIR/pi.tar.gz" -C "$TMP_DIR/pi" || return 1
    rm -rf "$DIR/runtime/pi"
    mv "$TMP_DIR/pi/pi" "$DIR/runtime/pi" && ln -sf ../pi/pi "$DIR/runtime/bin/pi" || return 1
  fi
  use_runtime
  if pi --version </dev/null; then return 0; fi
  WHY="Pi does not run here. Chaski does not start without it."
  return 1
}

pi_ready() { # a copy of Chaski's own follows PI_VERSION; one of the user's is left alone
  have pi && { [ ! -e "$DIR/runtime/bin/pi" ] || [ "$(pi --version 2>/dev/null </dev/null)" = "$PI_VERSION" ]; }
}

download_binary() {
  if [ "$VERSION" = latest ]; then base="https://github.com/$REPO/releases/latest/download"; else base="https://github.com/$REPO/releases/download/$VERSION"; fi
  fetch_checked "${CHASKI_DOWNLOAD_URL:-$base}" "chaski-$OS-$ARCH" SHA256SUMS "$TMP_DIR/chaski" && chmod 755 "$TMP_DIR/chaski"
}

build_binary() {
  rm -rf "$TMP_DIR/source"
  git clone --depth 1 --branch main "https://github.com/$REPO.git" "$TMP_DIR/source" &&
    (cd "$TMP_DIR/source/web" && npm ci && npm run build) &&
    (cd "$TMP_DIR/source" && go build -trimpath -ldflags "-X main.version=$(git rev-parse HEAD)" -o "$TMP_DIR/chaski" ./cmd/chaski) && return 0
  WHY="The build failed. It needs Go 1.21 or newer, which then fetches the version Chaski asks for."
  return 1
}

# choose_bin_dir sets BIN_DIR: where the program is already, or else somewhere that needs no root.
choose_bin_dir() {
  BIN_DIR="${CHASKI_INSTALL_DIR:-}"
  if [ -z "$BIN_DIR" ] && [ -f "$DIR/.chaski-bin-dir" ]; then BIN_DIR="$(cat "$DIR/.chaski-bin-dir")"; fi
  if [ -z "$BIN_DIR" ] && [ "$UPDATER" = yes ]; then BIN_DIR="$DIR/bin"; fi
  if [ -z "$BIN_DIR" ]; then
    BIN_DIR=/usr/local/bin
    if [ ! -w "$BIN_DIR" ] && { [ "$STATE" != upgrade ] || [ ! -e "$BIN_DIR/chaski" ]; }; then BIN_DIR="$HOME/.local/bin"; fi
  fi
  BIN_DIR="$(absolute "$BIN_DIR")"
  mkdir -p "$BIN_DIR" 2>/dev/null || true
  BIN="$BIN_DIR/chaski"
  if [ "$UPDATER" = yes ] && [ ! -w "$BIN_DIR" ]; then die "automatic patches need a program folder you can write to, and $BIN_DIR is not. Set CHASKI_INSTALL_DIR to another one."; fi
}

place_binary() {
  if [ -d "$BIN_DIR" ] && [ -w "$BIN_DIR" ]; then mv -f "$TMP_DIR/chaski" "$BIN" && return 0
  else as_root mkdir -p "$BIN_DIR" && as_root mv -f "$TMP_DIR/chaski" "$BIN" && return 0
  fi
  WHY="Could not write to $BIN_DIR. Set CHASKI_INSTALL_DIR to a folder you can write to."
  return 1
}

direct_compose_file() {
  shared="" same_user=""
  if [ "$ENGINE" = podman ]; then
    shared=":z" # for SELinux
    if [ "$(id -u)" != 0 ]; then same_user="
    userns_mode: keep-id
    user: root"; fi
  fi
  cat <<YAML
# Written by Chaski's install.sh: what the Chaski in this folder uses.
name: $PROJECT
services:
YAML
  if [ -n "$db_port" ]; then cat <<YAML; fi
  postgres:
    image: $POSTGRES_IMAGE
    restart: unless-stopped
    environment:
      POSTGRES_USER: chaski
      POSTGRES_PASSWORD: chaski
      POSTGRES_DB: chaski
    ports:
      - "127.0.0.1:$db_port:5432"
    volumes:
      - pgdata:/var/lib/postgresql/data
YAML
  if [ -n "$db_port" ]; then postgres_health; fi
  if [ "$DESKTOP" = yes ]; then
    desktop_service
    cat <<YAML
      DESKTOP_UID: "$(id -u)"$same_user
    ports:
      - "127.0.0.1:\${DESKTOP_PORT:-9000}:9000"
      - "\${DESKTOP_BIND:-127.0.0.1}:\${DESKTOP_VIEW_PORT:-6080}:6080"
    volumes:
      - ./projects:/projects$shared
      - desktop_home:/home/user
    networks: [desktop] # not the one of PostgreSQL

networks:
  desktop:
YAML
  fi
  printf '\nvolumes:\n'
  if [ -n "$db_port" ]; then echo "  pgdata:"; fi
  if [ "$DESKTOP" = yes ]; then echo "  desktop_home:"; fi
}

tcp_reachable() {
  if have nc; then nc -z -w 2 127.0.0.1 "$1" >/dev/null 2>&1
  elif have python3; then python3 -c 'import socket,sys; s=socket.create_connection(("127.0.0.1",int(sys.argv[1])),2); s.close()' "$1" >/dev/null 2>&1
  elif have bash; then bash -c 'exec 3<>"/dev/tcp/127.0.0.1/$1"' _ "$1" >/dev/null 2>&1
  else return 0
  fi
}

start_postgres() {
  WHY="$ENGINE_NAME could not start PostgreSQL."
  if [ "$ENGINE" = docker ]; then compose up -d --wait --quiet-pull postgres; return; fi
  if ! compose up -d --quiet-pull postgres; then
    stale="$(podman ps -a --filter "label=com.docker.compose.project=$PROJECT" --format '{{.ID}} {{.Names}}' 2>/dev/null | awk '$2 ~ /^[0-9a-f]+_/ {print $1}' | tr '\n' ' ')"
    if [ -n "${stale:-}" ]; then
      WHY="$ENGINE_NAME failed while replacing PostgreSQL (leftover: $stale). Remove stale containers with 'podman rm -f $stale', clear any stale DNAT rules in 'nft list table inet netavark', and retry."
    fi
    return 1
  fi
  tries=0
  until compose exec -T postgres pg_isready -h 127.0.0.1 -U chaski; do
    tries=$((tries + 1))
    if [ "$tries" -ge 60 ]; then compose logs --tail 20 postgres || true; return 1; fi
    sleep 1
  done
  if [ -n "${db_port:-}" ] && ! tcp_reachable "$db_port"; then
    WHY="PostgreSQL is running in Podman, but 127.0.0.1:$db_port refuses connections (likely a stale netavark DNAT rule). Check 'nft list table inet netavark'."
    return 1
  fi
}

# write_launcher makes start.sh, which knows where Pi and Node.js are.
write_launcher() {
  if [ "$STATE" = upgrade ] && [ ! -f "$DIR/start.sh" ] && [ ! -d "$DIR/runtime" ]; then START_WITH="$BIN --home $DIR/data"; return 0; fi
  START_WITH="$(short "$DIR")/start.sh"
  cat >"$DIR/start.sh" <<LAUNCHER
#!/bin/sh
# Written by Chaski's install.sh: starts Chaski in this terminal.
PATH=$(quoted "$DIR/runtime/bin"):"\$PATH"
export PATH
exec $(quoted "$BIN") --home $(quoted "$DIR/data") "\$@"
LAUNCHER
  chmod 755 "$DIR/start.sh"
}

restart_service() {
  systemctl $SC_SCOPE daemon-reload && systemctl $SC_SCOPE enable "$UNIT.service" && systemctl $SC_SCOPE restart "$UNIT.service" && return 0
  WHY="See: systemctl ${SC_SCOPE:+$SC_SCOPE }status $UNIT.service"
  return 1
}

write_service() {
  case "$BIN" in *[\"\'\%\\]*) die "Use a simple binary path for systemd." ;; esac
  mkdir -p "$UNITS"
  printf '%s\n' "$BIN_DIR" >"$DIR/.chaski-bin-dir"
  cat >"$UNITS/$UNIT.service" <<UNIT
[Unit]
Description=Chaski in $DIR
Wants=$UNIT-containers.service
After=$UNIT-containers.service

[Service]
WorkingDirectory=$DIR
Environment="PATH=$PATH"
ExecStart="$BIN" --home "$DIR/data"
Restart=on-failure
RestartSec=3

[Install]
WantedBy=$SC_TARGET
UNIT
}

install_direct() {
  data="$DIR/data"
  if adding_desktop && [ -f "$DIR/docker-compose.yml" ] && ! sed -n 1p "$DIR/docker-compose.yml" | grep -q "^# Written by Chaski's install.sh"; then
    die "$DIR/docker-compose.yml is not from this script, so the desktop cannot be added to it."
  fi
  if [ "$NEED_NODE" = yes ]; then must "Download Node.js for Chaski" install_node; fi
  choose_bin_dir
  if [ "$CHANNEL" = git ]; then must "Build Chaski from main (a few minutes)" build_binary; else must "Download Chaski" download_binary; fi
  if [ ! -w "$BIN_DIR" ]; then unlock_root; fi
  must "Install $(short "$BIN")" place_binary
  if ! pi_ready; then must "Install the coding agent Pi" install_pi; fi

  db_port=""
  if [ "$STATE" != upgrade ] && [ -z "$DATABASE" ]; then
    db_port="$(free_port 5432)"
    write_compose_file direct_compose_file
    must "Start PostgreSQL on port $db_port" start_postgres
    set_env "$SETTINGS" DATABASE_URL "postgres://chaski:chaski@localhost:$db_port/chaski?sslmode=disable"
  fi
  save_updates
  if adding_desktop; then
    tools_port="$(free_port 9000)"
    save_desktop "http://127.0.0.1:$tools_port"
    set_env "$DIR/.env" DESKTOP_PORT "$tools_port"
  fi
  PLUGIN=no
  if [ "$DESKTOP" = yes ]; then
    db_port="$(sed -n 's/.*"127\.0\.0\.1:\([0-9]*\):5432".*/\1/p' "$DIR/docker-compose.yml" 2>/dev/null || true)"
    mkdir -p "$DIR/projects"
    write_compose_file direct_compose_file
    if adding_desktop && "$BIN" plugin install -home "$data" desktop >/dev/null 2>&1; then PLUGIN=yes; fi
  fi
  write_launcher
  if [ "$STATE" != upgrade ]; then printf '%s\n' "$BIN_DIR" >"$DIR/.chaski-bin-dir"; fi

  if [ "$ENGINE" = podman ] && [ -x "$DIR/compose" ]; then start_at_boot; fi
  if [ "$STATE" = upgrade ] && [ "${CHASKI_START:-}" != service ]; then START=no; fi
  if [ -f "$UNITS/$UNIT.service" ] || { [ "$UPDATER" = yes ] && service_possible; }; then START=service; fi
  if [ "$START" = service ]; then
    service_possible || die "running in the background needs Linux with systemd. Set CHASKI_START=no, and start Chaski with: $START_WITH"
    write_service
    must "Start Chaski in the background" restart_service
    must "Wait until Chaski answers" wait_for_chaski journalctl $SC_SCOPE -u "$UNIT.service" -n 30 --no-pager
    if [ "$UPDATER" = yes ]; then write_patcher; fi
    if [ -n "$SC_SCOPE" ]; then keep_running; fi
  elif [ "$UPDATER" = yes ]; then
    write_patcher
  fi
  rm -f "$DIR/.installing"

  if [ "$START" = service ]; then
    finish "Chaski is running."
    say "Stop it with:   systemctl ${SC_SCOPE:+$SC_SCOPE }stop $UNIT.service"
    say "Its messages:   journalctl ${SC_SCOPE:+$SC_SCOPE }-u $UNIT.service"
  elif [ "$STATE" = upgrade ]; then
    finish "Chaski is upgraded. If it is running, restart it."
    say "Start it with:  $START_WITH"
  else
    finish "Chaski is ready."
    say "Start it with:  $START_WITH"
  fi
  if ! have agent-browser && have npm; then
    say "Optional, for the browser tool: npm install -g agent-browser && agent-browser install"
  fi
  start_desktop
  if [ "$START" = yes ]; then
    say ""
    say "Starting it now, in this terminal. Ctrl+C stops it."
    clean_up
    trap - EXIT INT TERM
    unset AUTH_TOKEN DATABASE_URL CHASKI_LISTEN_ADDR
    exec "$BIN" --home "$data" </dev/null 3>&- 4>&- 8>&-
  fi
}

# --- Automatic patches -------------------------------------------------------

xml_escape() {
  printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'
}

write_patcher() {
  scheduler="$(patch_scheduler)"
  [ -n "$scheduler" ] || die "no supported scheduler found for automatic patches (need systemd, launchd, or cron)"
  cat >"$DIR/.chaski-patch" <<'PATCH'
#!/bin/sh
set -eu
mode=$1
unit=$2
url=$3
bin=$4
repo=${5:-}

lock_dir=""
release_lock() {
  if [ -n "$lock_dir" ]; then rmdir "$lock_dir" 2>/dev/null || true; lock_dir=""; fi
}
if command -v flock >/dev/null 2>&1; then
  exec 9>.patch.lock
  flock -n 9 || exit 0
else
  mkdir .patch.lock.d 2>/dev/null || exit 0
  lock_dir=.patch.lock.d
fi
trap release_lock EXIT

settings=.env
if [ "$mode" = direct ]; then settings=data/.env; fi
if [ -z "$repo" ] && [ -f "$settings" ]; then
  repo="$(sed -n 's/^[[:space:]]*CHASKI_REPO[[:space:]]*=[[:space:]]*//p' "$settings" | sed -n '1{s/[[:space:]]*$//;s/^["'\'']//;s/["'\'']$//;p;}')"
fi
repo="${repo:-hnasheralneam/chaski}"
repo_lc="$(printf '%s' "$repo" | tr '[:upper:]' '[:lower:]')"
if grep -qx CHASKI_ENGINE=podman "$settings"; then
  docker() { if [ "$1" = compose ]; then shift; ./compose "$@"; else podman "$@"; fi; }
fi
grep -qx CHASKI_CHANNEL=release "$settings" || exit 0
grep -qx CHASKI_UPDATE_CHECKS=yes "$settings" || exit 0
grep -qx CHASKI_PIN= "$settings" || exit 0
# In a container, Chaski's settings page saves its choice in /data/.env, and it wins over the installer's.
choice=""
if [ "$mode" = container ]; then
  choice="$(docker compose exec -T --user chaski chaski sed -n 's/^CHASKI_AUTO_PATCH=//p' /data/.env 2>/dev/null </dev/null | sed -n 1p | tr -d '[:space:]' || true)"
fi
case "$choice" in
  yes) ;;
  no) exit 0 ;;
  *) grep -qx CHASKI_AUTO_PATCH=yes "$settings" || exit 0 ;;
esac

checksum() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d ' ' -f1
  elif command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | cut -d ' ' -f1
  elif command -v sha256 >/dev/null 2>&1; then sha256 -q "$1"
  else return 1
  fi
}

os_name="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os_name" in
  linux) os=linux ;;
  darwin) os=darwin ;;
  freebsd) os=freebsd ;;
  openbsd) os=openbsd ;;
  netbsd) os=netbsd ;;
  *) exit 1 ;;
esac

scheduler=unmanaged
sc_scope=--user
if [ "$os" = linux ] && command -v systemctl >/dev/null 2>&1; then
  if [ "$(id -u)" = 0 ] && [ -d /run/systemd/system ]; then
    scheduler=systemd
    sc_scope=""
  elif systemctl --user show-environment >/dev/null 2>&1 </dev/null; then
    scheduler=systemd
  fi
elif [ "$os" = darwin ] && command -v launchctl >/dev/null 2>&1; then
  scheduler=launchd
fi

restart_service() {
  case "$scheduler" in
    systemd)
      systemctl $sc_scope reset-failed "$unit.service" >/dev/null 2>&1 || true
      systemctl $sc_scope restart "$unit.service" ;;
    launchd)
      if launchctl print "gui/$(id -u)/io.chaski.$unit" >/dev/null 2>&1; then
        launchctl kickstart -k "gui/$(id -u)/io.chaski.$unit"
      elif command -v pgrep >/dev/null 2>&1 && pgrep -f "$bin --home" >/dev/null 2>&1; then
        old_pids="$(pgrep -f "$bin --home" || true)"
        pkill -TERM -f "$bin --home" >/dev/null 2>&1 || true
        for _w in 1 2 3 4 5 6 7 8 9 10; do
          alive=""
          for _p in $old_pids; do
            if kill -0 "$_p" 2>/dev/null; then alive=yes; fi
          done
          [ -n "$alive" ] || break
          sleep 0.5
        done
        PATH="$PWD/runtime/bin:$PATH" nohup "$bin" --home data >>data/chaski.log 2>&1 </dev/null &
      fi ;;
    *)
      if command -v pgrep >/dev/null 2>&1 && pgrep -f "$bin --home" >/dev/null 2>&1; then
        old_pids="$(pgrep -f "$bin --home" || true)"
        pkill -TERM -f "$bin --home" >/dev/null 2>&1 || true
        for _w in 1 2 3 4 5 6 7 8 9 10; do
          alive=""
          for _p in $old_pids; do
            if kill -0 "$_p" 2>/dev/null; then alive=yes; fi
          done
          [ -n "$alive" ] || break
          sleep 0.5
        done
        PATH="$PWD/runtime/bin:$PATH" nohup "$bin" --home data >>data/chaski.log 2>&1 </dev/null &
      fi ;;
  esac
}

report() {
  message="$(date -u +%FT%TZ) $*"
  echo "$message"
  if [ "$mode" = direct ]; then
    echo "$message" >data/.update-result
  else
    echo "$message" | docker compose exec -T --user chaski chaski sh -c 'cat >/data/.update-result'
  fi
}

ready() {
  i=0
  while [ "$i" -lt 45 ]; do
    if curl -fsS --max-time 2 "$url" | grep -q '"required"'; then return 0; fi
    sleep 2
    i=$((i+1))
  done
  return 1
}

restore() {
  if [ "$mode" = direct ]; then
    mv -f "$bin.previous" "$bin" && restart_service
  else
    cp "$tmp/previous" .env && docker compose up -d --no-deps --pull never chaski
  fi
}

rollback=no
finish_patch() {
  trap - EXIT INT TERM
  set +e
  if [ "$rollback" = yes ]; then
    if restore && ready; then report "Patch $tag failed. Restored previous build."
    else report "Patch $tag failed. Check rollback in the journal."; fi
  else
    report "Patch check or download failed."
  fi
  if [ -n "${staged:-}" ]; then rm -f "$staged"; fi
  rm -rf "$tmp"
  release_lock
  exit 1
}
tmp="$(mktemp -d)"
trap finish_patch EXIT
trap 'exit 1' INT TERM
if [ "$mode" = direct ]; then
  if [ "$scheduler" = systemd ]; then
    systemctl $sc_scope is-active --quiet "$unit.service"
  fi
  tag="$("$bin" --latest-patch)"
else
  req="$(docker compose exec -T --user chaski chaski sh -c 'cat /data/.update-request 2>/dev/null || true' | tr -d '[:space:]')"
  if [ -n "$req" ]; then
    case "$req" in
      \{*) req_tag="$(printf '%s\n' "$req" | sed -n 's/.*"target":"\([^"]*\)".*/\1/p')" ;;
      *) req_tag="$req" ;;
    esac
    docker compose exec -T --user chaski chaski rm -f /data/.update-request >/dev/null 2>&1 || true
    if [ -n "$req_tag" ] && printf '%s\n' "$req_tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
      tag="$req_tag"
    else
      tag="$(docker compose exec -T --user chaski chaski chaski --latest-patch)"
    fi
  else
    tag="$(docker compose exec -T --user chaski chaski chaski --latest-patch)"
  fi
fi
if [ -z "$tag" ]; then
  trap - EXIT
  rm -rf "$tmp"
  release_lock
  exit 0
fi
printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'
if [ "$mode" = direct ]; then
  case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) exit 1 ;; esac
  asset="chaski-$os-$arch"
  base="https://github.com/$repo/releases/download/$tag"
  curl -fsSL "$base/$asset" -o "$tmp/$asset"
  curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS"
  want="$(awk -v f="$asset" '$2 == f || $2 == "*" f {print $1}' "$tmp/SHA256SUMS")"
  got="$(checksum "$tmp/$asset")"
  [ -n "$want" ] && [ "$want" = "$got" ] || exit 1
  chmod 755 "$tmp/$asset"
  [ "$("$tmp/$asset" --version)" = "chaski $tag" ]
  staged="$(mktemp "$bin.XXXXXX")"
  cp "$tmp/$asset" "$staged"
  chmod 755 "$staged"
  ln -f "$bin" "$bin.previous"
  rollback=yes
  mv -f "$staged" "$bin"
  restart_service
else
  image="ghcr.io/$repo_lc:${tag#v}"
  docker pull "$image"
  digest="$(docker image inspect --format '{{index .RepoDigests 0}}' "$image")"
  case "$digest" in "ghcr.io/$repo_lc@sha256:"*) ;; *) exit 1 ;; esac
  [ "$(docker run --rm "$digest" --version)" = "chaski $tag" ]
  cid="$(docker compose ps -a -q chaski)"
  [ -n "$cid" ] || exit 1
  old_id="$(docker inspect --format '{{.Image}}' "$cid")"
  old="$(docker image inspect --format '{{index .RepoDigests 0}}' "$old_id")"
  case "$old" in "ghcr.io/$repo_lc@sha256:"*) ;; *) exit 1 ;; esac
  cp .env "$tmp/previous"
  set_image() {
    sed '/^CHASKI_PATCH_IMAGE=/d' "$1" >"$tmp/env"
    echo "CHASKI_PATCH_IMAGE=$2" >>"$tmp/env"
    cat "$tmp/env" >"$1"
  }
  set_image "$tmp/previous" "$old"
  rollback=yes
  set_image .env "$digest"
  docker compose up -d --no-deps --pull never chaski
  [ "$(docker compose exec -T --user chaski chaski chaski --version)" = "chaski $tag" ]
fi
ready
rollback=no
trap - EXIT INT TERM
rm -rf "$tmp"
release_lock
report "Installed $tag."
PATCH
  chmod 755 "$DIR/.chaski-patch"
  case "$scheduler" in
    systemd)
      mkdir -p "$UNITS"
      cat >"$UNITS/$UNIT-patch.service" <<UNIT
[Service]
Type=oneshot
WorkingDirectory=$DIR
Environment="PATH=$PATH"
ExecStart=/bin/sh .chaski-patch "$MODE" "$UNIT" "$(local_address)/api/auth/status" "${BIN:-}" "$REPO"
TimeoutStartSec=20min
UNIT
      cat >"$UNITS/$UNIT-patch.timer" <<UNIT
[Timer]
OnCalendar=*-*-* 04:00:00
RandomizedDelaySec=45m
Persistent=true

[Install]
WantedBy=timers.target
UNIT
      start_updater start_patcher "systemctl ${SC_SCOPE:+$SC_SCOPE }status $UNIT-patch.timer" ;;
    launchd)
      mkdir -p "$LAUNCH_AGENTS"
      PATCH_PLIST="$LAUNCH_AGENTS/io.chaski.$UNIT.patch.plist"
      cat >"$PATCH_PLIST" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>io.chaski.$UNIT.patch</string>
  <key>WorkingDirectory</key>
  <string>$(xml_escape "$DIR")</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>$(xml_escape "$PATH")</string>
  </dict>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/sh</string>
    <string>$(xml_escape "$DIR/.chaski-patch")</string>
    <string>$MODE</string>
    <string>$UNIT</string>
    <string>$(xml_escape "$(local_address)/api/auth/status")</string>
    <string>$(xml_escape "${BIN:-}")</string>
    <string>$(xml_escape "$REPO")</string>
  </array>
  <key>StartCalendarInterval</key>
  <dict>
    <key>Hour</key>
    <integer>4</integer>
    <key>Minute</key>
    <integer>0</integer>
  </dict>
</dict>
</plist>
PLIST
      start_updater start_launchd_patcher "launchctl print gui/$(id -u)/io.chaski.$UNIT.patch" ;;
    cron)
      CRON_LINE="0 4 * * * PATH=$(quoted "$DIR/runtime/bin:$PATH") cd $(quoted "$DIR") && /bin/sh .chaski-patch $(quoted "$MODE") $(quoted "$UNIT") $(quoted "$(local_address)/api/auth/status") $(quoted "${BIN:-}") $(quoted "$REPO") # chaski-patch:$UNIT"
      start_updater start_cron_patcher "crontab -l | grep chaski-patch:$UNIT" ;;
  esac
}

# start_updater STEP CHECK turns the timer on. Without automatic patches it only waits for them, so it may fail.
start_updater() {
  if [ "$AUTO" = yes ]; then
    must "Turn on automatic patches" "$1"
    say "    Check them with: $2"
  elif "$1" >>"$LOG" 2>&1 </dev/null; then
    note "Patches can install themselves at night. Turn that on or off in Chaski: Settings, Updates."
  else UPDATER=no; fi
}

start_patcher() { systemctl $SC_SCOPE daemon-reload && systemctl $SC_SCOPE enable --now "$UNIT-patch.timer"; }
start_launchd_patcher() {
  uid="$(id -u)"
  launchctl bootout "gui/$uid/io.chaski.$UNIT.patch" >/dev/null 2>&1 || true
  launchctl bootstrap "gui/$uid" "$PATCH_PLIST" >/dev/null 2>&1 || {
    launchctl unload "$PATCH_PLIST" >/dev/null 2>&1 || true
    launchctl load "$PATCH_PLIST"
  }
}
start_cron_patcher() {
  existing="$(crontab -l 2>/dev/null | grep -v "# chaski-patch:$UNIT\$" || true)"
  if [ -n "$existing" ]; then
    printf '%s\n%s\n' "$existing" "$CRON_LINE" | crontab -
  else
    printf '%s\n' "$CRON_LINE" | crontab -
  fi
}

# --- Start -------------------------------------------------------------------

read_options() {
  while [ $# -gt 0 ]; do
    case "$1" in
      --*=*) option="${1%%=*}" value="${1#*=}"; shift; set -- "$option" "$value" "$@" ;;
    esac
    case "$1" in
      --dir|--port|--database|--engine|--start|--bin-dir|--version|--channel)
        [ $# -ge 2 ] || die "$1 needs a value. See --help." ;;
    esac
    case "$1" in
      -h|--help) usage; exit 0 ;;
      -y|--yes) CHASKI_YES=yes ;;
      --container) CHASKI_MODE=container ;;
      --direct) CHASKI_MODE=direct ;;
      --lan) CHASKI_LAN=yes ;;
      --desktop) CHASKI_DESKTOP=yes ;;
      --auto-patch) CHASKI_AUTO_PATCH=yes ;;
      --dir) CHASKI_DIR="$2"; shift ;;
      --port) CHASKI_PORT="$2"; shift ;;
      --database) CHASKI_DATABASE_URL="$2"; shift ;;
      --engine) CHASKI_ENGINE="$2"; shift ;;
      --start) CHASKI_START="$2"; shift ;;
      --bin-dir) CHASKI_INSTALL_DIR="$2"; shift ;;
      --version) CHASKI_VERSION="$2"; shift ;;
      --channel) CHASKI_CHANNEL="$2"; shift ;;
      *) die "unknown option $1. See --help." ;;
    esac
    shift
  done
}

look_at_machine() {
  for c in uname mktemp od sed awk; do have "$c" || die "required command not found: $c"; done
  have curl || have wget || die "curl or wget is required"
  OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
  ARCH="$(uname -m)"
  case "$OS" in linux|darwin) ;; *) die "Chaski runs on Linux and macOS, not on $OS. On Windows, use WSL." ;; esac
  case "$ARCH" in
    x86_64|amd64) ARCH=amd64 ;;
    arm64|aarch64) ARCH=arm64 ;;
    *) die "there is no Chaski for this processor: $ARCH" ;;
  esac
  find_package_manager
}

main() {
  read_options "$@"
  set_style
  REPO="${CHASKI_REPO:-hnasheralneam/chaski}"
  YES="$(yes_or_no "${CHASKI_YES:-}" CHASKI_YES)"
  ASKING=no
  if [ "$TTY" = yes ] && [ "$YES" = no ]; then ASKING=yes; fi
  trap clean_up EXIT
  exec 3>&1 4>&2 # for the trap: it may run while the output of a step goes to the log
  trap 'exec >&3 2>&4; stop_spinner; warn ""; warn "Stopped. Run this script again to continue."; exit 130' INT TERM
  LOG="$(mktemp)"
  TMP_DIR="$(mktemp -d)"

  look_at_machine
  # The caller's environment would win over what is in .env.
  unset COMPOSE_PROJECT_NAME COMPOSE_FILE COMPOSE_PROFILES COMPOSE_ENV_FILES
  unset DESKTOP_URL DESKTOP_VIEW_URL DESKTOP_TOKEN DESKTOP_BIND DESKTOP_PORT DESKTOP_VIEW_PORT DESKTOP_SIZE
  find_installation
  load_settings
  PORT_NOTE="" PLANNED=no
  if [ "$STATE" = upgrade ]; then
    say "Upgrading the $MODE installation in $DIR. Settings and data stay."
  fi
  if [ "$ASKING" = no ]; then
    check_plan
  elif [ "$STATE" != upgrade ]; then
    make_plan
  else
    look_for_missing
    if [ -n "$FIXES" ]; then
      note "This has to be fixed first: $FIXES"
      ask "Press Enter to let this script do it, or q to stop:" ""
      case "$REPLY" in q|Q|n|no) quit ;; esac
    fi
  fi
  unset AUTH_TOKEN CHASKI_ENGINE CHASKI_BIND CHASKI_PORT CHASKI_CHANNEL CHASKI_PIN CHASKI_UPDATE_CHECKS CHASKI_AUTO_PATCH CHASKI_HOST_UPDATER CHASKI_PATCH_IMAGE
  if [ "$MODE" = container ]; then unset LITELLM_BASE_URL LITELLM_MODEL LITELLM_API_KEY; fi

  say ""
  prepare
  if uses_engine; then choose_project; fi
  choose_updater
  hold_patches
  desktop_image
  if [ "$STATE" != upgrade ]; then save_plan; fi
  set_up_compose
  case "$MODE" in container) install_container ;; direct) install_direct ;; esac
}

# Everything is in functions, so that a download that was cut off runs nothing.
main "$@"
exit
