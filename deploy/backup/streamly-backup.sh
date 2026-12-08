#!/bin/sh
# Back up Streamly: the PostgreSQL database (custom format) and the storage
# directory (media library, fonts, overlay renders). Keeps KEEP_DAYS of backups.
#
#   STREAMLY_STORAGE=/var/lib/streamly/storage BACKUP_DIR=/var/backups/streamly \
#   PGHOST=127.0.0.1 PGUSER=streamly PGDATABASE=streamly PGPASSWORD=... streamly-backup.sh
#
# APP_KEY is NOT in the backup and must be kept separately: without it the
# stream keys in the database cannot be decrypted.
set -eu

: "${BACKUP_DIR:=/var/backups/streamly}"
: "${STREAMLY_STORAGE:=/var/lib/streamly/storage}"
: "${KEEP_DAYS:=14}"

umask 077
stamp=$(date -u +%Y%m%dT%H%M%SZ)
dest="$BACKUP_DIR/$stamp"
mkdir -p "$dest"

# 1. Database: consistent snapshot without stopping Streamly.
pg_dump --format=custom --no-owner --file="$dest/streamly.dump"

# 2. Storage, without what is large and rebuilt anyway: per-run FFmpeg logs,
#    partial uploads, thumbnails, and the render files of running overlays.
tar -C "$STREAMLY_STORAGE" --exclude='./logs' --exclude='./app/media/.uploads' \
    --exclude='./app/media/.thumbs' --exclude='./app/overlay-runs' --exclude='./framework' \
    -czf "$dest/storage.tar.gz" .

# 3. Checksums, so a restore can tell a damaged copy before using it.
( cd "$dest" && sha256sum streamly.dump storage.tar.gz > SHA256SUMS )

find "$BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -mtime +"$KEEP_DAYS" -exec rm -rf {} +
echo "backup written to $dest"
