#!/bin/sh
# Back up Streamly while it runs: a consistent, encrypted copy of the database
# (streamly artisan streamly:backup, i.e. VACUUM INTO) and the storage
# directory (media library, fonts, overlays). Keeps KEEP_DAYS of backups.
#
#   sudo deploy/backup/streamly-backup.sh            # an install.sh install
#   # cron (copy this script to the server): 15 3 * * * root /usr/local/sbin/streamly-backup.sh
#
# The keys (APP_KEY, DB_KEY in /etc/streamly/streamly.env) are NOT in the
# backup. Keep them separately: without DB_KEY the copy cannot be opened.
set -eu

: "${BACKUP_DIR:=/var/backups/streamly}"
: "${ENV_FILE:=/etc/streamly/streamly.env}"
: "${DATA_DIR:=/var/lib/streamly}"
: "${KEEP_DAYS:=14}"

umask 077
stamp=$(date -u +%Y%m%dT%H%M%SZ)
dest="$BACKUP_DIR/$stamp"
mkdir -p "$dest"
chown streamly "$dest" 2>/dev/null || true

# 1. Database: consistent snapshot without stopping Streamly.
# shellcheck disable=SC1090
( set -a; . "$ENV_FILE"; set +a; cd "$DATA_DIR" && \
  runuser -u streamly -- /opt/streamly/streamly artisan streamly:backup --output "$dest/streamly.db" >/dev/null )

# 2. Storage, without what is large and rebuilt anyway: per-run FFmpeg logs,
#    partial uploads, thumbnails, and the render files of running overlays.
tar -C "$DATA_DIR/storage" --exclude='./logs' --exclude='./app/media/.uploads' \
    --exclude='./app/media/.thumbs' --exclude='./app/overlay-runs' --exclude='./framework' \
    --exclude='./backups' --exclude='./previews' --exclude='./iptv' -czf "$dest/storage.tar.gz" .

# 3. Checksums, so a restore can tell a damaged copy before using it.
( cd "$dest" && sha256sum streamly.db storage.tar.gz > SHA256SUMS )

find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -mtime +"$KEEP_DAYS" -exec rm -rf {} +
echo "backup written to $dest"
