#!/bin/sh
# Container entrypoint: first-run setup, then Streamly.
#
# Everything persistent lives in /app/storage (mount a volume there): the
# encrypted database, media, and the generated keys in /app/storage/.keys.
# APP_KEY / DB_KEY from the environment win over the generated ones.
set -eu

STORAGE=/app/storage
KEYS="$STORAGE/.keys"

case "${1:-serve}" in
	version|healthcheck|agent) exec /app/streamly "$@" ;;   # need no keys
esac

umask 077
if [ ! -f "$KEYS" ]; then
	{
		echo "APP_KEY=$(head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n')"
		echo "DB_KEY=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')"
	} >"$KEYS"
	echo "streamly: generated APP_KEY and DB_KEY in $KEYS (back this file up)"
fi
env_app_key="${APP_KEY:-}" env_db_key="${DB_KEY:-}"
# shellcheck disable=SC1090
. "$KEYS"
export APP_KEY="${env_app_key:-$APP_KEY}"
export DB_KEY="${env_db_key:-$DB_KEY}"
export DB_DATABASE="${DB_DATABASE:-$STORAGE/streamly.db}"
umask 022

# Any other command runs with the keys loaded, e.g.
#   docker exec streamly /app/entrypoint.sh artisan streamly:backup
if [ "${1:-serve}" != serve ]; then
	exec /app/streamly "$@"
fi

/app/streamly artisan migrate
/app/streamly artisan db:seed --force --seeder RolesAndPermissionsSeeder >/dev/null
/app/streamly artisan db:seed --force --seeder EncodingProfilesSeeder >/dev/null

# First start: create the admin. The password is printed once, to the log.
if [ ! -f "$STORAGE/.admin-created" ] && [ -n "${STREAMLY_ADMIN_EMAIL:-}" ]; then
	pw="${STREAMLY_ADMIN_PASSWORD:-$(tr -dc 'A-Za-z0-9' </dev/urandom | head -c 20 || true)}"
	if STREAMLY_OWNER_PASSWORD="$pw" /app/streamly artisan streamly:create-owner --email "$STREAMLY_ADMIN_EMAIL" --name Admin; then
		: >"$STORAGE/.admin-created"
		[ -z "${STREAMLY_ADMIN_PASSWORD:-}" ] && echo "streamly: admin $STREAMLY_ADMIN_EMAIL, password: $pw (change it after logging in)"
	fi
fi

exec /app/streamly
