#!/usr/bin/env bash
# ==============================================================================
#  Streamly installer
#
#  Installs (or upgrades) Streamly as a systemd service from a GitHub release:
#  checks the system, installs what is missing (FFmpeg, fonts), picks a free
#  port, generates the keys, creates the admin account and starts the service.
#
#    curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | sudo bash
#    sudo bash install.sh --domain streamly.example.com --email you@example.com
#    sudo bash install.sh --help
#
#  A remote streaming server (agent) for an existing panel, in one line — copy
#  it from the panel (Servers → Add server):
#    curl -fsSL …/install.sh | sudo bash -s -- --agent --server URL --token TOKEN
# ==============================================================================
set -Eeuo pipefail

REPO="${STREAMLY_REPO:-MrAhmedElkady/streamly}"
VERSION="${STREAMLY_VERSION:-latest}"
GITHUB_TOKEN="${STREAMLY_GITHUB_TOKEN:-${GITHUB_TOKEN:-}}"

INSTALL_DIR="/opt/streamly"
CONFIG_DIR="/etc/streamly"
DATA_DIR="/var/lib/streamly"
ENV_FILE="$CONFIG_DIR/streamly.env"
CRED_FILE="$CONFIG_DIR/credentials.txt"
SERVICE_FILE="/etc/systemd/system/streamly.service"
SERVICE_USER="streamly"
LOG_FILE="/var/log/streamly-install.log"

PORT=""
DOMAIN=""
ADMIN_EMAIL=""
ARCHIVE=""
ASSUME_YES=false
VERBOSE=false
MODE="install"   # install | upgrade | reconfigure | uninstall
NO_DOMAIN=false  # --no-domain: stop serving HTTPS on a domain (reconfigure)
PURGE=false
SKIP_DEPS=false
FAILED_SHOWN=false
REUSE_CONFIG=false  # reinstalling after --uninstall (without --purge): keep keys and data
AGENT=false        # --agent: install the streaming-server agent, not the panel
AGENT_SERVER=""
AGENT_TOKEN=""
AGENT_NAME=""
AGENT_DIR="/opt/streamly-agent"
AGENT_DATA="/var/lib/streamly-agent"
AGENT_CONFIG="$AGENT_DATA/config.json"
AGENT_SERVICE="/etc/systemd/system/streamly-agent.service"
BIN_NAME="streamly"  # the binary download_release unpacks
ORIGINAL_ARGS=("$@")   # kept for the sudo re-exec; the loop below consumes "$@"

RED=$'\033[0;31m'; GREEN=$'\033[0;32m'; YELLOW=$'\033[1;33m'; BLUE=$'\033[0;34m'
CYAN=$'\033[0;36m'; BOLD=$'\033[1m'; DIM=$'\033[2m'; NC=$'\033[0m'
if [ ! -t 1 ]; then RED=; GREEN=; YELLOW=; BLUE=; CYAN=; BOLD=; DIM=; NC=; fi

usage() {
	cat <<EOF
${BOLD}Streamly installer${NC}

Usage: sudo bash install.sh [options]

  --domain NAME        Serve on https://NAME through Caddy (automatic TLS).
                       Needs a DNS A/AAAA record pointing here and ports 80/443.
  --port N             Port Streamly listens on (default 3000, or the next free one).
  --email ADDRESS      Admin account email (asked when omitted).
  --version vX.Y.Z     Release to install (default: latest).
  --archive FILE       Install from a local streamly-linux-<arch>.tar.gz (offline / CI).
  --upgrade            Upgrade an existing install (also chosen automatically).
  --reconfigure        Change the domain (HTTPS) or port of an existing install;
                       rolls back if Streamly doesn't come back healthy.
  --no-domain          With --reconfigure: stop using a domain; serve http://IP:PORT.
  --uninstall          Remove the service and binary; keeps data and config.
  --purge              With --uninstall: also delete ${DATA_DIR} and ${CONFIG_DIR}.
  --skip-deps          Do not install packages; only check them.

Remote streaming server (agent) for an existing panel:
  --agent              Install the Streamly agent instead of the panel. Copy the
                       whole command from the panel: Servers → Add server.
  --server URL         The panel's address, e.g. http://203.0.113.10:3000.
  --token TOKEN        Enrollment token from Servers → Add server (single use).
  --name NAME          Name shown in the panel (default: this machine's hostname).
  --agent --upgrade    Update the agent (the panel can also do it: Servers → Update).
  --agent --uninstall  Remove the agent (--purge also forgets its identity).
  -y, --yes            Do not ask questions; use defaults.
  -v, --verbose        Show every command's output.
  -h, --help           This help.

Environment:
  STREAMLY_GITHUB_TOKEN  Token with read access, for a private repository.
  STREAMLY_REPO          owner/name of the repository (default ${REPO}).
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
		--domain) DOMAIN="${2:-}"; shift ;;
		--domain=*) DOMAIN="${1#*=}" ;;
		--port) PORT="${2:-}"; shift ;;
		--port=*) PORT="${1#*=}" ;;
		--email) ADMIN_EMAIL="${2:-}"; shift ;;
		--email=*) ADMIN_EMAIL="${1#*=}" ;;
		--version) VERSION="${2:-}"; shift ;;
		--version=*) VERSION="${1#*=}" ;;
		--archive) ARCHIVE="${2:-}"; shift ;;
		--archive=*) ARCHIVE="${1#*=}" ;;
		--agent) AGENT=true ;;
		--server) AGENT_SERVER="${2:-}"; shift ;;
		--server=*) AGENT_SERVER="${1#*=}" ;;
		--token) AGENT_TOKEN="${2:-}"; shift ;;
		--token=*) AGENT_TOKEN="${1#*=}" ;;
		--name) AGENT_NAME="${2:-}"; shift ;;
		--name=*) AGENT_NAME="${1#*=}" ;;
		--upgrade) MODE="upgrade" ;;
		--reconfigure) MODE="reconfigure" ;;
		--no-domain) NO_DOMAIN=true ;;
		--uninstall) MODE="uninstall" ;;
		--purge) PURGE=true ;;
		--skip-deps) SKIP_DEPS=true ;;
		-y|--yes) ASSUME_YES=true ;;
		-v|--verbose) VERBOSE=true ;;
		-h|--help) usage; exit 0 ;;
		*) echo "Unknown option: $1 (see --help)" >&2; exit 2 ;;
	esac
	shift
done

# ------------------------------------------------------------------------------
# Output helpers
# ------------------------------------------------------------------------------
STEP=0
step()  { STEP=$((STEP + 1)); printf '\n%s[%d]%s %s%s%s\n' "$BLUE" "$STEP" "$NC" "$BOLD" "$*" "$NC"; }
ok()    { printf '  %s✓%s %s\n' "$GREEN" "$NC" "$*"; }
info()  { printf '  %s•%s %s\n' "$CYAN" "$NC" "$*"; }
warn()  { printf '  %s!%s %s\n' "$YELLOW" "$NC" "$*"; }
fail()  { printf '\n%s✗ %s%s\n' "$RED" "$*" "$NC" >&2; FAILED_SHOWN=true; exit 1; }

# run "description" cmd...: runs a command, logs its output, shows it with -v.
run() {
	local desc="$1" rc=0; shift
	echo "+ $*" >>"$LOG_FILE"
	if $VERBOSE; then
		"$@" 2>&1 | tee -a "$LOG_FILE" || rc=${PIPESTATUS[0]}
	else
		"$@" >>"$LOG_FILE" 2>&1 || rc=$?
	fi
	[ "$rc" -eq 0 ] || fail "$desc failed (exit $rc)."
}

# Read answers from the terminal even when the script itself comes from a pipe.
ask() {
	local prompt="$1" default="${2:-}" answer=""
	if $ASSUME_YES || [ ! -r /dev/tty ]; then
		printf '%s' "$default"; return
	fi
	if [ -n "$default" ]; then
		printf '  %s?%s %s [%s]: ' "$CYAN" "$NC" "$prompt" "$default" >/dev/tty
	else
		printf '  %s?%s %s: ' "$CYAN" "$NC" "$prompt" >/dev/tty
	fi
	IFS= read -r answer </dev/tty || true
	printf '%s' "${answer:-$default}"
}

confirm() {
	local answer
	answer=$(ask "$1 (y/n)" "${2:-y}")
	case "$answer" in [yY]*) return 0 ;; *) return 1 ;; esac
}


valid_domain() { # a hostname with at least one dot: lowercase letters, digits, hyphens
	[[ "$1" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]] && [ "${#1}" -le 253 ]
}

# ------------------------------------------------------------------------------
# Root / sudo
# ------------------------------------------------------------------------------
become_root() {
	[ "$(id -u)" -eq 0 ] && return
	command -v sudo >/dev/null 2>&1 || {
		echo "Streamly must be installed as root. Run this as root, or install sudo." >&2; exit 1
	}
	echo "${DIM}Not running as root; continuing with sudo…${NC}"
	if [ -f "${BASH_SOURCE[0]:-}" ] && [ -r "${BASH_SOURCE[0]}" ]; then
		exec sudo -E bash "${BASH_SOURCE[0]}" "${ORIGINAL_ARGS[@]}"
	fi
	# Piped (curl | bash): fetch the script again into a file, then re-run it.
	local self
	self=$(mktemp /tmp/streamly-install.XXXXXX.sh)
	curl -fsSL "https://github.com/${REPO}/releases/latest/download/install.sh" -o "$self" \
		|| { echo "Could not download the installer again for sudo. Run: curl … | sudo bash" >&2; exit 1; }
	exec sudo -E bash "$self" "${ORIGINAL_ARGS[@]}"
}

# ------------------------------------------------------------------------------
# System checks
# ------------------------------------------------------------------------------
OS_ID=""; OS_LIKE=""; OS_NAME=""; OS_VERSION=""; ARCH=""; PKG=""

detect_system() {
	step "Checking the system"
	[ "$(uname -s)" = "Linux" ] || fail "Streamly runs on Linux only (found $(uname -s))."

	if [ -r /etc/os-release ]; then
		# Read it in a subshell: os-release defines VERSION, NAME, ID… which
		# would overwrite the installer's own variables.
		# shellcheck disable=SC1091
		IFS='|' read -r OS_ID OS_LIKE OS_NAME OS_VERSION < <(. /etc/os-release; echo "${ID:-}|${ID_LIKE:-}|${PRETTY_NAME:-${ID:-}}|${VERSION_ID:-}")
	fi
	ok "OS: ${OS_NAME:-unknown}"

	case "$(uname -m)" in
		x86_64|amd64) ARCH="amd64" ;;
		aarch64|arm64) ARCH="arm64" ;;
		*) fail "Unsupported CPU architecture: $(uname -m). Streamly ships amd64 and arm64 builds." ;;
	esac
	ok "Architecture: $ARCH"

	if command -v apt-get >/dev/null; then PKG=apt
	elif command -v dnf >/dev/null; then PKG=dnf
	elif command -v yum >/dev/null; then PKG=yum
	elif command -v pacman >/dev/null; then PKG=pacman
	elif command -v zypper >/dev/null; then PKG=zypper
	else PKG=""; fi
	[ -n "$PKG" ] && ok "Package manager: $PKG" || warn "No supported package manager found; dependencies must already be installed."

	if [ -d /run/systemd/system ] && command -v systemctl >/dev/null; then
		ok "systemd is running"
	else
		if $AGENT; then
			fail "systemd is required to run the agent as a service. In a container without systemd, download streamly-agent and start it from your start script: streamly-agent enroll … once, then streamly-agent run (see the README)."
		fi
		fail "systemd is required to run Streamly as a service. For containers, use the Docker image instead (see the README)."
	fi

	local cores mem_mb disk_mb
	cores=$(nproc 2>/dev/null || echo 1)
	mem_mb=$(awk '/MemTotal/ {printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo 0)
	mkdir -p "$(dirname "$DATA_DIR")"
	disk_mb=$(df -Pm "$(dirname "$DATA_DIR")" | awk 'NR==2 {print $4}')
	ok "CPU cores: $cores"
	if [ "$mem_mb" -lt 900 ]; then warn "RAM: ${mem_mb} MB. 1 GB or more is recommended; each encoding run uses 150–400 MB."; else ok "RAM: ${mem_mb} MB"; fi
	if [ "${disk_mb:-0}" -lt 2048 ]; then warn "Free disk: ${disk_mb} MB. Keep at least 2 GB free for media and logs."; else ok "Free disk: $((disk_mb / 1024)) GB"; fi

	if [ "$MODE" != "uninstall" ] && [ -z "$ARCHIVE" ]; then
		if curl -fsS --max-time 10 -o /dev/null https://api.github.com 2>>"$LOG_FILE"; then
			ok "GitHub is reachable"
		else
			fail "Cannot reach api.github.com. Check DNS/firewall, or use --archive with a downloaded release."
		fi
	fi
}

# ------------------------------------------------------------------------------
# Dependencies
# ------------------------------------------------------------------------------
pkg_install() {
	case "$PKG" in
		apt)    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$@" ;;
		dnf)    dnf install -y "$@" ;;
		yum)    yum install -y "$@" ;;
		pacman) pacman -S --noconfirm --needed "$@" ;;
		zypper) zypper --non-interactive install "$@" ;;
		*)      return 1 ;;
	esac
}

APT_UPDATED=false
pkg_refresh() {
	if [ "$PKG" = apt ] && ! $APT_UPDATED; then run "apt-get update" apt-get update; APT_UPDATED=true; fi
}

# Map a needed command to the package that provides it on this distro.
pkg_for() {
	case "$1:$PKG" in
		ffmpeg:*)       echo ffmpeg ;;
		fc-list:apt)    echo "fontconfig fonts-dejavu-core" ;;
		fc-list:pacman) echo "fontconfig ttf-dejavu" ;;
		fc-list:*)      echo "fontconfig dejavu-sans-fonts" ;;
		curl:*)         echo curl ;;
		tar:*)          echo tar ;;
		ss:apt)         echo iproute2 ;;
		ss:*)           echo iproute ;;
		sha256sum:*)    echo coreutils ;;
		jq:*)           echo jq ;;
		*)              echo "$1" ;;
	esac
}

enable_ffmpeg_repo() {
	# RHEL and its rebuilds ship no FFmpeg: it comes from EPEL + RPM Fusion.
	case "$OS_ID $OS_LIKE" in
		*fedora*) [ "$OS_ID" = fedora ] && return 0 ;;
	esac
	case "$OS_ID $OS_LIKE" in
		*rhel*|*centos*|*rocky*|*almalinux*)
			local major="${OS_VERSION%%.*}"
			info "Enabling EPEL and RPM Fusion (FFmpeg is not in the base repositories)"
			run "Install EPEL" "$PKG" install -y epel-release
			command -v crb >/dev/null && run "Enable CRB" crb enable || true
			run "Install RPM Fusion" "$PKG" install -y \
				"https://mirrors.rpmfusion.org/free/el/rpmfusion-free-release-${major}.noarch.rpm"
			;;
	esac
}

install_dependencies() {
	step "Checking dependencies"
	local need=(curl tar ss sha256sum ffmpeg fc-list)
	[ -n "$GITHUB_TOKEN" ] && [ -z "$ARCHIVE" ] && need+=(jq)
	local missing=()
	for cmd in "${need[@]}"; do
		if command -v "$cmd" >/dev/null 2>&1; then ok "$cmd"; else missing+=("$cmd"); warn "$cmd is missing"; fi
	done
	if ! grep -qi dejavu <<<"$(fc-list 2>/dev/null)"; then
		[[ " ${missing[*]} " == *" fc-list "* ]] || missing+=(fc-list)
		warn "DejaVu fonts are missing (the default overlay font)"
	fi

	if [ ${#missing[@]} -gt 0 ]; then
		$SKIP_DEPS && fail "Missing: ${missing[*]}. Install them, or run without --skip-deps."
		[ -n "$PKG" ] || fail "Missing: ${missing[*]}, and no supported package manager to install them."
		pkg_refresh
		local pkgs=()
		for cmd in "${missing[@]}"; do
			# shellcheck disable=SC2207
			pkgs+=($(pkg_for "$cmd"))
		done
		if [[ " ${missing[*]} " == *" ffmpeg "* ]] && [[ "$PKG" == dnf || "$PKG" == yum ]]; then enable_ffmpeg_repo; fi
		info "Installing: ${pkgs[*]}"
		run "Install ${pkgs[*]}" pkg_install "${pkgs[@]}"
		for cmd in "${missing[@]}"; do
			command -v "$cmd" >/dev/null 2>&1 || fail "$cmd is still missing after installing packages."
		done
		ok "Dependencies installed"
	fi
	check_ffmpeg
}

check_ffmpeg() {
	local ver line major
	line=$(ffmpeg -hide_banner -version 2>/dev/null | head -1)
	ver=$(echo "$line" | awk '{print $3}')
	major=$(echo "$ver" | sed -E 's/^n?([0-9]+).*/\1/')
	if [[ "$major" =~ ^[0-9]+$ ]] && [ "$major" -lt 6 ]; then
		warn "FFmpeg $ver is old; Streamly needs 6 or newer for every feature."
	else
		ok "FFmpeg ${ver:-found}"
	fi
	local cfg; cfg=$(ffmpeg -hide_banner -buildconf 2>/dev/null || true)
	for lib in libx264 librsvg libfreetype libharfbuzz libfribidi; do
		if grep -q -- "--enable-$lib" <<<"$cfg"; then ok "FFmpeg has $lib"
		else
			case $lib in
				libx264) warn "FFmpeg lacks libx264: H.264 encoding will not work (passthrough still does)." ;;
				librsvg) warn "FFmpeg lacks librsvg: SVG overlay elements will not render." ;;
				*)       warn "FFmpeg lacks $lib: Arabic and complex text in overlays may render incorrectly." ;;
			esac
		fi
	done
	check_gpu
}

# check_gpu reports the graphics card Streamly can use. Streamly checks each
# GPU encoder itself at start (Settings → Hardware); this only helps people
# see what's missing.
check_gpu() {
	if command -v nvidia-smi >/dev/null 2>&1; then
		local gpu; gpu=$(nvidia-smi --query-gpu=name,driver_version --format=csv,noheader 2>/dev/null | head -1)
		if [ -n "$gpu" ]; then
			ok "NVIDIA GPU: $gpu"
			if grep -q h264_nvenc <<<"$(ffmpeg -hide_banner -encoders 2>/dev/null)"; then ok "FFmpeg can use NVENC (GPU encoding)"
			else warn "This FFmpeg has no NVENC: broadcasts encode on the CPU. Use an FFmpeg built with --enable-nvenc."; fi
		fi
	elif grep -qi 'nvidia' <<<"$(lspci 2>/dev/null)"; then
		warn "An NVIDIA GPU is installed but its driver isn't (no nvidia-smi). Install the NVIDIA driver to encode on the GPU."
	fi
	if compgen -G "/dev/dri/renderD*" >/dev/null; then
		ok "GPU render node found ($(ls /dev/dri/renderD* | head -1)): VAAPI/Quick Sync can be used if its driver supports encoding"
	fi
}

# ------------------------------------------------------------------------------
# Ports and firewall
# ------------------------------------------------------------------------------
port_in_use() { local out; out=$(ss -Hltn "sport = :$1" 2>/dev/null); [ -n "$out" ]; }
port_owner()  { ss -Hltnp "sport = :$1" 2>/dev/null | sed -nE 's/.*users:\(\("([^"]+)".*/\1/p' | head -1; }

choose_port() {
	step "Checking ports"
	local current=""
	[ -f "$ENV_FILE" ] && current=$(sed -n 's/^APP_PORT=//p' "$ENV_FILE" | head -1)
	PORT="${PORT:-${current:-3000}}"
	[[ "$PORT" =~ ^[0-9]+$ ]] && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || fail "Invalid port: $PORT"

	while port_in_use "$PORT"; do
		local owner; owner=$(port_owner "$PORT")
		[ "$owner" = "streamly" ] && { ok "Port $PORT is used by Streamly itself"; break; }
		warn "Port $PORT is already used${owner:+ by $owner}."
		local next=$((PORT + 1))
		while port_in_use "$next"; do next=$((next + 1)); done
		PORT=$(ask "Port for Streamly" "$next")
		[[ "$PORT" =~ ^[0-9]+$ ]] || fail "Invalid port: $PORT"
	done
	port_in_use "$PORT" || ok "Port $PORT is free"

	if [ -n "$DOMAIN" ]; then
		for p in 80 443; do
			if port_in_use "$p"; then
				local owner; owner=$(port_owner "$p")
				[ "$owner" = "caddy" ] && ok "Port $p is used by Caddy" \
					|| fail "Port $p is used${owner:+ by $owner}. HTTPS with --domain needs ports 80 and 443 free."
			else ok "Port $p is free"; fi
		done
	fi
}

open_firewall() {
	local ports=("$PORT/tcp")
	[ -n "$DOMAIN" ] && ports=(80/tcp 443/tcp 443/udp)
	if command -v ufw >/dev/null && grep -q "Status: active" <<<"$(ufw status 2>/dev/null)"; then
		for p in "${ports[@]}"; do run "ufw allow $p" ufw allow "$p"; done
		ok "ufw: opened ${ports[*]}"
	elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
		for p in "${ports[@]}"; do run "firewalld $p" firewall-cmd --permanent --add-port="$p"; done
		run "firewalld reload" firewall-cmd --reload
		ok "firewalld: opened ${ports[*]}"
	else
		info "No active firewall (ufw/firewalld) found; make sure ${ports[*]} is reachable."
	fi
}

# ------------------------------------------------------------------------------
# Download
# ------------------------------------------------------------------------------
TMP_DIR=""
# On exit: remove temporary files, and say where the log is if it failed.
cleanup() {
	local rc=$?
	[ -n "$TMP_DIR" ] && rm -rf "$TMP_DIR"
	if [ "$rc" -ne 0 ] && [ "$rc" -ne 2 ]; then
		$FAILED_SHOWN || printf '\n%sThe installer stopped unexpectedly.%s\n' "$RED" "$NC" >&2
		[ -f "$LOG_FILE" ] && printf '%sFull log: %s%s\n' "$DIM" "$LOG_FILE" "$NC" >&2
	fi
	return "$rc"
}
trap cleanup EXIT

github_get() { # url output [accept]
	local args=(-fsSL --retry 3 -o "$2")
	[ -n "$GITHUB_TOKEN" ] && args+=(-H "Authorization: Bearer $GITHUB_TOKEN")
	[ -n "${3:-}" ] && args+=(-H "Accept: $3")
	curl "${args[@]}" "$1"
}

download_release() {
	if [ -n "$ARCHIVE" ]; then step "Unpacking $ARCHIVE"; else step "Getting Streamly ${VERSION}"; fi
	TMP_DIR=$(mktemp -d)
	local asset="${BIN_NAME}-linux-${ARCH}.tar.gz"

	if [ -n "$ARCHIVE" ]; then
		[ -f "$ARCHIVE" ] || fail "Archive not found: $ARCHIVE"
		cp "$ARCHIVE" "$TMP_DIR/$asset"
		ok "Using $ARCHIVE"
	elif [ -z "$GITHUB_TOKEN" ]; then
		local base="https://github.com/${REPO}/releases/latest/download"
		[ "$VERSION" != latest ] && base="https://github.com/${REPO}/releases/download/${VERSION}"
		github_get "$base/$asset" "$TMP_DIR/$asset" \
			|| fail "Download failed: $base/$asset. For a private repository set STREAMLY_GITHUB_TOKEN."
		github_get "$base/checksums.txt" "$TMP_DIR/checksums.txt" || warn "No checksums.txt in the release"
	else
		# Private repository: resolve asset IDs through the API.
		local api="https://api.github.com/repos/${REPO}/releases/latest"
		[ "$VERSION" != latest ] && api="https://api.github.com/repos/${REPO}/releases/tags/${VERSION}"
		github_get "$api" "$TMP_DIR/release.json" "application/vnd.github+json" \
			|| fail "Could not read the release from the GitHub API (token or version wrong?)."
		local id
		for name in "$asset" checksums.txt; do
			id=$(jq -r --arg n "$name" '.assets[] | select(.name == $n) | .url' "$TMP_DIR/release.json")
			[ -n "$id" ] || { [ "$name" = checksums.txt ] && continue; fail "The release has no $name."; }
			github_get "$id" "$TMP_DIR/$name" "application/octet-stream" || fail "Download of $name failed."
		done
	fi

	if [ -f "$TMP_DIR/checksums.txt" ]; then
		(cd "$TMP_DIR" && grep " ${asset}\$" checksums.txt | sha256sum -c - >>"$LOG_FILE" 2>&1) \
			|| fail "Checksum mismatch for $asset: the download is corrupt or was tampered with."
		ok "Checksum verified"
	fi
	run "Unpack $asset" tar -xzf "$TMP_DIR/$asset" -C "$TMP_DIR"
	[ -x "$TMP_DIR/$BIN_NAME" ] || fail "The archive has no $BIN_NAME binary."
	NEW_VERSION=$("$TMP_DIR/$BIN_NAME" version 2>/dev/null | awk '{print $2}')
	ok "${BIN_NAME} ${NEW_VERSION:-unknown} ready to install"
}

# ------------------------------------------------------------------------------
# Install
# ------------------------------------------------------------------------------
random_hex() { head -c "$1" /dev/urandom | od -An -tx1 | tr -d ' \n'; }
random_password() { tr -dc 'A-Za-z0-9' </dev/urandom | head -c 20 || true; }
server_ip() {
	local ip
	ip=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -nE 's/.* src ([0-9.]+).*/\1/p' | head -1)
	echo "${ip:-127.0.0.1}"
}

as_streamly() {
	# Run the binary like the service does: same user, directory and settings.
	# shellcheck disable=SC1090
	( set -a; . "$ENV_FILE"; set +a; cd "$DATA_DIR" && HOME="$DATA_DIR" XDG_CACHE_HOME="$DATA_DIR/.cache" \
		runuser -u "$SERVICE_USER" -- "$INSTALL_DIR/streamly" "$@" )
}

create_user_and_dirs() {
	if ! id "$SERVICE_USER" >/dev/null 2>&1; then
		run "Create user $SERVICE_USER" useradd --system --home-dir "$DATA_DIR" --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"
		ok "Created system user $SERVICE_USER"
	fi
	install -d -m 0755 "$INSTALL_DIR"
	install -d -m 0750 -o root -g "$SERVICE_USER" "$CONFIG_DIR"
	install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_USER" "$DATA_DIR" "$DATA_DIR/storage" "$DATA_DIR/backups"
	# GPU encoding: VAAPI and Quick Sync open /dev/dri/renderD*, which belongs
	# to the video/render groups. NVIDIA's device files are open to everyone.
	local g
	for g in video render; do
		if getent group "$g" >/dev/null && ! grep -qw "$g" <<<"$(id -nG "$SERVICE_USER")"; then
			usermod -aG "$g" "$SERVICE_USER" >>"$LOG_FILE" 2>&1 && ok "Added $SERVICE_USER to the $g group (GPU access)"
		fi
	done
}

write_env() {
	local scheme_url
	if [ -n "$DOMAIN" ]; then scheme_url="https://$DOMAIN"; else scheme_url="http://$(server_ip):$PORT"; fi
	umask 027
	cat >"$ENV_FILE" <<EOF
# Streamly configuration. Restart after editing: systemctl restart streamly
APP_NAME=Streamly
APP_ENV=production
APP_DEBUG=false
# Encrypts stream keys and other secrets. Back it up; never change it.
APP_KEY=$(random_hex 16)
APP_URL=$scheme_url
APP_HOST=$([ -n "$DOMAIN" ] && echo 127.0.0.1 || echo 0.0.0.0)
APP_PORT=$PORT
SESSION_SECURE=$([ -n "$DOMAIN" ] && echo true || echo false)
SESSION_LIFETIME=720

# The database: one encrypted SQLite file. Without DB_KEY it cannot be opened,
# so back the key up apart from the file. Never change it.
DB_DATABASE=$DATA_DIR/streamly.db
DB_KEY=$(random_hex 32)

LOG_CHANNEL=daily
STREAMLY_NODE_NAME=$(hostname -s 2>/dev/null || echo local)
STREAMLY_MAX_CONCURRENT_RUNS=4
STREAMLY_TRUSTED_PROXIES=$([ -n "$DOMAIN" ] && echo 127.0.0.1)
STREAMLY_EGRESS_ALLOW=
# Updates from the panel (Settings → Updates)
STREAMLY_REPO=$REPO
STREAMLY_GITHUB_TOKEN=$GITHUB_TOKEN
STREAMLY_UPDATE_DIR=$DATA_DIR/update
STREAMLY_METRICS_TOKEN=

# Optional: email notifications
MAIL_HOST=
MAIL_PORT=587
MAIL_USERNAME=
MAIL_PASSWORD=
MAIL_FROM_ADDRESS=
MAIL_FROM_NAME=Streamly
EOF
	chown root:"$SERVICE_USER" "$ENV_FILE"
	chmod 0640 "$ENV_FILE"
	umask 022
	ok "Configuration written to $ENV_FILE"
}

set_env() { # key value
	if grep -q "^$1=" "$ENV_FILE"; then sed -i "s|^$1=.*|$1=$2|" "$ENV_FILE"; else echo "$1=$2" >>"$ENV_FILE"; fi
}

write_service() {
	cat >"$SERVICE_FILE" <<EOF
[Unit]
Description=Streamly live streaming control room
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SERVICE_USER
Group=$SERVICE_USER
WorkingDirectory=$DATA_DIR
EnvironmentFile=$ENV_FILE
Environment=HOME=$DATA_DIR XDG_CACHE_HOME=$DATA_DIR/.cache
ExecStart=$INSTALL_DIR/streamly
Restart=on-failure
RestartSec=3

# Streamly stops its FFmpeg runs itself on SIGTERM and resumes them on start.
KillMode=mixed
KillSignal=SIGTERM
TimeoutStopSec=45

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$DATA_DIR
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
	write_updater
	run "systemctl daemon-reload" systemctl daemon-reload
	run "Enable updater" systemctl enable --now streamly-update.path
	run "Enable reconfigurer" systemctl enable --now streamly-reconfigure.path
	ok "Service file written to $SERVICE_FILE"
}

# The panel cannot update itself: Streamly runs unprivileged. It writes the
# wanted version to $DATA_DIR/update/request; this path unit notices, and
# streamly-update.service (root) runs install.sh --upgrade for that version.
write_updater() {
	install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_USER" "$DATA_DIR/update"
	cat >/usr/local/sbin/streamly-update <<'UPDATER'
#!/bin/bash
# Installs the Streamly version requested from the panel. Run as root by
# streamly-update.service; written by install.sh.
set -u
DIR=/var/lib/streamly/update
REQ=$DIR/request
STATUS=$DIR/status.json
LOG=$DIR/update.log
[ -f "$REQ" ] || exit 0
version=$(head -c 64 "$REQ" | tr -d '[:space:]')
rm -f "$REQ"

status() { # state message
	local tmp
	tmp=$(mktemp "$DIR/.status.XXXXXX")
	printf '{"state":"%s","version":"%s","message":"%s","updated_at":"%s"}\n' \
		"$1" "$version" "$2" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$STATUS"
}

if ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	version=""
	status failed "The requested version is not valid."
	exit 1
fi
status running "Installing $version"
# STREAMLY_REPO and STREAMLY_GITHUB_TOKEN (private repositories)
set -a
# shellcheck disable=SC1091
. /etc/streamly/streamly.env
set +a
export STREAMLY_GITHUB_TOKEN="${STREAMLY_GITHUB_TOKEN:-}"
if bash /opt/streamly/install.sh --upgrade --version "$version" --yes >"$LOG" 2>&1; then
	status succeeded "Updated to $version"
else
	msg=$(sed 's/\x1b\[[0-9;]*m//g' "$LOG" | grep -E 'rolled back|✗' | tail -1 | tr -d '"\\' | sed 's/^[[:space:]✗]*//' | cut -c1-200)
	status failed "${msg:-The update failed. Details: $LOG}"
fi
UPDATER
	sed -i "s|^DIR=/var/lib/streamly/update$|DIR=$DATA_DIR/update|" /usr/local/sbin/streamly-update
	chmod 0750 /usr/local/sbin/streamly-update
	cat >/etc/systemd/system/streamly-update.service <<EOF
[Unit]
Description=Install a Streamly update requested from the panel
After=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/streamly-update
TimeoutStartSec=900
EOF
	cat >/etc/systemd/system/streamly-update.path <<EOF
[Unit]
Description=Watch for Streamly update requests

[Path]
PathExists=$DATA_DIR/update/request
Unit=streamly-update.service

[Install]
WantedBy=multi-user.target
EOF
	write_reconfigurer
}

# The panel's Server tab changes the domain and port the same way: it writes
# DOMAIN= and PORT= lines to $DATA_DIR/update/reconfigure; root validates
# them and runs install.sh --reconfigure (with automatic rollback).
write_reconfigurer() {
	cat >/usr/local/sbin/streamly-reconfigure <<'RECONF'
#!/bin/bash
# Applies a domain/port change requested from the panel. Run as root by
# streamly-reconfigure.service; written by install.sh.
set -u
DIR=/var/lib/streamly/update
REQ=$DIR/reconfigure
STATUS=$DIR/reconfigure-status.json
LOG=$DIR/reconfigure.log
[ -f "$REQ" ] || exit 0
domain=$(sed -n 's/^DOMAIN=//p' "$REQ" | head -1 | tr -d '[:space:]' | tr 'A-Z' 'a-z')
port=$(sed -n 's/^PORT=//p' "$REQ" | head -1 | tr -d '[:space:]')
rm -f "$REQ"

status() { # state message
	local tmp
	tmp=$(mktemp "$DIR/.rstatus.XXXXXX")
	printf '{"state":"%s","domain":"%s","port":"%s","message":"%s","updated_at":"%s"}\n' \
		"$1" "$domain" "$port" "$2" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$STATUS"
}

if [ -n "$domain" ] && ! { [[ "$domain" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]] && [ "${#domain}" -le 253 ]; }; then
	domain=""; status failed "The domain is not valid."; exit 1
fi
if [ -n "$port" ] && ! { [[ "$port" =~ ^[0-9]{4,5}$ ]] && [ "$port" -ge 1024 ] && [ "$port" -le 65535 ]; }; then
	port=""; status failed "The port must be between 1024 and 65535."; exit 1
fi
args=(--reconfigure --yes)
if [ -n "$domain" ]; then args+=(--domain "$domain"); else args+=(--no-domain); fi
[ -n "$port" ] && args+=(--port "$port")
status running "Applying"
if bash /opt/streamly/install.sh "${args[@]}" >"$LOG" 2>&1; then
	status succeeded "Applied"
else
	msg=$(sed 's/\x1b\[[0-9;]*m//g' "$LOG" | grep -E 'rolled back|✗' | tail -1 | tr -d '"\\' | sed 's/^[[:space:]✗]*//' | cut -c1-200)
	status failed "${msg:-The change failed. Details: $LOG}"
fi
RECONF
	sed -i "s|^DIR=/var/lib/streamly/update$|DIR=$DATA_DIR/update|" /usr/local/sbin/streamly-reconfigure
	chmod 0750 /usr/local/sbin/streamly-reconfigure
	cat >/etc/systemd/system/streamly-reconfigure.service <<EOF
[Unit]
Description=Apply a Streamly domain or port change requested from the panel
After=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/streamly-reconfigure
TimeoutStartSec=600
EOF
	cat >/etc/systemd/system/streamly-reconfigure.path <<EOF
[Unit]
Description=Watch for Streamly domain and port changes

[Path]
PathExists=$DATA_DIR/update/reconfigure
Unit=streamly-reconfigure.service

[Install]
WantedBy=multi-user.target
EOF
}

install_binary() {
	install -m 0755 "$TMP_DIR/streamly" "$INSTALL_DIR/streamly.new"
	mv -f "$INSTALL_DIR/streamly.new" "$INSTALL_DIR/streamly"
	ln -sf "$INSTALL_DIR/streamly" /usr/local/bin/streamly
	# Keep the installer for upgrades: the release's own copy, which may be
	# newer than the one running now; this script only when the archive has none.
	if [ -f "$TMP_DIR/install.sh" ]; then
		install -m 0755 "$TMP_DIR/install.sh" "$INSTALL_DIR/install.sh.new"
		mv -f "$INSTALL_DIR/install.sh.new" "$INSTALL_DIR/install.sh"
	elif [ -f "${BASH_SOURCE[0]:-}" ] && [ "$(readlink -f "${BASH_SOURCE[0]}")" != "$INSTALL_DIR/install.sh" ]; then
		install -m 0755 "${BASH_SOURCE[0]}" "$INSTALL_DIR/install.sh"
	fi
	ok "Installed $INSTALL_DIR/streamly (linked as /usr/local/bin/streamly)"
}

migrate_and_seed() {
	# streamly:setup migrates and seeds, and exits non-zero on any failure
	# (the built-in migrate/db:seed print errors but exit 0).
	run "Database setup" as_streamly artisan streamly:setup
	ok "Database ready (encrypted: $DATA_DIR/streamly.db)"
}

create_admin() {
	local fqdn default_email
	fqdn=$(hostname -f 2>/dev/null || true)
	[[ "$fqdn" == *.* ]] || fqdn="streamly.local"
	default_email="admin@$fqdn"
	[ -n "$DOMAIN" ] && default_email="admin@$DOMAIN"
	ADMIN_EMAIL="${ADMIN_EMAIL:-$(ask "Admin email" "$default_email")}"
	ADMIN_PASSWORD=$(random_password)
	# The password travels in the environment, never on a command line.
	(export STREAMLY_OWNER_PASSWORD="$ADMIN_PASSWORD"
	 run "Create admin account" as_streamly artisan streamly:create-owner --email "$ADMIN_EMAIL" --name Admin) || exit 1
	umask 077
	cat >"$CRED_FILE" <<EOF
Streamly admin account (created $(date -u '+%Y-%m-%d %H:%M UTC'))
URL:      $(sed -n 's/^APP_URL=//p' "$ENV_FILE")
Email:    $ADMIN_EMAIL
Password: $ADMIN_PASSWORD
Change the password after the first login, then delete this file.
EOF
	umask 022
	chmod 0600 "$CRED_FILE"
	ok "Admin account created: $ADMIN_EMAIL"
}

setup_caddy() {
	[ -n "$DOMAIN" ] || return 0
	step "Setting up HTTPS for $DOMAIN"
	if ! command -v caddy >/dev/null; then
		pkg_refresh
		run "Install Caddy" pkg_install caddy || fail "Could not install Caddy from the package manager. Install it (https://caddyserver.com/docs/install) and re-run."
	fi
	ok "Caddy $(caddy version 2>/dev/null | awk '{print $1}')"
	install -d /etc/caddy
	local site="/etc/caddy/Caddyfile"
	[ -f "$site" ] && ! grep -q "# managed by streamly" "$site" && cp "$site" "$site.before-streamly"
	cat >"$site" <<EOF
# managed by streamly install.sh
$DOMAIN {
	encode zstd gzip
	@metrics path /metrics
	respond @metrics 404
	reverse_proxy 127.0.0.1:$PORT {
		flush_interval -1
	}
	header {
		Strict-Transport-Security "max-age=31536000; includeSubDomains"
		-Server
	}
}
EOF
	run "Enable Caddy" systemctl enable caddy
	run "Reload Caddy" systemctl restart caddy
	ok "Caddy serves https://$DOMAIN (certificate issued on first request)"
}

wait_healthy() {
	local url="http://127.0.0.1:$PORT/api/health/ready"
	for _ in $(seq 1 30); do
		if "$INSTALL_DIR/streamly" healthcheck "$url" >/dev/null 2>&1; then return 0; fi
		sleep 1
	done
	return 1
}

start_service() {
	run "Enable service" systemctl enable streamly
	run "Start service" systemctl restart streamly
	if wait_healthy; then ok "Streamly is running and healthy"
	else
		journalctl -u streamly -n 40 --no-pager >>"$LOG_FILE" 2>&1 || true
		fail "Streamly did not become healthy. Check: journalctl -u streamly -n 100"
	fi
}

# ------------------------------------------------------------------------------
# Modes
# ------------------------------------------------------------------------------
do_install() {
	install_dependencies
	choose_port
	download_release
	step "Installing Streamly"
	create_user_and_dirs
	install_binary
	if $REUSE_CONFIG; then
		# The database is encrypted with the DB_KEY in this file: new keys
		# would lock it forever. Keep the configuration and the accounts.
		ok "Keeping the existing configuration and keys ($ENV_FILE)"
		set_env APP_PORT "$PORT"
	else
		write_env
	fi
	write_service
	migrate_and_seed
	if $REUSE_CONFIG; then
		ok "Your existing accounts are kept"
	else
		create_admin
	fi
	setup_caddy
	step "Starting Streamly"
	open_firewall
	start_service
	summary
}

do_upgrade() {
	[ -f "$ENV_FILE" ] || fail "No existing install found ($ENV_FILE is missing)."
	PORT=$(sed -n 's/^APP_PORT=//p' "$ENV_FILE" | head -1)
	install_dependencies
	download_release
	local old_version; old_version=$("$INSTALL_DIR/streamly" version 2>/dev/null | awk '{print $2}' || true)
	step "Upgrading ${old_version:-?} → ${NEW_VERSION:-?}"
	create_user_and_dirs
	run "Stop service" systemctl stop streamly

	local stamp backup
	stamp=$(date -u +%Y%m%d-%H%M%S)
	backup="$DATA_DIR/backups/streamly-$stamp.db"
	if [ -f "$DATA_DIR/streamly.db" ]; then
		# The service is stopped, so the WAL is checkpointed; copy all three files.
		for f in streamly.db streamly.db-wal streamly.db-shm; do
			[ -f "$DATA_DIR/$f" ] && cp -p "$DATA_DIR/$f" "$DATA_DIR/backups/${f/streamly.db/streamly-$stamp.db}"
		done
		ok "Database backed up to $backup"
	fi
	cp -p "$INSTALL_DIR/streamly" "$INSTALL_DIR/streamly.previous" 2>/dev/null || true

	install_binary
	grep -q '^STREAMLY_UPDATE_DIR=' "$ENV_FILE" || {
		set_env STREAMLY_REPO "$REPO"
		set_env STREAMLY_GITHUB_TOKEN "$GITHUB_TOKEN"
		set_env STREAMLY_UPDATE_DIR "$DATA_DIR/update"
	}
	write_service
	if ! (migrate_and_seed 2>/dev/null) || ! { systemctl start streamly >>"$LOG_FILE" 2>&1 && wait_healthy; }; then
		warn "Upgrade failed; restoring the previous version and database"
		systemctl stop streamly >/dev/null 2>&1 || true
		[ -f "$INSTALL_DIR/streamly.previous" ] && mv -f "$INSTALL_DIR/streamly.previous" "$INSTALL_DIR/streamly"
		for f in streamly.db streamly.db-wal streamly.db-shm; do
			rm -f "$DATA_DIR/$f"
			[ -f "$DATA_DIR/backups/${f/streamly.db/streamly-$stamp.db}" ] && cp -p "$DATA_DIR/backups/${f/streamly.db/streamly-$stamp.db}" "$DATA_DIR/$f"
		done
		systemctl start streamly >>"$LOG_FILE" 2>&1 || true
		fail "Upgrade rolled back to ${old_version:-the previous version}. See $LOG_FILE"
	fi
	ok "Streamly is running and healthy"
	# Keep the five newest backups.
	ls -1t "$DATA_DIR"/backups/streamly-*.db 2>/dev/null | tail -n +6 | while read -r old; do rm -f "$old" "$old-wal" "$old-shm"; done
	printf '\n%sStreamly upgraded to %s.%s\n\n' "$GREEN" "${NEW_VERSION:-the new version}" "$NC"
}

# remove_caddy_site undoes setup_caddy: the site file goes back to what was
# there before Streamly (or away), and Caddy stops if Streamly started it.
remove_caddy_site() {
	local site="/etc/caddy/Caddyfile"
	{ [ -f "$site" ] && grep -q "# managed by streamly" "$site"; } || return 0
	if [ -f "$site.before-streamly" ]; then
		mv -f "$site.before-streamly" "$site"
		run "Reload Caddy" systemctl restart caddy
	else
		rm -f "$site"
		systemctl disable --now caddy >>"$LOG_FILE" 2>&1 || true
	fi
	ok "Caddy no longer serves Streamly"
}

do_reconfigure() {
	[ -f "$ENV_FILE" ] || fail "No existing install found ($ENV_FILE is missing)."
	local old_port old_url old_domain
	old_port=$(sed -n 's/^APP_PORT=//p' "$ENV_FILE" | head -1)
	old_url=$(sed -n 's/^APP_URL=//p' "$ENV_FILE" | head -1)
	old_domain=""
	case "$old_url" in https://*) old_domain=${old_url#https://}; old_domain=${old_domain%%/*} ;; esac
	if $NO_DOMAIN; then DOMAIN=""; elif [ -z "$DOMAIN" ]; then DOMAIN=$old_domain; fi
	PORT="${PORT:-$old_port}"
	[[ "$PORT" =~ ^[0-9]+$ ]] && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || fail "Invalid port: $PORT"
	step "Changing ${old_domain:-no domain}, port ${old_port} → ${DOMAIN:-no domain}, port ${PORT}"
	if [ "$PORT" != "$old_port" ] && port_in_use "$PORT"; then
		local owner; owner=$(port_owner "$PORT")
		[ "$owner" = "streamly" ] || fail "Port $PORT is already used${owner:+ by $owner}."
	fi
	if [ -n "$DOMAIN" ]; then
		for p in 80 443; do
			if port_in_use "$p"; then
				local owner; owner=$(port_owner "$p")
				[ "$owner" = "caddy" ] || fail "Port $p is used${owner:+ by $owner}. HTTPS on a domain needs ports 80 and 443."
			fi
		done
	fi

	local stamp; stamp=$(date -u +%Y%m%d-%H%M%S)
	cp -p "$ENV_FILE" "$ENV_FILE.before-$stamp"
	[ -f /etc/caddy/Caddyfile ] && cp -p /etc/caddy/Caddyfile "/etc/caddy/Caddyfile.before-$stamp"

	local scheme_url
	if [ -n "$DOMAIN" ]; then scheme_url="https://$DOMAIN"; else scheme_url="http://$(server_ip):$PORT"; fi
	set_env APP_URL "$scheme_url"
	set_env APP_PORT "$PORT"
	set_env APP_HOST "$([ -n "$DOMAIN" ] && echo 127.0.0.1 || echo 0.0.0.0)"
	set_env SESSION_SECURE "$([ -n "$DOMAIN" ] && echo true || echo false)"
	set_env STREAMLY_TRUSTED_PROXIES "$([ -n "$DOMAIN" ] && echo 127.0.0.1)"
	if [ -n "$DOMAIN" ]; then setup_caddy; else remove_caddy_site; fi
	open_firewall

	if ! { systemctl restart streamly >>"$LOG_FILE" 2>&1 && wait_healthy; }; then
		warn "Streamly did not come back; restoring the previous settings"
		cp -p "$ENV_FILE.before-$stamp" "$ENV_FILE"
		if [ -f "/etc/caddy/Caddyfile.before-$stamp" ]; then
			cp -p "/etc/caddy/Caddyfile.before-$stamp" /etc/caddy/Caddyfile
			systemctl restart caddy >>"$LOG_FILE" 2>&1 || true
		elif [ -f /etc/caddy/Caddyfile ] && grep -q "# managed by streamly" /etc/caddy/Caddyfile; then
			rm -f /etc/caddy/Caddyfile
			systemctl disable --now caddy >>"$LOG_FILE" 2>&1 || true
		fi
		PORT=$old_port
		systemctl restart streamly >>"$LOG_FILE" 2>&1 || true
		fail "Change rolled back to ${old_domain:-no domain}, port ${old_port}. See $LOG_FILE"
	fi
	rm -f "$ENV_FILE.before-$stamp" "/etc/caddy/Caddyfile.before-$stamp"
	ok "Streamly is running at $scheme_url"
	printf '\n%sStreamly now answers at %s%s\n\n' "$GREEN" "$scheme_url" "$NC"
}

do_uninstall() {
	step "Uninstalling Streamly"
	systemctl disable --now streamly >>"$LOG_FILE" 2>&1 || true
	systemctl disable --now streamly-update.path >>"$LOG_FILE" 2>&1 || true
	systemctl disable --now streamly-reconfigure.path >>"$LOG_FILE" 2>&1 || true
	rm -f "$SERVICE_FILE" /usr/local/bin/streamly /usr/local/sbin/streamly-update \
		/etc/systemd/system/streamly-update.service /etc/systemd/system/streamly-update.path \
		/usr/local/sbin/streamly-reconfigure /etc/systemd/system/streamly-reconfigure.service \
		/etc/systemd/system/streamly-reconfigure.path
	systemctl daemon-reload >>"$LOG_FILE" 2>&1 || true
	rm -rf "$INSTALL_DIR"
	ok "Service and binary removed"
	if $PURGE; then
		if $ASSUME_YES || confirm "Delete ALL data in $DATA_DIR and config in $CONFIG_DIR? This cannot be undone" n; then
			rm -rf "$DATA_DIR" "$CONFIG_DIR"
			userdel "$SERVICE_USER" >>"$LOG_FILE" 2>&1 || true
			ok "Data, configuration and user removed"
		else
			info "Kept $DATA_DIR and $CONFIG_DIR"
		fi
	else
		info "Kept your data ($DATA_DIR) and configuration ($CONFIG_DIR). Use --uninstall --purge to delete them."
	fi
}

# ------------------------------------------------------------------------------
# Agent: a remote streaming server for an existing panel
# ------------------------------------------------------------------------------
# The agent connects out to the panel (no open ports), runs the broadcasts
# the panel sends it with FFmpeg, and needs no database. It runs as the
# streamly user from $AGENT_DIR, which that user owns so the panel's
# "Update" button can replace the binary; systemd restarts it.

write_agent_service() {
	cat >"$AGENT_SERVICE" <<EOF
[Unit]
Description=Streamly agent (remote streaming server)
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SERVICE_USER
Group=$SERVICE_USER
WorkingDirectory=$AGENT_DATA
Environment=HOME=$AGENT_DATA XDG_CACHE_HOME=$AGENT_DATA/.cache STREAMLY_AGENT_CONFIG=$AGENT_CONFIG
ExecStart=$AGENT_DIR/streamly-agent run --config $AGENT_CONFIG
Restart=always
RestartSec=3
KillMode=mixed
KillSignal=SIGTERM
TimeoutStopSec=45

NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$AGENT_DATA $AGENT_DIR
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
	run "systemctl daemon-reload" systemctl daemon-reload
	ok "Service file written to $AGENT_SERVICE"
}

agent_user_and_dirs() {
	if ! id "$SERVICE_USER" >/dev/null 2>&1; then
		run "Create user $SERVICE_USER" useradd --system --home-dir "$AGENT_DATA" --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"
		ok "Created system user $SERVICE_USER"
	fi
	install -d -m 0755 -o "$SERVICE_USER" -g "$SERVICE_USER" "$AGENT_DIR"
	install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_USER" "$AGENT_DATA"
	local g
	for g in video render; do
		if getent group "$g" >/dev/null && ! grep -qw "$g" <<<"$(id -nG "$SERVICE_USER")"; then
			usermod -aG "$g" "$SERVICE_USER" >>"$LOG_FILE" 2>&1 && ok "Added $SERVICE_USER to the $g group (GPU access)"
		fi
	done
}

install_agent_binary() {
	install -m 0755 -o "$SERVICE_USER" -g "$SERVICE_USER" "$TMP_DIR/streamly-agent" "$AGENT_DIR/streamly-agent.new"
	mv -f "$AGENT_DIR/streamly-agent.new" "$AGENT_DIR/streamly-agent"
	ln -sf "$AGENT_DIR/streamly-agent" /usr/local/bin/streamly-agent
	if [ -f "${BASH_SOURCE[0]:-}" ] && [ "$(readlink -f "${BASH_SOURCE[0]}")" != "$AGENT_DIR/install.sh" ]; then
		install -m 0755 "${BASH_SOURCE[0]}" "$AGENT_DIR/install.sh"
	fi
	ok "Installed $AGENT_DIR/streamly-agent (linked as /usr/local/bin/streamly-agent)"
}

agent_enroll() {
	local name="${AGENT_NAME:-$(hostname -s 2>/dev/null || hostname)}"
	if [ -f "$AGENT_CONFIG" ]; then
		cp -p "$AGENT_CONFIG" "$AGENT_CONFIG.before-$(date -u +%Y%m%d-%H%M%S)"
		info "This machine was connected to a panel before; connecting it again with the new token"
	fi
	local out
	if ! out=$(runuser -u "$SERVICE_USER" -- env HOME="$AGENT_DATA" "$AGENT_DIR/streamly-agent" enroll \
		--config "$AGENT_CONFIG" --server "$AGENT_SERVER" --token "$AGENT_TOKEN" --name "$name" 2>&1); then
		echo "$out" >>"$LOG_FILE"
		local why; why=$(grep -m1 -i "enroll failed" <<<"$out" | sed 's/^enroll failed: //')
		fail "The panel refused this server: ${why:-see $LOG_FILE}
  A token works once and for 30 minutes: make a new one in the panel (Servers → Add server) and run the new command."
	fi
	ok "Connected to $AGENT_SERVER as \"$name\""
}

wait_agent_connected() {
	local since="$1"
	for _ in $(seq 1 20); do
		if grep -q "connected to control plane" <<<"$(journalctl -u streamly-agent --since "$since" --no-pager 2>/dev/null)"; then return 0; fi
		sleep 1
	done
	return 1
}

do_agent_install() {
	[ -n "$AGENT_SERVER" ] || fail "Add --server: the panel's address (copy the whole command from Servers → Add server)."
	[ -n "$AGENT_TOKEN" ] || fail "Add --token: make one in the panel (Servers → Add server)."
	case "$AGENT_SERVER" in http://*|https://*) ;; *) AGENT_SERVER="http://$AGENT_SERVER" ;; esac
	AGENT_SERVER="${AGENT_SERVER%/}"
	if curl -fsS --max-time 10 -o /dev/null "$AGENT_SERVER/api/health/live" 2>>"$LOG_FILE"; then
		ok "The panel answers at $AGENT_SERVER"
	else
		fail "Can't reach the panel at $AGENT_SERVER. Check the address and port, and that the panel's firewall lets this machine in."
	fi
	install_dependencies
	BIN_NAME="streamly-agent"
	download_release
	step "Installing the Streamly agent"
	agent_user_and_dirs
	systemctl stop streamly-agent >>"$LOG_FILE" 2>&1 || true
	install_agent_binary
	agent_enroll
	write_agent_service
	step "Starting the agent"
	local since; since=$(date '+%Y-%m-%d %H:%M:%S')
	run "Enable and start streamly-agent" systemctl enable --now streamly-agent
	systemctl restart streamly-agent >>"$LOG_FILE" 2>&1 || true
	if wait_agent_connected "$since"; then ok "The agent is running and connected to the panel"
	else
		journalctl -u streamly-agent -n 40 --no-pager >>"$LOG_FILE" 2>&1 || true
		warn "The agent started but hasn't connected yet. Check: journalctl -u streamly-agent -n 50"
	fi
	printf '\n%s══════════════════════════════════════════════════════════════%s\n' "$GREEN" "$NC"
	printf '%s  Streamly agent %s is installed%s\n' "$GREEN$BOLD" "${NEW_VERSION:-}" "$NC"
	printf '%s══════════════════════════════════════════════════════════════%s\n' "$GREEN" "$NC"
	printf '  Panel:    %s  (Servers: this machine appears there)\n' "$AGENT_SERVER"
	printf '  Service:  systemctl status streamly-agent · journalctl -u streamly-agent -f\n'
	printf '  Update:   from the panel (Servers → Update), or: sudo bash %s/install.sh --agent --upgrade\n' "$AGENT_DIR"
	printf '  Remove:   sudo bash %s/install.sh --agent --uninstall\n\n' "$AGENT_DIR"
}

do_agent_upgrade() {
	[ -f "$AGENT_CONFIG" ] || fail "No agent is installed here ($AGENT_CONFIG is missing). Install it with the command from the panel (Servers → Add server)."
	install_dependencies
	BIN_NAME="streamly-agent"
	download_release
	local old; old=$("$AGENT_DIR/streamly-agent" version 2>/dev/null | awk '{print $2}' || true)
	step "Updating the agent ${old:-?} → ${NEW_VERSION:-?}"
	agent_user_and_dirs
	install_agent_binary
	write_agent_service
	run "Restart streamly-agent" systemctl restart streamly-agent
	ok "The agent runs ${NEW_VERSION:-the new version}"
}

do_agent_uninstall() {
	step "Removing the Streamly agent"
	systemctl disable --now streamly-agent >>"$LOG_FILE" 2>&1 || true
	rm -f "$AGENT_SERVICE" /usr/local/bin/streamly-agent
	systemctl daemon-reload >>"$LOG_FILE" 2>&1 || true
	rm -rf "$AGENT_DIR"
	ok "Service and binary removed"
	if $PURGE; then
		rm -rf "$AGENT_DATA"
		ok "Identity, cache and logs removed (remove the server in the panel too: Servers → Remove)"
	else
		info "Kept $AGENT_DATA (this machine's identity). --uninstall --purge removes it."
	fi
}

summary() {
	local url; url=$(sed -n 's/^APP_URL=//p' "$ENV_FILE")
	printf '\n%s══════════════════════════════════════════════════════════════%s\n' "$GREEN" "$NC"
	printf '%s  Streamly %s is installed and running%s\n' "$GREEN$BOLD" "${NEW_VERSION:-}" "$NC"
	printf '%s══════════════════════════════════════════════════════════════%s\n' "$GREEN" "$NC"
	printf '  Open:        %s%s%s\n' "$YELLOW" "$url" "$NC"
	if $REUSE_CONFIG; then
		printf '  Accounts:    unchanged (sign in as before)\n'
	else
		printf '  Email:       %s\n' "$ADMIN_EMAIL"
		if [ -t 1 ]; then
			printf '  Password:    %s%s%s  (also in %s)\n' "$BOLD$RED" "$ADMIN_PASSWORD" "$NC" "$CRED_FILE"
		else
			# Not a terminal (CI, logs): never print the password.
			printf '  Password:    sudo cat %s\n' "$CRED_FILE"
		fi
	fi
	printf '  Config:      %s\n' "$ENV_FILE"
	printf '  Data:        %s  (encrypted database + media)\n' "$DATA_DIR"
	printf '  Service:     systemctl status streamly · journalctl -u streamly -f\n'
	printf '  Upgrade:     sudo bash %s/install.sh --upgrade\n' "$INSTALL_DIR"
	printf '\n  %sBack up APP_KEY and DB_KEY from %s somewhere safe:%s\n' "$BOLD" "$ENV_FILE" "$NC"
	printf '  %swithout them the database and stream keys cannot be read.%s\n\n' "$DIM" "$NC"
}

main() {
	become_root
	mkdir -p "$(dirname "$LOG_FILE")"; : >>"$LOG_FILE"; chmod 0600 "$LOG_FILE"
	echo "=== $(date -u) streamly install.sh $MODE ===" >>"$LOG_FILE"

	printf '%s\n  Streamly installer%s  %s(%s)%s\n' "$BOLD" "$NC" "$DIM" "$REPO" "$NC"

	if $AGENT; then
		if [ "$MODE" = install ] && [ -z "$AGENT_TOKEN" ] && [ -f "$AGENT_CONFIG" ]; then MODE=upgrade; fi
		detect_system
		case "$MODE" in
			install) do_agent_install ;;
			upgrade) do_agent_upgrade ;;
			uninstall) do_agent_uninstall ;;
			*) fail "--agent works with install (--server, --token), --upgrade or --uninstall." ;;
		esac
		return
	fi

	if [ "$MODE" = install ] && [ -f "$ENV_FILE" ] && [ -x "$INSTALL_DIR/streamly" ]; then
		info "An existing install was found; upgrading it (your data and settings are kept)."
		MODE=upgrade
	elif [ "$MODE" = install ] && [ -f "$ENV_FILE" ]; then
		info "Found the configuration of a removed install; reinstalling with your existing data and keys."
		info "For a clean install instead, run: bash install.sh --uninstall --purge"
		REUSE_CONFIG=true
	fi
	if [ -n "$DOMAIN" ]; then
		DOMAIN=$(printf '%s' "$DOMAIN" | tr 'A-Z' 'a-z')
		valid_domain "$DOMAIN" || fail "Invalid domain: $DOMAIN"
	fi
	detect_system
	case "$MODE" in
		install) do_install ;;
		upgrade) do_upgrade ;;
		reconfigure) do_reconfigure ;;
		uninstall) do_uninstall ;;
	esac
}

main
