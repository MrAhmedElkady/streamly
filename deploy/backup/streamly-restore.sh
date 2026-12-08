#!/bin/sh
# Restore a backup made by streamly-backup.sh. Stops Streamly, keeps the
# current database as streamly.db.before-restore, and starts it again.
# The backup only opens with the DB_KEY it was made with.
#
#   sudo deploy/backup/streamly-restore.sh /var/backups/streamly/20261208T030000Z
set -eu
src=${1:?usage: streamly-restore.sh BACKUP_DIR}
: "${DATA_DIR:=/var/lib/streamly}"

( cd "$src" && sha256sum -c SHA256SUMS )

systemctl stop streamly
for f in streamly.db streamly.db-wal streamly.db-shm; do
  if [ -f "$DATA_DIR/$f" ]; then mv -f "$DATA_DIR/$f" "$DATA_DIR/$f.before-restore"; fi
done
install -o streamly -g streamly -m 0600 "$src/streamly.db" "$DATA_DIR/streamly.db"
tar -C "$DATA_DIR/storage" -xzf "$src/storage.tar.gz"
chown -R streamly:streamly "$DATA_DIR/storage"
systemctl start streamly
echo "restored from $src (previous database kept as $DATA_DIR/streamly.db.before-restore)"
