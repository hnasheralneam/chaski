# syntax=docker/dockerfile:1
# A full XFCE desktop for Chaski to work on, with a live view for its Desktop plugin. Build it from the repository root:
#   docker build -f desktop/Dockerfile -t chaski-desktop:local .

FROM debian:trixie-slim AS desktop
# Packages are cached between builds, so one that was cut off goes on where it stopped.
# Cache mounts are scoped per architecture: without this, the amd64 and arm64 builds of
# the same RUN step contend for the same cache directory and apt-get fails on its lock.
# TARGETARCH is buildx-provided (linux/amd64 -> amd64, linux/arm64 -> arm64).
ARG TARGETARCH
RUN --mount=type=cache,target=/var/cache/apt/archives,sharing=locked,id=apt-arch-${TARGETARCH} \
    --mount=type=cache,target=/var/lib/apt/lists,sharing=locked,id=apt-lists-${TARGETARCH} \
    printf 'Acquire::Retries "5";\nAcquire::http::Timeout "20";\n' >/etc/apt/apt.conf.d/80-retries \
    && apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      xfce4-session xfwm4 xfce4-panel xfdesktop4 xfce4-settings xfce4-terminal thunar mousepad \
      tigervnc-standalone-server dbus dbus-x11 x11-xserver-utils xauth xdotool xclip scrot \
      adwaita-icon-theme fonts-dejavu-core fonts-noto-color-emoji \
      firefox-esr acl bash ca-certificates curl git less procps sudo tini unzip
RUN useradd --create-home --uid 1000 --shell /bin/bash user \
    && echo 'user ALL=(ALL) NOPASSWD:ALL' >/etc/sudoers.d/user && chmod 440 /etc/sudoers.d/user \
    && mkdir /projects && chown user:user /projects

FROM golang:1.27-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/chaski-desktop ./cmd/chaski-desktop
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chaski-desktop ./cmd/chaski-desktop

FROM desktop
COPY --from=server /chaski-desktop /usr/local/bin/chaski-desktop
COPY --chmod=755 desktop/start.sh /usr/local/bin/start-desktop
ENV LANG=C.UTF-8
WORKDIR /projects
# 9000: tools for the agent, 6080: the live view
EXPOSE 9000 6080
HEALTHCHECK --interval=5s --timeout=3s --start-period=30s CMD curl -fsS http://127.0.0.1:9000/health || exit 1
ENTRYPOINT ["tini", "--", "start-desktop"]
