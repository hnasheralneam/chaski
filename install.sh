#!/usr/bin/env sh
# Installs or upgrades Chaski, in a container or directly on this machine:
#   curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | sh
#
# Questions are asked on the terminal. Answers can also be given ahead, which is needed where there is no terminal:
#   CHASKI_MODE          container or direct
#   CHASKI_DIR           the folder to install to (default: ~/chaski)
#   CHASKI_PORT          the port to listen on (default: 8085)
#   CHASKI_LAN           yes lets other machines open Chaski (default: no)
#   CHASKI_DESKTOP       yes adds a desktop for the agent, in a container of its own (default: no)
#   CHASKI_DATABASE_URL  direct: use this PostgreSQL instead of one in Docker
#   CHASKI_START         direct: yes starts Chaski at the end
#   CHASKI_INSTALL_DIR   direct: where the program goes (default: /usr/local/bin)
#   CHASKI_VERSION       a release such as v0.2.0 (default: latest)
# For testing and forks:
#   CHASKI_REPO, CHASKI_IMAGE, CHASKI_DESKTOP_IMAGE, CHASKI_DOWNLOAD_URL (a folder with the binaries and SHA256SUMS), CHASKI_PROJECT (the name
#   of the containers and volumes), CHASKI_WAIT (seconds to wait for the first answer)
set -eu

MARK="# Written by Chaski's install.sh, which replaces this file on upgrades. Put changes in docker-compose.override.yml."

say() { printf '%s\n' "$*"; }
warn() { printf '%s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }

# --- Questions ---------------------------------------------------------------

# The script itself may be arriving on stdin, so questions go to the terminal.
TTY=no
if (: </dev/tty >/dev/tty) 2>/dev/null; then TTY=yes; fi

# ask QUESTION DEFAULT sets REPLY.
ask() {
  if [ -n "$2" ]; then printf '%s [%s] ' "$1" "$2" >/dev/tty; else printf '%s ' "$1" >/dev/tty; fi
  IFS= read -r REPLY </dev/tty || die "no answer"
  REPLY="${REPLY:-$2}"
}

# yes_no QUESTION DEFAULT VALUE NAME: answers with VALUE if it is set, else asks, else takes DEFAULT.
yes_no() {
  answer="$3"
  while :; do
    if [ -z "$answer" ]; then
      if [ "$TTY" = no ]; then answer="$2"; else ask "$1 (yes/no)" "$2"; answer="$REPLY"; fi
    fi
    case "$answer" in
      y|Y|yes|Yes|YES|true|1) return 0 ;;
      n|N|no|No|NO|false|0) return 1 ;;
    esac
    [ -z "$3" ] || die "$4 must be yes or no, not \"$3\""
    warn "Please answer yes or no."
    answer=""
  done
}

# --- Helpers -----------------------------------------------------------------

fetch() { # fetch URL FILE
  if have curl; then curl -fsSL "$1" -o "$2" </dev/null; else wget -qO "$2" "$1" </dev/null; fi
}

fetch_quietly() { # prints the page, if it answers soon
  if have curl; then curl -fsS --max-time 3 "$1" </dev/null 2>/dev/null; else wget -qO- -T 3 -t 1 "$1" </dev/null 2>/dev/null; fi
}

docker_works() {
  have docker && docker info </dev/null >/dev/null 2>&1 && docker compose version </dev/null >/dev/null 2>&1
}

compose() { (cd "$DIR" && docker compose "$@" </dev/null); }

valid_port() {
  case "$1" in ''|*[!0-9]*|0*|??????*) return 1 ;; esac
  [ "$1" -le 65535 ]
}

port_busy() {
  if have ss; then
    [ -n "$(ss -Hltn "sport = :$1" 2>/dev/null)" ]
  elif have lsof; then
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
  while port_busy "$p"; do p=$((p + 1)); done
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
    0.0.0.0|::|'') printf 'http://%s:%s' "$(machine_address)" "$2" ;;
    *) printf 'http://%s:%s' "$1" "$2" ;;
  esac
}

# --- What to install ---------------------------------------------------------

choose_folder() {
  DIR="${CHASKI_DIR:-}"
  if [ -z "$DIR" ]; then
    [ -n "${HOME:-}" ] || die "HOME is not set. Set CHASKI_DIR to the folder to install to."
    DIR="$HOME/chaski"
    # Earlier versions were started with --home ./data from any folder.
    if [ -z "$(installed_mode)" ] && [ "${CHASKI_MODE:-}" != container ] && [ -f "$PWD/data/config.yaml" ]; then
      DIR="$PWD"
      say "Found an installation in $DIR/data."
    fi
  fi
  case "$DIR" in /*) ;; *) DIR="$PWD/$DIR" ;; esac
  INSTALLED="$(installed_mode)"
  if [ -z "$INSTALLED" ] && [ -d "$DIR" ] && [ -n "$(ls -A "$DIR")" ]; then
    die "$DIR exists and is not a Chaski installation. Set CHASKI_DIR to another folder."
  fi
}

# installed_mode prints how Chaski is installed in $DIR, or nothing.
installed_mode() {
  if [ "$(env_value "$DIR/.env" CHASKI_MODE)" = container ]; then
    printf container
  elif [ -f "$DIR/data/config.yaml" ] || [ -f "$DIR/data/.env" ]; then
    printf direct
  fi
}

choose_mode() {
  MODE="${CHASKI_MODE:-}"
  case "$MODE" in ''|container|direct) ;; *) die "CHASKI_MODE must be container or direct, not \"$MODE\"" ;; esac
  if [ -n "$INSTALLED" ]; then
    [ -z "$MODE" ] || [ "$MODE" = "$INSTALLED" ] || die "$DIR already holds a $INSTALLED installation. Set CHASKI_DIR to another folder for a $MODE one."
    MODE="$INSTALLED"
    say "Upgrading the $MODE installation in $DIR. Settings and data stay."
    return
  fi
  [ -z "$MODE" ] || return 0
  if [ "$TTY" = no ]; then
    docker_works || die "Docker with Compose is not available, and there is no terminal to ask on. Set CHASKI_MODE=direct to install on this machine itself; the agent can then run commands on it."
    MODE=container
    return
  fi
  default=1
  note=""
  if ! docker_works; then
    default=2
    note=" - not available: Docker with Compose is missing, not running, or not allowed for this user"
  fi
  say ""
  say "Where should Chaski run?"
  say "  1) In a container on this machine$note"
  say "  2) Directly on this machine. The agent runs commands with your rights here,"
  say "     so choose this only inside a virtual machine."
  while [ -z "$MODE" ]; do
    ask "Choose 1 or 2" "$default"
    case "$REPLY" in
      1) if docker_works; then MODE=container; else warn "Start Docker, or allow your user to use it, then choose again."; fi ;;
      2) MODE=direct ;;
    esac
  done
}

# choose_network sets PORT and BIND.
choose_network() {
  PORT="${CHASKI_PORT:-8085}"
  valid_port "$PORT" || die "CHASKI_PORT must be a port number, not \"$PORT\""
  while port_busy "$PORT"; do
    [ "$TTY" = yes ] || die "port $PORT is in use. Set CHASKI_PORT to a free one."
    busy="$PORT"
    PORT=""
    while [ -z "$PORT" ]; do
      ask "Port $busy is in use. Which port should Chaski use?" "$(free_port $((busy < 65000 ? busy + 1 : 8085)))"
      if valid_port "$REPLY"; then PORT="$REPLY"; else warn "Please enter a number from 1 to 65535."; fi
    done
  done
  BIND=127.0.0.1
  if yes_no "Should other machines on your network be able to open Chaski?" no "${CHASKI_LAN:-}" CHASKI_LAN; then
    BIND=0.0.0.0
  fi
}

# --- The desktop -------------------------------------------------------------

# set_env FILE NAME VALUE replaces an entry or adds it.
set_env() {
  if grep -q "^$2=" "$1"; then
    changed="$(sed "s|^$2=.*|$2=$3|" "$1")"
    printf '%s\n' "$changed" >"$1" # writing in place keeps the permissions
  else
    if [ -n "$(tail -c 1 "$1")" ]; then echo >>"$1"; fi
    printf '%s\n' "$2=$3" >>"$1"
  fi
}

desktop_on() {
  case ",$(env_value "$DIR/.env" COMPOSE_PROFILES)," in *,desktop,*) return 0 ;; esac
  return 1
}

# choose_desktop sets ADD_DESKTOP. It asks once: an installation remembers the answer as COMPOSE_PROFILES.
choose_desktop() {
  ADD_DESKTOP=no
  DESKTOP_IMAGE="${CHASKI_DESKTOP_IMAGE:-ghcr.io/$REPO-desktop:${VERSION#v}}"
  if desktop_on; then return 0; fi
  if [ -z "${CHASKI_DESKTOP:-}" ]; then
    if [ "$TTY" = no ] || ! docker_works; then return 0; fi
    if [ "$INSTALLED" = direct ] || { [ -n "$INSTALLED" ] && grep -q '^COMPOSE_PROFILES=' "$DIR/.env"; }; then return 0; fi
    say ""
    say "Chaski can have a desktop: Linux with Firefox in a container of its own, where the agent"
    say "sees the screen and clicks while you watch or take over. The download is about 400 MB."
  fi
  if yes_no "Add the desktop?" no "${CHASKI_DESKTOP:-}" CHASKI_DESKTOP; then
    docker_works || die "the desktop needs Docker with Compose, which is missing, not running, or not allowed for this user."
    ADD_DESKTOP=yes
  fi
}

# save_desktop SETTINGS URL: Compose reads .env, Chaski reads SETTINGS. They are the same file in a container installation.
save_desktop() {
  view="$(free_port 6080)"
  address="$(web_address "$BIND" "$view")"
  profiles="$(env_value "$DIR/.env" COMPOSE_PROFILES)"
  if [ ! -f "$DIR/.env" ]; then (umask 077; echo "# Settings of the desktop. What Chaski needs of them is in $1." >"$DIR/.env"); fi
  set_env "$DIR/.env" COMPOSE_PROFILES "${profiles:+$profiles,}desktop"
  set_env "$DIR/.env" DESKTOP_BIND "$BIND"
  set_env "$DIR/.env" DESKTOP_VIEW_PORT "$view"
  secret="$(new_secret)"
  set_env "$DIR/.env" DESKTOP_TOKEN "$secret"
  set_env "$1" DESKTOP_TOKEN "$secret"
  set_env "$1" DESKTOP_URL "$2"
  set_env "$1" DESKTOP_VIEW_URL "ws://${address#http://}"
}

# start_desktop downloads and starts the desktop while Chaski is already in use, and goes on when this script ends.
# PLUGIN says whether its plugin could be installed.
start_desktop() {
  desktop_on || return 0
  apart=""
  if have setsid; then apart=setsid; fi # or Ctrl+C in this terminal would stop the download
  # shellcheck disable=SC2016,SC2086 # for the inner shell to expand; no word at all when empty
  (cd "$DIR" && nohup $apart sh -c '
    for try in 1 2 3 4 5; do
      if docker compose pull --quiet desktop || docker image inspect "$1" >/dev/null 2>&1; then
        if docker compose up -d --no-deps desktop; then echo "The desktop is running."; exit; fi
      fi
      sleep $((try * 10))
    done
    echo "The desktop could not be started. Try again with: docker compose up -d desktop"' sh "$DESKTOP_IMAGE" </dev/null >desktop.log 2>&1 &)
  say ""
  say "The desktop is downloaded in the background. See how it goes in $DIR/desktop.log"
  if [ "$ADD_DESKTOP" = no ]; then return 0; fi
  if [ "$PLUGIN" = no ]; then say "Install the Desktop plugin on Chaski's Tools page."; fi
  say "To turn it on, approve the Desktop plugin's addresses on Chaski's Tools page."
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
  cat <<YAML
$MARK
# Settings are in .env next to it. After a change there: docker compose up -d
name: $PROJECT
services:
  chaski:
    image: $IMAGE
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
    environment:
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
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: chaski
      POSTGRES_PASSWORD: chaski
      POSTGRES_DB: chaski
    volumes:
      - pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U chaski -d chaski"]
      interval: 3s
      timeout: 3s
      retries: 20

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
    other="$(docker ps -a --filter "label=com.docker.compose.project=$PROJECT" --format '{{.Label "com.docker.compose.project.working_dir"}}' </dev/null | sort -u | sed -n 1p)"
    if [ -n "$other" ] && [ "$other" != "$DIR" ]; then
      die "Chaski's containers already exist, set up from $other. Set CHASKI_DIR=$other to upgrade them, or CHASKI_PROJECT to another name for a second installation."
    fi
    # Without its folder, an earlier installation is only known by its volumes. They are never deleted here.
    if docker volume inspect "${PROJECT}_pgdata" </dev/null >/dev/null 2>&1; then
      say "Data of an earlier installation was found and is used again (volumes ${PROJECT}_data and ${PROJECT}_pgdata)."
    fi
  fi
}

# write_compose_file GENERATOR keeps a copy of a file that was changed by hand.
write_compose_file() {
  file="$DIR/docker-compose.yml"
  "$1" >"$file.new"
  if [ -f "$file" ] && [ "$(cat "$file")" != "$(cat "$file.new")" ]; then
    cp "$file" "$file.bak"
    say "The previous docker-compose.yml is kept as docker-compose.yml.bak."
  fi
  mv "$file.new" "$file"
}

install_container() {
  docker_works || die "Docker with Compose is missing, not running, or not allowed for this user."
  tag="${VERSION#v}"
  IMAGE="${CHASKI_IMAGE:-ghcr.io/$REPO:$tag}"
  choose_project
  TOKEN=""
  if [ -z "$INSTALLED" ]; then choose_network; fi
  choose_desktop
  if [ -z "$INSTALLED" ]; then
    TOKEN="$(new_secret)"
    mkdir -p "$DIR"
    (
      umask 077
      cat >"$DIR/.env" <<ENV
# Settings of this Chaski installation. After a change, run in this folder: docker compose up -d
CHASKI_MODE=container
# Asked for when you open Chaski in a browser.
AUTH_TOKEN=$TOKEN
# 127.0.0.1 is this machine only; 0.0.0.0 lets other machines connect.
CHASKI_BIND=$BIND
CHASKI_PORT=$PORT
ENV
    )
  fi
  PORT="$(env_value "$DIR/.env" CHASKI_PORT)"; PORT="${PORT:-8085}"
  BIND="$(env_value "$DIR/.env" CHASKI_BIND)"; BIND="${BIND:-127.0.0.1}"
  if [ "$ADD_DESKTOP" = yes ]; then
    save_desktop "$DIR/.env" http://desktop:9000
  elif [ "$TTY" = yes ] && ! grep -q '^COMPOSE_PROFILES=' "$DIR/.env"; then
    set_env "$DIR/.env" COMPOSE_PROFILES "" # asked and declined
  fi
  # The caller's environment would win over .env.
  unset DESKTOP_URL DESKTOP_VIEW_URL DESKTOP_TOKEN DESKTOP_BIND DESKTOP_VIEW_PORT DESKTOP_SIZE
  unset AUTH_TOKEN CHASKI_BIND CHASKI_PORT LITELLM_BASE_URL LITELLM_MODEL LITELLM_API_KEY COMPOSE_PROJECT_NAME COMPOSE_FILE COMPOSE_PROFILES COMPOSE_ENV_FILES
  write_compose_file container_compose_file

  say "Downloading Chaski and PostgreSQL, about 500 MB the first time. This can take a few minutes..."
  quiet=--quiet
  if [ -t 1 ] && [ -t 2 ]; then quiet=""; fi # Docker shows its progress on a terminal
  # The desktop comes later, so that nobody waits for it.
  services="$(compose config --services | grep -vx desktop)" || die "Docker cannot read $DIR/docker-compose.yml."
  # shellcheck disable=SC2086 # several words, or none
  if ! compose pull $quiet $services; then
    docker image inspect "$IMAGE" </dev/null >/dev/null 2>&1 || die "could not download $IMAGE. Run this script again to retry."
    warn "Could not download everything; using the images that are here."
  fi
  say "Starting..."
  # shellcheck disable=SC2086
  compose up -d --quiet-pull $services || die "Docker could not start Chaski. Settings such as the port are in $DIR/.env; run this script again after a change."
  host="$BIND"
  case "$host" in 0.0.0.0) host=127.0.0.1 ;; esac
  wait_for "http://$host:$PORT/api/auth/status" || {
    warn ""
    warn "Chaski did not answer in time. Its latest messages:"
    compose logs --no-color --tail 40 chaski >&2 || true
    die "Chaski is not answering on port $PORT. See the messages above, or run in $DIR: docker compose logs"
  }
  say ""
  say "Chaski is running."
  finish "$(web_address "$BIND" "$PORT")" "$DIR/.env"
  say "Stop it with: cd $DIR && docker compose stop"
  PLUGIN=no
  if [ "$ADD_DESKTOP" = yes ] && compose exec -T chaski chaski plugin install -home /data desktop >/dev/null 2>&1; then PLUGIN=yes; fi
  start_desktop
}

wait_for() {
  limit="${CHASKI_WAIT:-90}"
  waited=0
  while [ "$waited" -lt "$limit" ]; do
    case "$(fetch_quietly "$1" || true)" in *'"required"'*) return 0 ;; esac
    sleep 1
    waited=$((waited + 1))
  done
  return 1
}

# finish ADDRESS ENV_FILE says where to go on.
finish() {
  say ""
  if [ -n "$TOKEN" ]; then
    say "  Open:           $1"
    say "  Sign-in token:  $TOKEN"
    say ""
    say "The page helps you choose a model. The token is also saved in $2."
  else
    say "  Open:  $1"
    say ""
    if [ -n "$(env_value "$2" AUTH_TOKEN)" ]; then say "The sign-in token is AUTH_TOKEN in $2."; fi
  fi
  if [ "$BIND" = 0.0.0.0 ]; then
    say "Other machines can connect, without encryption. Use this only on a network you trust."
  fi
}

# --- Directly on this machine ------------------------------------------------

check_requirements() {
  missing=""
  for c in git bash; do have "$c" || missing="$missing $c"; done
  have rg || missing="$missing ripgrep"
  major=0
  if have node; then major="$(node -p 'process.versions.node.split(".")[0]' </dev/null 2>/dev/null || echo 0)"; fi
  if [ "$major" -lt 22 ] 2>/dev/null; then missing="$missing nodejs(22-or-newer)"; fi
  if ! have pi && ! have npm; then missing="$missing npm"; fi
  [ -z "$missing" ] || die "Chaski needs these programs, which are missing here:$missing
Install them with your package manager and run this script again. Nothing was changed."
}

install_binary() {
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  arch="$(uname -m)"
  case "$os" in linux|darwin) ;; *) die "unsupported OS: $os" ;; esac
  case "$arch" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) die "unsupported architecture: $arch" ;;
  esac
  asset="chaski-$os-$arch"
  if [ "$VERSION" = latest ]; then base="https://github.com/$REPO/releases/latest/download"; else base="https://github.com/$REPO/releases/download/$VERSION"; fi
  base="${CHASKI_DOWNLOAD_URL:-$base}"

  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  trap 'exit 130' INT TERM
  say "Downloading $base/$asset..."
  fetch "$base/$asset" "$TMP_DIR/chaski" || die "the download failed"
  fetch "$base/SHA256SUMS" "$TMP_DIR/SHA256SUMS" || die "the download of the checksums failed"
  want="$(awk -v f="$asset" '$2 == f { print $1 }' "$TMP_DIR/SHA256SUMS")"
  if have sha256sum; then got="$(sha256sum "$TMP_DIR/chaski" | cut -d ' ' -f 1)"; else got="$(shasum -a 256 "$TMP_DIR/chaski" | cut -d ' ' -f 1)"; fi
  if [ -z "$want" ] || [ "$want" != "$got" ]; then die "the download does not match its published checksum"; fi
  chmod 755 "$TMP_DIR/chaski"

  bin_dir="${CHASKI_INSTALL_DIR:-/usr/local/bin}"
  [ -d "$bin_dir" ] || mkdir -p "$bin_dir" 2>/dev/null || true
  if [ -d "$bin_dir" ] && [ -w "$bin_dir" ]; then
    mv -f "$TMP_DIR/chaski" "$bin_dir/chaski"
  elif have sudo && [ "$TTY" = yes ]; then
    say "Installing to $bin_dir needs sudo."
    { sudo mkdir -p "$bin_dir" && sudo mv -f "$TMP_DIR/chaski" "$bin_dir/chaski"; } </dev/tty || die "could not install to $bin_dir. Set CHASKI_INSTALL_DIR to a folder you can write to."
  elif have sudo && sudo -n true </dev/null 2>/dev/null; then
    sudo -n mkdir -p "$bin_dir" && sudo -n mv -f "$TMP_DIR/chaski" "$bin_dir/chaski"
  else
    say "$bin_dir is not writable; using $HOME/.local/bin."
    bin_dir="$HOME/.local/bin"
    mkdir -p "$bin_dir"
    mv -f "$TMP_DIR/chaski" "$bin_dir/chaski"
  fi
  rm -rf "$TMP_DIR"
  BIN="$bin_dir/chaski"
  say "Installed $BIN"
}

install_pi() {
  if have pi; then return 0; fi
  say "Installing the coding agent Pi (@earendil-works/pi-coding-agent@1)..."
  npm install -g @earendil-works/pi-coding-agent@1 </dev/null && return 0
  PI_MISSING=yes
}

direct_compose_file() {
  cat <<YAML
# Written by Chaski's install.sh: what the Chaski in this folder uses.
name: $PROJECT
services:
YAML
  if [ -n "$db_port" ]; then cat <<YAML; fi
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: chaski
      POSTGRES_PASSWORD: chaski
      POSTGRES_DB: chaski
    ports:
      - "127.0.0.1:$db_port:5432"
    volumes:
      - pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U chaski -d chaski"]
      interval: 3s
      timeout: 3s
      retries: 20
YAML
  if desktop_on; then
    desktop_service
    cat <<YAML
      DESKTOP_UID: "$(id -u)"
    ports:
      - "127.0.0.1:\${DESKTOP_PORT:-9000}:9000"
      - "\${DESKTOP_BIND:-127.0.0.1}:\${DESKTOP_VIEW_PORT:-6080}:6080"
    volumes:
      - ./projects:/projects
      - desktop_home:/home/user
    networks: [desktop] # not the one of PostgreSQL

networks:
  desktop:
YAML
  fi
  printf '\nvolumes:\n'
  if [ -n "$db_port" ]; then echo "  pgdata:"; fi
  if desktop_on; then echo "  desktop_home:"; fi
}

# choose_database sets DATABASE, and says whether PostgreSQL is to be started in Docker.
choose_database() {
  DATABASE="${CHASKI_DATABASE_URL:-}"
  DB_IN_DOCKER=no
  if [ -z "$DATABASE" ]; then
    if docker_works; then
      DB_IN_DOCKER=yes
      say "PostgreSQL will run in Docker. (Set CHASKI_DATABASE_URL to use your own.)"
      return
    fi
    [ "$TTY" = yes ] || die "Chaski needs PostgreSQL, and Docker is not available to run it. Set CHASKI_DATABASE_URL, as in postgres://user:password@localhost:5432/chaski"
    say "Chaski needs a PostgreSQL database, and Docker is not available to run one."
    while [ -z "$DATABASE" ]; do ask "Its address, as in postgres://user:password@localhost:5432/chaski:" ""; DATABASE="$REPLY"; done
  fi
  case "$DATABASE" in postgres://*|postgresql://*) ;; *) die "the database address must start with postgres://" ;; esac
}

install_direct() {
  say ""
  say "The agent will run commands on this machine, with your rights. Approval rules catch"
  say "mistakes, but they are not a sandbox. Do this only inside a virtual machine."
  check_requirements
  data="$DIR/data"
  TOKEN=""
  PI_MISSING=no
  if [ -z "$INSTALLED" ]; then
    choose_network
    choose_database
  fi
  choose_desktop
  if [ "$ADD_DESKTOP" = yes ] && [ -f "$DIR/docker-compose.yml" ] && ! sed -n 1p "$DIR/docker-compose.yml" | grep -q "^# Written by Chaski's install.sh"; then
    die "$DIR/docker-compose.yml is not from this script, so the desktop cannot be added to it."
  fi
  if [ "$ADD_DESKTOP" = yes ] || desktop_on || { [ -z "$INSTALLED" ] && [ "$DB_IN_DOCKER" = yes ]; }; then
    choose_project
    unset COMPOSE_PROJECT_NAME COMPOSE_FILE COMPOSE_PROFILES COMPOSE_ENV_FILES
    unset DESKTOP_URL DESKTOP_VIEW_URL DESKTOP_TOKEN DESKTOP_BIND DESKTOP_PORT DESKTOP_VIEW_PORT DESKTOP_SIZE
  fi
  install_binary
  install_pi
  if [ -z "$INSTALLED" ]; then
    mkdir -p "$data"
    if [ "$DB_IN_DOCKER" = yes ]; then
      db_port="$(free_port 5432)"
      write_compose_file direct_compose_file
      say "Starting PostgreSQL on port $db_port..."
      if ! compose up -d --wait --quiet-pull postgres; then
        rm -f "$DIR/docker-compose.yml"
        rmdir "$data" "$DIR" 2>/dev/null || true
        die "Docker could not start PostgreSQL. Run this script again to retry."
      fi
      DATABASE="postgres://chaski:chaski@localhost:$db_port/chaski?sslmode=disable"
    fi
    TOKEN="$(new_secret)"
    (
      umask 077
      cat >"$data/.env" <<ENV
# Settings of this Chaski installation. Restart Chaski after a change.
DATABASE_URL=$DATABASE
# Asked for when you open Chaski in a browser.
AUTH_TOKEN=$TOKEN
# 127.0.0.1 is this machine only; 0.0.0.0 lets other machines connect.
CHASKI_LISTEN_ADDR=$BIND:$PORT

# Optional: Discord bridge, web search, and web reading.
DISCORD_BOT_TOKEN=
DISCORD_CHANNEL_ID=
SEARXNG_URL=
FIRECRAWL_URL=
FIRECRAWL_API_KEY=
ENV
    )
  fi
  listen="$(env_value "$data/.env" CHASKI_LISTEN_ADDR)"
  listen="${listen:-127.0.0.1:8085}"
  PORT="${listen##*:}"
  BIND="${listen%:*}"
  if [ "$ADD_DESKTOP" = yes ]; then
    tools_port="$(free_port 9000)"
    save_desktop "$data/.env" "http://127.0.0.1:$tools_port"
    set_env "$DIR/.env" DESKTOP_PORT "$tools_port"
  fi
  PLUGIN=no
  if desktop_on; then
    db_port="$(sed -n 's/.*"127\.0\.0\.1:\([0-9]*\):5432".*/\1/p' "$DIR/docker-compose.yml" 2>/dev/null || true)"
    mkdir -p "$DIR/projects"
    write_compose_file direct_compose_file
    if [ "$ADD_DESKTOP" = yes ] && "$BIN" plugin install -home "$data" desktop >/dev/null 2>&1; then PLUGIN=yes; fi
  fi

  if ! have agent-browser; then
    say "Optional, for the browser tool: npm install -g agent-browser && agent-browser install"
  fi
  if [ "$PI_MISSING" = yes ]; then
    finish "$(web_address "$BIND" "$PORT")" "$data/.env"
    start_desktop
    die "Chaski is installed but cannot start yet: Pi could not be installed.
Run: npm install -g @earendil-works/pi-coding-agent@1
Then start Chaski with: $BIN --home $data"
  fi
  say ""
  if [ -n "$INSTALLED" ]; then
    say "Chaski is upgraded. If it is running, restart it."
  else
    say "Chaski is ready."
  fi
  finish "$(web_address "$BIND" "$PORT")" "$data/.env"
  start_desktop
  say "Start it with: $BIN --home $data"
  # An upgraded Chaski may still be running, perhaps as a service.
  if [ -n "$INSTALLED" ] || { [ "$TTY" = no ] && [ -z "${CHASKI_START:-}" ]; }; then return 0; fi
  if yes_no "Start it now, in this terminal? Ctrl+C stops it." yes "${CHASKI_START:-}" CHASKI_START; then
    unset AUTH_TOKEN DATABASE_URL CHASKI_LISTEN_ADDR
    exec "$BIN" --home "$data" </dev/null
  fi
}

main() {
  REPO="${CHASKI_REPO:-hnasheralneam/chaski}"
  VERSION="${CHASKI_VERSION:-latest}"
  for c in uname mktemp od sed awk; do have "$c" || die "required command not found: $c"; done
  have curl || have wget || die "curl or wget is required"
  choose_folder
  choose_mode
  case "$MODE" in container) install_container ;; direct) install_direct ;; esac
}

# Everything is in functions, so that a download that was cut off runs nothing.
main "$@"
exit
