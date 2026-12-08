#!/bin/sh
# Restore a backup made by streamly-backup.sh into an EMPTY database and
# storage directory. Stop Streamly first. Uses the same PG* variables.
#
#   streamly-restore.sh /var/backups/streamly/20261208T030000Z
set -eu
src=${1:?usage: streamly-restore.sh BACKUP_DIR}
: "${STREAMLY_STORAGE:=/var/lib/streamly/storage}"

( cd "$src" && sha256sum -c SHA256SUMS )

if [ -n "$(psql -tAc "SELECT 1 FROM information_schema.tables WHERE table_name = 'broadcasts'")" ]; then
  echo "refusing to restore: the target database already has Streamly tables" >&2
  exit 1
fi
pg_restore --no-owner --exit-on-error --dbname="$PGDATABASE" "$src/streamly.dump"

mkdir -p "$STREAMLY_STORAGE"
tar -C "$STREAMLY_STORAGE" -xzf "$src/storage.tar.gz"
echo "restored. Start Streamly with the SAME APP_KEY the backup was made with."
