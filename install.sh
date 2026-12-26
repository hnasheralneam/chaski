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
#   CHASKI_CHANNEL       release or git (main image)
#   CHASKI_UPDATE_CHECKS yes (default) or no
#   CHASKI_AUTO_PATCH    yes or no (default)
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
  desktop_tag="${VERSION#v}"
  if [ "$channel" = git ]; then desktop_tag=latest; fi
  DESKTOP_IMAGE="${CHASKI_DESKTOP_IMAGE:-ghcr.io/$REPO-desktop:$desktop_tag}"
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
    image: \${CHASKI_PATCH_IMAGE:-$IMAGE}
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      CHASKI_CHANNEL: "\${CHASKI_CHANNEL:-release}"
      CHASKI_UPDATE_CHECKS: "\${CHASKI_UPDATE_CHECKS:-yes}"
      CHASKI_PIN: "\${CHASKI_PIN:-}"
      CHASKI_AUTO_PATCH: "\${CHASKI_AUTO_PATCH:-no}"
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
  save_updates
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
  setup_updates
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
  if [ "$channel" = git ]; then
    say "Building Chaski from main..."
    git clone --depth 1 --branch main "https://github.com/$REPO.git" "$TMP_DIR/source" </dev/null
    (
      cd "$TMP_DIR/source"
      revision="$(git rev-parse HEAD)"
      (cd web && npm ci && npm run build)
      go build -trimpath -ldflags "-X main.version=$revision" -o "$TMP_DIR/chaski" ./cmd/chaski
    )
  else
    download_binary
  fi
  install_download
}

download_binary() {
  say "Downloading $base/$asset..."
  fetch "$base/$asset" "$TMP_DIR/chaski" || die "the download failed"
  fetch "$base/SHA256SUMS" "$TMP_DIR/SHA256SUMS" || die "the download of the checksums failed"
  want="$(awk -v f="$asset" '$2 == f { print $1 }' "$TMP_DIR/SHA256SUMS")"
  if have sha256sum; then got="$(sha256sum "$TMP_DIR/chaski" | cut -d ' ' -f 1)"; else got="$(shasum -a 256 "$TMP_DIR/chaski" | cut -d ' ' -f 1)"; fi
  if [ -z "$want" ] || [ "$want" != "$got" ]; then die "the download does not match its published checksum"; fi
}

install_download() {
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
  save_updates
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
  setup_updates
  if [ -f "$units/$unit.service" ]; then
    say "Chaski runs under systemctl --user status $unit.service"
    return 0
  fi
  say "Start it with: $BIN --home $data"
  # An upgraded Chaski may still be running, perhaps as a service.
  if [ -n "$INSTALLED" ] || { [ "$TTY" = no ] && [ -z "${CHASKI_START:-}" ]; }; then return 0; fi
  if yes_no "Start it now, in this terminal? Ctrl+C stops it." yes "${CHASKI_START:-}" CHASKI_START; then
    unset AUTH_TOKEN DATABASE_URL CHASKI_LISTEN_ADDR
    exec "$BIN" --home "$data" </dev/null
  fi
}

choose_updates() {
  settings="$DIR/.env"
  if [ "$MODE" = direct ]; then settings="$DIR/data/.env"; fi
  channel="${CHASKI_CHANNEL:-$(env_value "$settings" CHASKI_CHANNEL)}"
  if [ -z "$channel" ] && [ "$TTY" = yes ] && [ -z "${CHASKI_VERSION:-}${CHASKI_IMAGE:-}${CHASKI_DOWNLOAD_URL:-}" ]; then
    ask "Update channel (release or git)" release
    channel="$REPLY"
  fi
  channel="${channel:-release}"
  if [ "$VERSION" = main ]; then channel=git; fi
  if [ -n "${CHASKI_VERSION:-}" ] && [ "$VERSION" != main ] && [ -z "${CHASKI_CHANNEL:-}" ]; then
    channel=release
  fi
  case "$channel" in
    release) ;;
    git)
      [ "$VERSION" = latest ] || [ "$VERSION" = main ] || die "A release pin requires CHASKI_CHANNEL=release."
      if [ "$MODE" = direct ]; then
        for tool in git go npm; do have "$tool" || die "Direct Git builds require $tool."; done
      fi
      VERSION=main ;;
    *) die "CHASKI_CHANNEL must be release or git" ;;
  esac
  pin="$(env_value "$settings" CHASKI_PIN)"
  if [ "$channel" = git ]; then
    pin=""
  elif [ -n "${CHASKI_VERSION:-}" ]; then
    pin=""
    if [ "$VERSION" != latest ] && [ "$VERSION" != main ]; then pin="$VERSION"; fi
  elif [ -n "$pin" ] && [ "$channel" = release ]; then
    VERSION="$pin"
  fi
  case "$pin" in *[!a-zA-Z0-9._-]*) die "Invalid CHASKI_VERSION." ;; esac
  checks=no
  check_choice="${CHASKI_UPDATE_CHECKS:-$(env_value "$settings" CHASKI_UPDATE_CHECKS)}"
  if [ -n "${CHASKI_IMAGE:-}${CHASKI_DOWNLOAD_URL:-}" ]; then check_choice="${check_choice:-yes}"; fi
  if yes_no "Check for Chaski updates daily?" yes "$check_choice" CHASKI_UPDATE_CHECKS; then checks=yes; fi
  auto=no
  unit="chaski-$(printf '%s' "$DIR" | cksum | cut -d ' ' -f1)"
  units="${XDG_CONFIG_HOME:-${HOME:-$DIR}/.config}/systemd/user"
  if [ "$MODE" = direct ] && [ -f "$DIR/.chaski-bin-dir" ]; then
    CHASKI_INSTALL_DIR="${CHASKI_INSTALL_DIR:-$(cat "$DIR/.chaski-bin-dir")}"
  fi
  if [ "$checks" = yes ] && [ "$channel" = release ] && [ -z "$pin" ] &&
     [ "$REPO" = hnasheralneam/chaski ] && [ -z "${CHASKI_IMAGE:-}${CHASKI_DOWNLOAD_URL:-}" ] &&
     [ "$(uname -s)" = Linux ] && have systemctl && systemctl --user show-environment >/dev/null 2>&1; then
    if yes_no "Automatically install patches and restart Chaski using systemd?" no "${CHASKI_AUTO_PATCH:-$(env_value "$settings" CHASKI_AUTO_PATCH)}" CHASKI_AUTO_PATCH; then
      auto=yes
      have flock && have curl || die "Automatic patches require flock and curl."
      if [ "$MODE" = direct ]; then have sha256sum || die "Direct patches require sha256sum."; fi
      case "$DIR:$PATH" in *[\"\'\%\\]* ) die "Use simple installation and PATH names for systemd." ;; esac
      if [ "$MODE" = direct ]; then
        CHASKI_INSTALL_DIR="${CHASKI_INSTALL_DIR:-$DIR/bin}"
        mkdir -p "$CHASKI_INSTALL_DIR"
        [ -w "$CHASKI_INSTALL_DIR" ] || die "Automatic patches require a writable CHASKI_INSTALL_DIR."
      fi
    fi
  elif [ "${CHASKI_AUTO_PATCH:-no}" = yes ]; then
    die "Automatic patches require an unpinned official release, checks enabled and a Linux systemd user session."
  fi
  if [ -f "$units/$unit-patch.timer" ]; then
    exec 8>"$DIR/.patch.lock"
    flock -n 8 || die "A patch is in progress. Rerun the installer after it finishes."
    if [ "$auto" = no ]; then systemctl --user disable --now "$unit-patch.timer"; fi
  fi
}

save_updates() {
  # Leave legacy .env files alone when all defaults apply.
  if [ -n "$INSTALLED" ] && [ "$channel" = release ] && [ "$auto" = no ] &&
     [ "$checks" = yes ] && [ -z "$pin" ] &&
     ! grep -Eq '^CHASKI_(CHANNEL|UPDATE_CHECKS|AUTO_PATCH|PIN)=' "$settings"; then
    return 0
  fi
  set_env "$settings" CHASKI_CHANNEL "$channel"
  set_env "$settings" CHASKI_PIN "$pin"
  set_env "$settings" CHASKI_UPDATE_CHECKS "$checks"
  set_env "$settings" CHASKI_AUTO_PATCH "$auto"
  unset CHASKI_CHANNEL CHASKI_PIN CHASKI_UPDATE_CHECKS CHASKI_AUTO_PATCH CHASKI_PATCH_IMAGE
  if [ "$MODE" = container ] && grep -q '^CHASKI_PATCH_IMAGE=' "$settings"; then
    set_env "$settings" CHASKI_PATCH_IMAGE ""
  fi
}

setup_updates() {
  if [ "$auto" = no ] && { [ "$MODE" != direct ] || [ ! -f "$units/$unit.service" ]; }; then
    return 0
  fi
  mkdir -p "$units"
  host="$BIND"
  case "$host" in 0.0.0.0|'[::]'|'') host=127.0.0.1 ;; esac
  if [ "$MODE" = direct ]; then
    case "$BIN" in *[\"\'\%\\]* ) die "Use a simple binary path for systemd." ;; esac
    printf '%s\n' "${BIN%/*}" >"$DIR/.chaski-bin-dir"
    cat >"$units/$unit.service" <<UNIT
[Service]
WorkingDirectory=$DIR
Environment="PATH=$PATH"
ExecStart="$BIN" --home "$DIR/data"
Restart=on-failure

[Install]
WantedBy=default.target
UNIT
  fi
  if [ "$auto" = no ]; then
    systemctl --user daemon-reload
    systemctl --user restart "$unit.service"
    return 0
  fi
  cat >"$units/$unit-patch.service" <<UNIT
[Service]
Type=oneshot
WorkingDirectory=$DIR
Environment="PATH=$PATH"
ExecStart=/bin/sh .chaski-patch "$MODE" "$unit" "http://$host:$PORT/api/auth/status" "${BIN:-}"
TimeoutStartSec=20min
UNIT
  cat >"$units/$unit-patch.timer" <<UNIT
[Timer]
OnCalendar=*-*-* 04:00:00
RandomizedDelaySec=45m
Persistent=true

[Install]
WantedBy=timers.target
UNIT
  cat >"$DIR/.chaski-patch" <<'PATCH'
#!/bin/sh
set -eu
mode=$1
unit=$2
url=$3
bin=$4
exec 9>.patch.lock
flock -n 9 || exit 0
settings=.env
if [ "$mode" = direct ]; then settings=data/.env; fi
grep -qx CHASKI_AUTO_PATCH=yes "$settings" || exit 0
grep -qx CHASKI_CHANNEL=release "$settings" || exit 0
grep -qx CHASKI_UPDATE_CHECKS=yes "$settings" || exit 0
grep -qx CHASKI_PIN= "$settings" || exit 0

report() {
  message="$(date -u +%FT%TZ) $*"
  echo "$message"
  if [ "$mode" = direct ]; then
    echo "$message" >data/.update-result
  else
    echo "$message" | docker compose exec -T chaski sh -c 'cat >/data/.update-result'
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
    mv -f "$bin.previous" "$bin" && systemctl --user reset-failed "$unit.service" && systemctl --user restart "$unit.service"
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
  exit 1
}
tmp="$(mktemp -d)"
trap finish_patch EXIT
trap 'exit 1' INT TERM
if [ "$mode" = direct ]; then
  systemctl --user is-active --quiet "$unit.service"
  tag="$("$bin" --latest-patch)"
else
  tag="$(docker compose exec -T chaski chaski --latest-patch)"
fi
if [ -z "$tag" ]; then
  trap - EXIT
  rm -rf "$tmp"
  exit 0
fi
echo "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'
if [ "$mode" = direct ]; then
  case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) exit 1 ;; esac
  asset="chaski-linux-$arch"
  base="https://github.com/hnasheralneam/chaski/releases/download/$tag"
  curl -fsSL "$base/$asset" -o "$tmp/$asset"
  curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS"
  want="$(awk -v f="$asset" '$2 == f {print $1}' "$tmp/SHA256SUMS")"
  got="$(sha256sum "$tmp/$asset" | cut -d ' ' -f1)"
  [ -n "$want" ] && [ "$want" = "$got" ] || exit 1
  chmod 755 "$tmp/$asset"
  [ "$("$tmp/$asset" --version)" = "chaski $tag" ]
  staged="$(mktemp "$bin.XXXXXX")"
  cp "$tmp/$asset" "$staged"
  chmod 755 "$staged"
  ln -f "$bin" "$bin.previous"
  rollback=yes
  mv -f "$staged" "$bin"
  systemctl --user restart "$unit.service"
else
  image="ghcr.io/hnasheralneam/chaski:${tag#v}"
  docker pull "$image"
  digest="$(docker image inspect --format '{{index .RepoDigests 0}}' "$image")"
  case "$digest" in ghcr.io/hnasheralneam/chaski@sha256:*) ;; *) exit 1 ;; esac
  [ "$(docker run --rm "$digest" --version)" = "chaski $tag" ]
  old_id="$(docker inspect --format '{{.Image}}' "$(docker compose ps -q chaski)")"
  old="$(docker image inspect --format '{{index .RepoDigests 0}}' "$old_id")"
  case "$old" in ghcr.io/*/chaski@sha256:*) ;; *) exit 1 ;; esac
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
  [ "$(docker compose exec -T chaski chaski --version)" = "chaski $tag" ]
fi
ready
rollback=no
trap - EXIT INT TERM
rm -rf "$tmp"
report "Installed $tag."
PATCH
  systemctl --user daemon-reload
  if [ "$MODE" = direct ]; then
    systemctl --user enable "$unit.service"
    systemctl --user restart "$unit.service"
  fi
  systemctl --user enable --now "$unit-patch.timer"
  say "Automatic patches enabled. Check with systemctl --user status $unit-patch.timer"
}

main() {
  REPO="${CHASKI_REPO:-hnasheralneam/chaski}"
  VERSION="${CHASKI_VERSION:-latest}"
  for c in uname mktemp od sed awk; do have "$c" || die "required command not found: $c"; done
  have curl || have wget || die "curl or wget is required"
  choose_folder
  choose_mode
  choose_updates
  case "$MODE" in container) install_container ;; direct) install_direct ;; esac
}

# Everything is in functions, so that a download that was cut off runs nothing.
main "$@"
exit
