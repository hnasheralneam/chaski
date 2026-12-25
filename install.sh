#!/usr/bin/env sh
set -eu

# Override with your GitHub repository ("owner/repo") before hosting, or pass via env:
#   curl -fsSL https://raw.githubusercontent.com/hnasheralneam/chaski/main/install.sh | sh
REPO="${CHASKI_REPO:-hnasheralneam/chaski}"
VERSION="${CHASKI_VERSION:-latest}"
INSTALL_DIR="${CHASKI_INSTALL_DIR:-/usr/local/bin}"

if [ -z "$REPO" ]; then
  echo "error: CHASKI_REPO is not set. Set CHASKI_REPO=owner/repo or edit REPO in install.sh." >&2
  exit 1
fi

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "error: required command not found: $1" >&2
    exit 1
  fi
}

need_cmd uname
need_cmd mktemp
need_cmd chmod
need_cmd mv

if command -v curl >/dev/null 2>&1; then
  DOWNLOADER="curl"
elif command -v wget >/dev/null 2>&1; then
  DOWNLOADER="wget"
else
  echo "error: curl or wget is required" >&2
  exit 1
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  linux|darwin) ;;
  *)
    echo "error: unsupported OS: $OS" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "error: unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

ASSET="chaski-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
else
  URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM
TMP_BIN="${TMP_DIR}/chaski"

echo "Downloading ${URL}..."
if [ "$DOWNLOADER" = "curl" ]; then
  curl -fsSL "$URL" -o "$TMP_BIN"
else
  wget -qO "$TMP_BIN" "$URL"
fi

echo "Checking the download..."
if [ "$DOWNLOADER" = "curl" ]; then
  curl -fsSL "${URL%/*}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS"
else
  wget -qO "${TMP_DIR}/SHA256SUMS" "${URL%/*}/SHA256SUMS"
fi
WANT="$(awk -v f="$ASSET" '$2 == f { print $1 }' "${TMP_DIR}/SHA256SUMS")"
if command -v sha256sum >/dev/null 2>&1; then
  GOT="$(sha256sum "$TMP_BIN" | cut -d ' ' -f 1)"
else
  GOT="$(shasum -a 256 "$TMP_BIN" | cut -d ' ' -f 1)"
fi
if [ -z "$WANT" ] || [ "$WANT" != "$GOT" ]; then
  echo "error: the download does not match its published checksum" >&2
  exit 1
fi

chmod +x "$TMP_BIN"

if [ ! -d "$INSTALL_DIR" ]; then
  mkdir -p "$INSTALL_DIR" 2>/dev/null || { command -v sudo >/dev/null 2>&1 && sudo mkdir -p "$INSTALL_DIR"; } || true
fi

if [ -w "$INSTALL_DIR" ]; then
  mv "$TMP_BIN" "${INSTALL_DIR}/chaski"
elif command -v sudo >/dev/null 2>&1; then
  sudo mv "$TMP_BIN" "${INSTALL_DIR}/chaski"
else
  WANTED_DIR="$INSTALL_DIR"
  FALLBACK_DIR="${HOME}/.local/bin"
  mkdir -p "$FALLBACK_DIR"
  mv "$TMP_BIN" "${FALLBACK_DIR}/chaski"
  INSTALL_DIR="$FALLBACK_DIR"
  echo "note: ${INSTALL_DIR} was used because ${WANTED_DIR} is not writable and sudo is unavailable."
fi

echo "Installed chaski to ${INSTALL_DIR}/chaski"

if command -v pi >/dev/null 2>&1; then
  echo "Found pi: $(command -v pi)"
elif command -v npm >/dev/null 2>&1; then
  echo "Installing core component pi (@earendil-works/pi-coding-agent@1)..."
  if ! npm install -g @earendil-works/pi-coding-agent@1; then
    echo "warning: failed to install @earendil-works/pi-coding-agent@1 automatically. Install it with: npm install -g @earendil-works/pi-coding-agent@1" >&2
  fi
else
  echo "warning: pi is a core component of Chaski, but neither 'pi' nor 'npm' was found." >&2
  echo "Install Node.js and run: npm install -g @earendil-works/pi-coding-agent@1" >&2
fi

if ! command -v agent-browser >/dev/null 2>&1; then
  echo "Optional: for the browser tool, run: npm install -g agent-browser && agent-browser install"
fi

echo "Chaski runs commands on the machine it is on. Run it in a VM, or in a container if you have none."
echo "Start PostgreSQL, then run: chaski --home ./data"
echo "Then open http://localhost:8085 and add a model on the Settings page."
