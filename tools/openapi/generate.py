#!/usr/bin/env python3
"""Generate docs/api/openapi.yaml from routes/web.go.

Paths, methods and required permissions come from the route table, so the
spec cannot drift from what is registered (tests/feature/openapi_test.go
fails when a route is missing). Summaries and request bodies are kept here.

    python3 tools/openapi/generate.py
"""
import json
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
ROUTES = os.path.join(ROOT, "routes", "web.go")
OUT = os.path.join(ROOT, "docs", "api", "openapi.yaml")

SUMMARIES = {
    "GET /auth/csrf": "Get the CSRF token for this session",
    "POST /auth/login": "Sign in with email and password",
    "GET /auth/me": "Current user, roles and permissions",
    "POST /auth/logout": "Sign out",
    "GET /system/info": "Application name, environment and framework version",
    "GET /system/capabilities": "Detected FFmpeg version, encoders, protocols and filters",
    "GET /encoding-profiles": "Encoding profiles",
    "GET /sources": "List sources",
    "GET /sources/{id}": "Get a source (URL credentials redacted)",
    "POST /sources": "Create a source",
    "PUT /sources/{id}": "Update a source",
    "DELETE /sources/{id}": "Delete a source",
    "POST /sources/{id}/probe": "Probe a source with ffprobe now",
    "GET /sources/{id}/preview/{file}": "Live 360p HLS preview of a source (index.m3u8 starts it; segments follow). Stops when idle",
    "GET /system/update": "Running version, latest release, update progress (?refresh=1 checks GitHub now)",
    "POST /system/update": "Install a release through the install.sh updater (owner; body {version})",
    "POST /sources/m3u": "Read a small IPTV/M3U playlist (URL max 16 MB, or text) and list its channels; saves nothing. Use /iptv-playlists for big lists",
    "GET /iptv-playlists": "Saved IPTV playlists with download status and counts",
    "POST /iptv-playlists": "Save a playlist from a URL, a chunked upload or text; downloads and indexes in the background (any size up to STREAMLY_PLAYLIST_MAX_MB)",
    "GET /iptv-playlists/{id}": "A playlist with its groups (in playlist order, ?kind=live|movie|series) and counts per kind",
    "GET /iptv-playlists/{id}/channels": "One page of channels: ?group=&kind=live|movie|series&search=&page=1&per_page=100 (max 500); meta has total and pages. URLs are shown with credentials hidden",
    "POST /iptv-playlists/{id}/refresh": "Download a URL playlist again; the old copy stays browsable until the new one is ready",
    "POST /iptv-playlists/{id}/import": "Add chosen channels ({indexes}) or a whole group ({group}, up to 200) as sources",
    "DELETE /iptv-playlists/{id}": "Delete a saved playlist (sources added from it stay)",
    "GET /iptv-playlists/{id}/channels/{index}/url": "A channel's full link, for copying (includes the account's credentials)",
    "GET /iptv-playlists/{id}/channels/{index}/preview/{file}": "Play a channel: index.m3u8 starts a light 360p HLS preview, then its segments",
    "DELETE /iptv-playlists/{id}/channels/{index}/preview": "Stop a channel preview now (frees the IPTV connection)",
    "DELETE /sources/{id}/preview": "Stop a source preview now (frees the IPTV connection)",
    "GET /sources/{id}/frame": "JPEG: the latest frame of the source from a broadcast using it on this server (about 1 per second)",
    "POST /sources/import": "Create sources from chosen playlist channels (up to 200); probed one at a time",
    "GET /sources/{id}/snapshot": "Current frame of a source as JPEG (studio background)",
    "GET /destination-platforms": "Supported platforms and their ingest URLs",
    "GET /destinations": "List destinations (stream keys never returned)",
    "GET /destinations/{id}": "Get a destination",
    "POST /destinations": "Create a destination",
    "PUT /destinations/{id}": "Update a destination",
    "DELETE /destinations/{id}": "Delete a destination",
    "POST /destinations/{id}/test": "Test reachability and the stream key without going live",
    "GET /destinations/{id}/history": "Recent outputs to this destination",
    "GET /media": "List media assets",
    "GET /media/{id}": "Get a media asset",
    "GET /media/{id}/file": "Download a media asset",
    "GET /media/{id}/thumbnail": "Thumbnail of a media asset",
    "PUT /media/{id}": "Rename or move a media asset",
    "DELETE /media/{id}": "Delete a media asset",
    "POST /media-uploads": "Begin a chunked upload",
    "GET /media-uploads/{upload}": "Upload progress (bytes received)",
    "PUT /media-uploads/{upload}": "Send one chunk (Content-Range, at most 4 MB)",
    "POST /media-uploads/{upload}/complete": "Finish an upload: content is sniffed, validated and stored",
    "GET /media-folders": "List media folders",
    "POST /media-folders": "Create a media folder",
    "PUT /media-folders/{id}": "Rename a media folder",
    "DELETE /media-folders/{id}": "Delete an empty media folder",
    "GET /fonts": "Fonts available to overlays, with script coverage",
    "GET /fonts/{id}/file": "Font file (studio preview)",
    "GET /overlay-templates": "List overlay templates",
    "GET /overlay-templates/{id}": "Get an overlay template with its scene",
    "POST /overlay-templates": "Create an overlay template",
    "PUT /overlay-templates/{id}": "Update an overlay template",
    "DELETE /overlay-templates/{id}": "Delete an overlay template",
    "POST /overlay-templates/{id}/duplicate": "Duplicate an overlay template",
    "POST /overlay-preview": "Render a scene to PNG with FFmpeg (the exact on-air output)",
    "GET /servers": "Streaming servers with their latest metrics",
    "GET /servers/{id}/metrics": "Metric history of a server",
    "POST /servers/enrollment-tokens": "Create a one-time agent enrollment token (30 minutes), with the installer URL and this panel's release for the one-line install: curl -fsSL {install_script_url} | sudo bash -s -- --agent --server URL --token TOKEN --version VERSION",
    "DELETE /servers/{id}": "Remove a remote server",
    "PATCH /servers/{id}": "Rename a server and set its description (what it carries)",
    "POST /servers/{id}/update": "Update a remote server's agent to this panel's release; it downloads it, checks the checksum and restarts (stop its broadcasts first)",
    "GET /events/recent": "Recent broadcast events across all broadcasts",
    "GET /schedules": "List schedules",
    "GET /schedules/calendar": "Expanded schedule occurrences in a date range",
    "POST /schedules": "Create a schedule",
    "PUT /schedules/{id}": "Update a schedule",
    "DELETE /schedules/{id}": "Delete a schedule",
    "POST /system/backup/export": "Download an encrypted full backup (form post: passphrase, media, iptv, _token); streams the .stbk file",
    "POST /system/backup/check": "Take an uploaded backup ({upload_id} from POST /media-uploads, {passphrase}) and read its summary without changing anything",
    "POST /system/backup/restore": "Replace everything with the checked backup ({passphrase, confirm: \"RESTORE\"}); runs in the background and signs everyone out (202)",
    "GET /system/backup/restore": "Progress of the last restore",
    "POST /system/migration/key": "Make a migration key so another Streamly server can copy this one (shown once, valid 24 hours)",
    "POST /system/migration/connect": "Check the old server's address and migration key and say what would move",
    "POST /system/migration": "Copy everything from the old server, replacing this server's data ({address, key, media, confirm: \"MOVE\"}); runs in the background and signs everyone out (202)",
    "GET /system/migration": "Progress of the last move, with each IPTV playlist's copy",
    "GET /system/server": "Server address (domain, HTTPS, port, change status) and email settings (owner)",
    "PUT /system/server/address": "Switch to a domain with automatic HTTPS ({domain}) or none ({domain: \"\"}), and/or a port; applied by root like updates, rolled back if the panel doesn't come back (202)",
    "PUT /system/server/mail": "Email server (SMTP) for notifications; an empty password keeps the current one, an empty host turns email off",
    "POST /system/server/mail/test": "Send a test email to yourself",
    "GET /team": "Members of your account's team with their roles; meta has the roles you may give, the plan and usage",
    "POST /team": "Add a team member (name, email, password, role from meta.roles); they share the account's data within their role",
    "PUT /team/{id}": "Change a member's role, name, email, password (empty keeps it) or disabled",
    "DELETE /team/{id}": "Remove a member: they can't sign in, their tokens and Telegram links end",
    "GET /telegram": "The Streamly bot (set up? @name) and your linked Telegram chats",
    "PUT /telegram/bot": "Set the Streamly bot's token from @BotFather (checked with Telegram), or remove it with an empty token",
    "POST /telegram/link": "A one-time code (15 minutes) and t.me link that links a Telegram chat to your account",
    "DELETE /telegram/links/{id}": "Unlink one of your Telegram chats",
    "GET /api-tokens": "Your API tokens (never the secrets)",
    "POST /api-tokens": "Create an API token; the response holds the secret, shown only this once",
    "DELETE /api-tokens/{id}": "Revoke an API token now",
    "GET /account": "The signed-in account: plan, expiry, usage, and whether it sees every account",
    "GET /accounts": "All user accounts with role, plan, expiry and usage (owner)",
    "POST /accounts": "Create an account: a customer (own data, plan limits) or staff (admin, operator, viewer, owner)",
    "GET /accounts/{id}": "One account with role, plan and usage",
    "PUT /accounts/{id}": "Edit an account: email, password (empty keeps it), role, plan, expiry, disabled",
    "POST /accounts/{id}/renew": "Extend an account by its plan's duration, or by {days}",
    "DELETE /accounts/{id}": "Delete an account; its broadcasts stop",
    "GET /plans": "Plans (limits for customer accounts; 0 = unlimited)",
    "POST /plans": "Create a plan",
    "PUT /plans/{id}": "Update a plan",
    "DELETE /plans/{id}": "Delete a plan no account uses",
    "GET /notifications": "Notifications for the current user",
    "POST /notifications/{id}/read": "Mark a notification read",
    "GET /notification-channels": "Your notification channels (secrets redacted); meta lists the events you can choose",
    "POST /notification-channels": "Create a notification channel",
    "PUT /notification-channels/{id}": "Update a notification channel",
    "DELETE /notification-channels/{id}": "Delete a notification channel",
    "POST /notification-channels/{id}/test": "Send a test notification",
    "GET /analytics": "Totals, daily series, destination reliability and host load for a range",
    "GET /analytics/runs.csv": "Runs in a range as CSV",
    "GET /settings": "Settings; server environment only with settings.manage",
    "PUT /settings/{key}": "Change one setting",
    "GET /broadcasts-export": "Export configuration as JSON (no stream keys)",
    "POST /broadcasts-import": "Import configuration exported by another Streamly",
    "GET /broadcasts": "List broadcasts with live status",
    "GET /broadcasts/{id}": "Get a broadcast",
    "GET /broadcasts/{id}/runs": "Runs of a broadcast",
    "GET /broadcasts/{id}/events": "Lifecycle events of a broadcast",
    "GET /broadcasts/{id}/logs": "Recent FFmpeg log lines",
    "GET /broadcasts/{id}/logs/download": "Full FFmpeg log of a run (?run=ID), secrets redacted",
    "GET /broadcasts/{id}/statistics": "Bitrate, FPS and speed series",
    "POST /broadcasts": "Create a broadcast",
    "PUT /broadcasts/{id}": "Update a broadcast",
    "DELETE /broadcasts/{id}": "Delete a broadcast (must be stopped)",
    "POST /broadcasts/{id}/duplicate": "Duplicate a broadcast",
    "POST /broadcasts/{id}/start": "Start a broadcast",
    "POST /broadcasts/{id}/stop": "Stop a broadcast",
    "POST /broadcasts/{id}/restart": "Restart a broadcast",
    "POST /broadcasts/{id}/adjust": "Change quality (encoding profile), primary source or overlay; a running broadcast restarts to apply it",
    "GET /broadcasts/{id}/overlay-text": "Overlay texts that can change while live",
    "PUT /broadcasts/{id}/overlay-text": "Change an overlay text while live",
}

BODIES = {
    "POST /auth/login": "LoginInput",
    "POST /sources": "SourceInput", "PUT /sources/{id}": "SourceInput",
    "GET /system/update": "Running version, latest release, update progress (?refresh=1 checks GitHub now)",
    "POST /system/update": "Install a release through the install.sh updater (owner; body {version})",
    "POST /sources/m3u": "M3UInput", "POST /sources/import": "ChannelImport",
    "POST /iptv-playlists": "PlaylistInput", "POST /iptv-playlists/{id}/import": "PlaylistImport",
    "POST /broadcasts/{id}/adjust": "BroadcastAdjust",
    "POST /destinations": "DestinationInput", "PUT /destinations/{id}": "DestinationInput",
    "POST /broadcasts": "BroadcastInput", "PUT /broadcasts/{id}": "BroadcastInput",
    "POST /schedules": "ScheduleInput", "PUT /schedules/{id}": "ScheduleInput",
    "POST /notification-channels": "ChannelInput", "PUT /notification-channels/{id}": "ChannelInput",
    "POST /overlay-templates": "TemplateInput", "PUT /overlay-templates/{id}": "TemplateInput",
    "POST /accounts": "AccountInput", "PUT /accounts/{id}": "AccountInput",
    "POST /plans": "PlanInput", "PUT /plans/{id}": "PlanInput",
    "POST /api-tokens": "TokenInput",
    "PATCH /servers/{id}": "ServerEdit",
    "PUT /telegram/bot": "BotToken",
    "POST /team": "AccountInput", "PUT /team/{id}": "AccountInput",
    "PUT /system/server/address": "AddressInput", "PUT /system/server/mail": "MailInput",
    "POST /system/backup/export": "BackupExport", "POST /system/backup/check": "BackupFile", "POST /system/backup/restore": "BackupFile",
    "POST /system/migration/connect": "MigrationInput", "POST /system/migration": "MigrationInput",
}

CONFLICTS = {"POST /broadcasts/{id}/start", "POST /broadcasts/{id}/restart", "DELETE /broadcasts/{id}",
             "DELETE /media-folders/{id}", "DELETE /sources/{id}", "DELETE /destinations/{id}"}

COMPONENTS = {
    "securitySchemes": {
        "session": {"type": "apiKey", "in": "cookie", "name": "streamly_session",
                    "description": "Session cookie from POST /auth/login."},
        "apiToken": {"type": "http", "scheme": "bearer", "bearerFormat": "stly_…",
                     "description": "API token from Settings → API tokens (or POST /api-tokens). Send `Authorization: Bearer stly_…` on every request; no session cookie or CSRF token is needed. A token acts as its user, limited to its abilities, and can never manage tokens or accounts."},
        "metricsToken": {"type": "http", "scheme": "bearer", "description": "STREAMLY_METRICS_TOKEN"},
    },
    "parameters": {
        "Csrf": {"name": "X-CSRF-TOKEN", "in": "header", "required": False, "schema": {"type": "string"},
                 "description": "Session (web app) clients only, on POST/PUT/DELETE. Not needed with an API token. A stale token yields 419: fetch a new one and retry once."},
    },
    "schemas": {
        "Error": {"type": "object", "required": ["error"], "properties": {"error": {"type": "object", "required": ["code", "message"], "properties": {
            "code": {"type": "string", "enum": ["validation_failed", "unauthenticated", "forbidden", "not_found", "conflict", "rate_limited", "internal_error", "unavailable"]},
            "message": {"type": "string", "description": "Written for the person using the app."},
            "fields": {"type": "object", "additionalProperties": {"type": "array", "items": {"type": "string"}}, "description": "Per-field messages (validation_failed)."},
            "request_id": {"type": "string"}}}}},
        "Data": {"type": "object", "required": ["data"], "properties": {"data": {}}},
        "BackupExport": {"type": "object", "required": ["passphrase"], "properties": {
            "passphrase": {"type": "string", "minLength": 10, "writeOnly": True, "description": "Needed to restore; Streamly doesn't keep it"},
            "media": {"type": "boolean", "description": "Include media files (images, videos, fonts)"},
            "iptv": {"type": "boolean", "description": "Include IPTV playlists added by URL, as their link (they download again on restore)"}}},
        "BackupFile": {"type": "object", "required": ["passphrase"], "properties": {
            "upload_id": {"type": "string", "description": "check: the finished chunked upload of the .stbk file"},
            "passphrase": {"type": "string", "writeOnly": True},
            "confirm": {"type": "string", "description": "restore: must be RESTORE"}}},
        "ServerEdit": {"type": "object", "required": ["name"], "properties": {
            "name": {"type": "string", "maxLength": 80}, "description": {"type": "string", "maxLength": 1000}}},
        "MigrationInput": {"type": "object", "required": ["address", "key"], "properties": {
            "address": {"type": "string", "description": "The old server: IP:PORT (http) or https://panel.example.com"},
            "key": {"type": "string", "writeOnly": True, "description": "smig_… from the old server (Settings → Backup). It is never sent over the network: requests are signed with it and answers encrypted with it"},
            "media": {"type": "boolean", "description": "start: copy media files too (default true)"},
            "confirm": {"type": "string", "description": "start: must be MOVE"}}},
        "AddressInput": {"type": "object", "properties": {
            "domain": {"type": "string", "description": "e.g. live.example.com (must already resolve here); empty = no domain, http://IP:PORT"},
            "port": {"type": "integer", "minimum": 1024, "maximum": 65535, "description": "Port Streamly listens on; 0 keeps it"}}},
        "MailInput": {"type": "object", "properties": {
            "host": {"type": "string"}, "port": {"type": "integer"}, "username": {"type": "string"},
            "password": {"type": "string", "writeOnly": True, "description": "Empty keeps the current one"},
            "from_address": {"type": "string", "format": "email"}, "from_name": {"type": "string"}}},
        "BotToken": {"type": "object", "required": ["token"], "properties": {
            "token": {"type": "string", "writeOnly": True, "description": "From @BotFather; empty removes the bot"}}},
        "TokenInput": {"type": "object", "required": ["name"], "properties": {
            "name": {"type": "string", "maxLength": 80},
            "scope": {"type": "string", "enum": ["full", "read", "control", "custom"], "description": "full: everything you can do; read: view only; control: view and start/stop broadcasts; custom: the abilities listed"},
            "abilities": {"type": "array", "items": {"type": "string"}, "description": "custom: permission keys such as broadcasts.control"},
            "expires_in_days": {"type": "integer", "minimum": 0, "maximum": 3650, "description": "0 = never"}}},
        "AccountInput": {"type": "object", "required": ["email"], "properties": {
            "name": {"type": "string", "maxLength": 120}, "email": {"type": "string", "format": "email"},
            "password": {"type": "string", "minLength": 12, "writeOnly": True, "description": "Required on create; empty on update keeps it"},
            "role": {"type": "string", "enum": ["customer", "admin", "operator", "viewer", "owner"], "description": "customer (default) sees only its own data"},
            "plan_id": {"type": ["string", "null"], "format": "uuid"},
            "expires_at": {"type": ["string", "null"], "description": "RFC 3339 or YYYY-MM-DD; empty = never. Omitted on create with a plan = now + the plan's duration"},
            "disabled": {"type": "boolean"}, "notes": {"type": "string", "maxLength": 2000}}},
        "PlanInput": {"type": "object", "required": ["name"], "description": "Every limit: 0 = unlimited", "properties": {
            "name": {"type": "string", "maxLength": 80}, "description": {"type": "string"},
            "max_live_broadcasts": {"type": "integer"}, "max_broadcasts": {"type": "integer"},
            "max_sources": {"type": "integer"}, "max_destinations": {"type": "integer"},
            "max_storage_mb": {"type": "integer"}, "max_height": {"type": "integer", "description": "e.g. 720 or 1080"},
            "max_bitrate_kbps": {"type": "integer"}, "duration_days": {"type": "integer", "description": "Length of a subscription period"}}},
        "LoginInput": {"type": "object", "required": ["email", "password"], "properties": {
            "email": {"type": "string", "format": "email", "maxLength": 254}, "password": {"type": "string", "maxLength": 1024}}},
        "SourceInput": {"type": "object", "required": ["name", "type"], "properties": {
            "name": {"type": "string"},
            "type": {"type": "string", "enum": ["hls", "rtmp", "srt", "file", "playlist"]},
            "url": {"type": "string", "description": "hls/rtmp/srt. Checked against the egress policy (no private addresses unless allowed)."},
            "file_path": {"type": "string", "description": "file: absolute path on the server"},
            "asset_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}, "description": "playlist: videos in play order"},
            "options": {"type": "object", "properties": {"timeout_seconds": {"type": "integer"}, "reconnect": {"type": "boolean"}, "loop": {"type": "boolean"},
                "user_agent": {"type": "string", "maxLength": 512, "description": "hls (any http/https input): User-Agent header"},
                "referer": {"type": "string", "maxLength": 2048, "description": "hls: Referer header (http/https URL)"}}}}},
        "M3UInput": {"type": "object", "description": "One of url (fetched by the server, max 16 MB, egress policy applies) or content (max 3 MB).", "properties": {
            "url": {"type": "string"}, "content": {"type": "string"}}},
        "ChannelImport": {"type": "object", "required": ["channels"], "properties": {
            "channels": {"type": "array", "maxItems": 200, "items": {"type": "object", "required": ["name", "url"], "properties": {
                "name": {"type": "string"}, "url": {"type": "string"}, "user_agent": {"type": "string"}, "referer": {"type": "string"}}}}}},
        "PlaylistInput": {"type": "object", "description": "One of url (downloaded by the server through the egress policy), upload_id (a finished POST /media-uploads chunked upload, not completed) or content (max 3 MB).", "properties": {
            "name": {"type": "string", "maxLength": 120}, "url": {"type": "string"}, "upload_id": {"type": "string"}, "content": {"type": "string"},
            "user_agent": {"type": "string", "maxLength": 512, "description": "Sent when downloading the list, and to channels without their own"}}},
        "PlaylistImport": {"type": "object", "description": "indexes (up to 200) or group.", "properties": {
            "indexes": {"type": "array", "maxItems": 200, "items": {"type": "integer"}}, "group": {"type": "string"}}},
        "BroadcastAdjust": {"type": "object", "description": "Only the fields given change.", "properties": {
            "encoding_profile_id": {"type": "string", "format": "uuid"}, "primary_source_id": {"type": "string", "format": "uuid"},
            "overlay_template_id": {"type": "string", "description": "Overlay id, or empty to remove the overlay"}}},
        "DestinationInput": {"type": "object", "required": ["name", "platform", "rtmp_url"], "properties": {
            "name": {"type": "string"},
            "platform": {"type": "string", "description": "See GET /destination-platforms"},
            "rtmp_url": {"type": "string", "description": "rtmp:// or rtmps://"},
            "stream_key": {"type": ["string", "null"], "writeOnly": True,
                           "description": "Encrypted at rest and never returned. Omit or null to keep the current key; empty string clears it."},
            "encoding_profile_id": {"type": ["string", "null"], "format": "uuid"},
            "enabled": {"type": "boolean"}}},
        "RecoveryPolicy": {"type": "object", "properties": {
            "enabled": {"type": "boolean"}, "max_attempts": {"type": "integer", "description": "0 = unlimited"},
            "initial_backoff_secs": {"type": "integer"}, "max_backoff_secs": {"type": "integer"},
            "reset_after_secs": {"type": "integer"}, "use_fallback_source": {"type": "boolean"}}},
        "BroadcastInput": {"type": "object", "required": ["name", "primary_source_id", "destination_ids"], "properties": {
            "name": {"type": "string"}, "description": {"type": "string"},
            "encoding_profile_id": {"type": "string", "format": "uuid"},
            "primary_source_id": {"type": "string", "format": "uuid"},
            "fallback_source_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}},
            "destination_ids": {"type": "array", "items": {"type": "string", "format": "uuid"}},
            "destination_profiles": {"type": "object", "additionalProperties": {"type": "string", "format": "uuid"},
                                     "description": "Per-destination encoding profile override"},
            "output_strategy": {"type": "string", "enum": ["auto", "tee", "fanout"]},
            "recovery_policy": {"$ref": "#/components/schemas/RecoveryPolicy"},
            "overlay_template_id": {"type": ["string", "null"], "format": "uuid"},
            "server_id": {"type": ["string", "null"], "format": "uuid", "description": "null = the control plane's own server"}}},
        "ScheduleInput": {"type": "object", "required": ["broadcast_id", "kind", "timezone", "starts_at"], "properties": {
            "broadcast_id": {"type": "string", "format": "uuid"},
            "kind": {"type": "string", "enum": ["once", "recurring"]},
            "timezone": {"type": "string", "description": "IANA name, e.g. Africa/Cairo"},
            "starts_at": {"type": "string", "description": "Local wall time in timezone, e.g. 2026-12-09T20:00"},
            "rrule": {"type": "string", "description": "recurring: RFC 5545 rule without DTSTART, e.g. FREQ=WEEKLY;BYDAY=MO,WE"},
            "duration_seconds": {"type": ["integer", "null"], "description": "Stop after this long; null = run until stopped"},
            "enabled": {"type": "boolean"}}},
        "ChannelInput": {"type": "object", "required": ["type", "name"], "properties": {
            "type": {"type": "string", "enum": ["email", "telegram", "webhook"]},
            "name": {"type": "string"},
            "config": {"type": "object", "description": "Type-specific; secrets are encrypted. Omit on update to keep. "
                       "email {to: [addresses]}; telegram {chat_id, bot_token} (bot_token may be empty when the server runs the Streamly bot); "
                       "webhook {url, secret}."},
            "enabled": {"type": "boolean"},
            "events": {"type": "array", "items": {"type": "string"}, "description": "Event types from GET /notification-channels meta.events"},
            "throttle_seconds": {"type": "integer"},
            "all_accounts": {"type": "boolean", "description": "Staff only: every account's events (true) or only your own broadcasts"}}},
        "TemplateInput": {"type": "object", "required": ["name", "scene"], "properties": {
            "name": {"type": "string"}, "description": {"type": "string"},
            "scene": {"type": "object", "description": "Scene document: canvas size and elements (text, image, svg, shape, clock, ticker), validated server-side."}}},
    },
    "responses": {
        "Ok": {"description": "OK", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Data"}}}},
        "Error": {"description": "Error", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}},
    },
}

ROUTE_RE = re.compile(r'r(?:\.Middleware\((?P<mw>(?:[^()]|\([^()]*\))*)\))?\.(?P<verb>Get|Post|Put|Patch|Delete)\("(?P<path>[^"]+)"')
PERM_RE = re.compile(r'can\("([^"]+)"\)')


def parse_routes():
    text = open(ROUTES).read()
    start = text.index('router.Prefix("api/v1")')
    end = text.index("\n// Agents")
    out = []
    for line in text[start:end].splitlines():
        m = ROUTE_RE.search(line.strip())
        if not m:
            continue
        perm = PERM_RE.search(m.group("mw") or "")
        out.append((m.group("verb").upper(), "/" + m.group("path"), perm.group(1) if perm else None))
    return out


TAG_OF = {
    "broadcasts": "Broadcasts", "sources": "Sources", "iptv": "IPTV playlists", "destinations": "Destinations",
    "destination": "Destinations", "media": "Media", "fonts": "Media", "overlay": "Studio overlays", "schedules": "Schedules",
    "notification": "Notifications", "notifications": "Notifications", "telegram": "Notifications",
    "accounts": "Accounts and teams", "account": "Accounts and teams", "plans": "Accounts and teams", "team": "Accounts and teams",
    "api": "API tokens", "auth": "Authentication", "servers": "Servers", "events": "Servers", "analytics": "Analytics",
    "system": "System", "settings": "System", "encoding": "System",
}

TAGS = [
    {"name": "Broadcasts", "description": "A broadcast takes a source, encodes it once (with its Studio overlay) and sends it to its destinations. Start, stop, restart, adjust it on air, and read its runs, events, logs and statistics."},
    {"name": "Sources", "description": "What broadcasts play: HLS/IPTV links, RTMP and SRT inputs, media files and playlists. Probe them, preview them, take a frame."},
    {"name": "IPTV playlists", "description": "Saved M3U lists of any size, browsed by group and kind, with channels added as sources."},
    {"name": "Destinations", "description": "Where broadcasts go: Telegram, YouTube, Facebook, Twitch, Kick or any RTMP(S)/SRT server. Stream keys are write-only."},
    {"name": "Media", "description": "The media library: images, videos, audio and fonts, uploaded in resumable chunks."},
    {"name": "Studio overlays", "description": "Overlay scenes (text, images, tickers, clocks) drawn on the video, with a real FFmpeg preview."},
    {"name": "Schedules", "description": "Start broadcasts automatically, once or on a repeating rule, optionally for a set duration."},
    {"name": "Notifications", "description": "The in-app inbox, your alert channels (Telegram, email, webhook) and the Streamly Telegram bot."},
    {"name": "Accounts and teams", "description": "Your account's plan and usage, your team, and (owner) every account and plan."},
    {"name": "API tokens", "description": "Tokens for scripts, bots and AI agents: Authorization: Bearer stly_…"},
    {"name": "Authentication", "description": "Session sign-in for the web app. API clients use a token instead."},
    {"name": "Servers", "description": "Streaming servers (this one and remote agents), their load, and recent events."},
    {"name": "Analytics", "description": "Streaming time, reliability per destination and server load over a period."},
    {"name": "System", "description": "Version and updates, FFmpeg capabilities, encoding profiles, settings, server address, email, backups."},
]

EXAMPLES = {
    "GET /broadcasts": {"data": [{"id": "01a2…", "name": "Match night", "status": "live", "encoding_profile": {"id": "01a1…", "name": "1080p 30fps (4.5 Mbps)"},
        "current_run": {"id": "01a3…", "status": "live", "attempt": 1, "live_at": "2026-12-10 20:00:04.120"},
        "sources": [{"role": "primary", "source": {"id": "01a4…", "name": "beIN Sports 1", "type": "hls"}}],
        "destinations": [{"enabled": True, "destination": {"id": "01a5…", "name": "Telegram channel", "platform": "telegram"}}]}]},
    "POST /broadcasts/{id}/start": {"data": {"id": "01a3…", "status": "starting", "attempt": 1, "trigger": "api"}},
    "POST /broadcasts/{id}/stop": {"data": {"stopped": True}},
    "GET /sources": {"data": [{"id": "01a4…", "name": "beIN Sports 1", "type": "hls", "url": "http://provider.example/live/user/****/1234.ts",
        "health_status": "healthy", "probe": {"video": {"codec": "h264", "width": 1920, "height": 1080, "fps": 25}, "audio": {"codec": "aac"}}}]},
    "GET /destinations": {"data": [{"id": "01a5…", "name": "Telegram channel", "platform": "telegram", "rtmp_url": "rtmps://dc4-1.rtmp.t.me/s/",
        "has_stream_key": True, "stream_key_hint": "****6789", "enabled": True, "health_status": "healthy"}]},
    "GET /account": {"data": {"all_accounts": False, "tenant_id": "01a6…", "account_name": "Cairo Sports", "is_holder": True,
        "plan": {"name": "Basic", "max_live_broadcasts": 2, "max_sources": 20}, "expires_at": "2027-01-09 21:35:26",
        "usage": {"live_broadcasts": 1, "broadcasts": 4, "sources": 9, "destinations": 3, "storage_bytes": 52428800, "members": 2}}},
    "POST /api-tokens": {"data": {"token": {"id": "01a7…", "name": "Telegram bot", "prefix": "stly_ZPgp", "abilities": ["broadcasts.view", "broadcasts.control"]},
        "secret": "stly_ZPgp…(40 characters, shown once)"}},
    "GET /auth/me": {"data": {"user": {"id": "01a6…", "name": "Ahmed", "email": "you@example.com"}, "roles": ["customer"],
        "permissions": ["broadcasts.view", "broadcasts.control"], "csrf_token": ""}},
}


def operation_id(verb, path):
    words = [verb.lower()] + [("by_" + w[1:-1]) if w.startswith("{") else w for w in path.strip("/").replace("-", "_").split("/") if w]
    return "_".join(words)


def operation(verb, path, perm):
    key = f"{verb} {path}"
    public = key in ("GET /auth/csrf", "POST /auth/login")
    first = path.strip("/").split("/")[0].split("-")[0]
    op = {"summary": SUMMARIES.get(key, key), "tags": [TAG_OF.get(first, first.capitalize())], "operationId": operation_id(verb, path)}
    if key in EXAMPLES:
        op["x-example-response"] = EXAMPLES[key]
    params = [{"name": p, "in": "path", "required": True, "schema": {"type": "string"}} for p in re.findall(r"{(\w+)}", path)]
    if verb != "GET":
        params.append({"$ref": "#/components/parameters/Csrf"})  # session clients only
    if params:
        op["parameters"] = params
    if key in BODIES:
        op["requestBody"] = {"required": True, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/" + BODIES[key]}}}}
    if perm:
        op["x-permission"] = perm
        op["description"] = f"Requires the `{perm}` permission."
    if public:
        op["security"] = []
    responses = {"200": {"$ref": "#/components/responses/Ok"}}
    if not public:
        responses["401"] = {"$ref": "#/components/responses/Error"}
    if perm:
        responses["403"] = {"$ref": "#/components/responses/Error"}
    if "{" in path:
        responses["404"] = {"$ref": "#/components/responses/Error"}
    if key in BODIES:
        responses["422"] = {"$ref": "#/components/responses/Error"}
    if key in CONFLICTS:
        responses["409"] = {"$ref": "#/components/responses/Error"}
    if verb != "GET":
        responses["419"] = {"description": "CSRF token missing or stale"}
    responses["429"] = {"$ref": "#/components/responses/Error"}
    responses["503"] = {"description": "Redis unreachable (code: unavailable); retry after Retry-After seconds"}
    op["responses"] = responses
    return op


def main():
    paths = {}
    for verb, path, perm in parse_routes():
        paths.setdefault(path, {})[verb.lower()] = operation(verb, path, perm)
    missing = [f"{v} {p}" for v, p, _ in parse_routes() if f"{v} {p}" not in SUMMARIES]
    if missing:
        print("routes without a summary:", ", ".join(missing), file=sys.stderr)
    spec = {
        "openapi": "3.1.0",
        "info": {"title": "Streamly API", "version": "1.0.0", "description": (
            "Same-origin JSON API used by the Streamly web app. Generated from routes/web.go by "
            "tools/openapi/generate.py.\n\n"
            "Authentication: an API token (`Authorization: Bearer stly_…`, made in Settings → API tokens) "
            "for scripts, bots and other apps; no cookie or CSRF token is needed with it. The web app "
            "uses the session cookie from `POST /auth/login`, and its mutations need the "
            "`X-CSRF-TOKEN` header (from `GET /auth/csrf` or any GET response). Every response "
            "body is `{\"data\": …}` or `{\"error\": {code, message, fields?, request_id}}`. "
            "Timestamps are UTC. Rate limits: 600 requests/min per client IP "
            "(`STREAMLY_API_RATE_PER_MINUTE`), login 5/min per IP and email and 20/min per IP.\n\n"
            "Realtime updates: WebSocket `/ws` (session cookie or API token header). Send `{\"type\":\"subscribe\",\"topic\":\"overview\"}`; "
            "topics are `overview`, `notifications`, `broadcast:<id>`, `broadcast:<id>:logs`, `media`. "
            "Customer accounts subscribe to their own copy: `overview:<user id>` (likewise notifications, sources, media).\n\n"
            "Not under /api/v1: `GET /api/health/live`, `GET /api/health/ready`, `GET /metrics` "
            "(Prometheus, bearer token) and the agent protocol under `/agent/v1`.")},
        "servers": [{"url": "/api/v1"}],
        "security": [{"apiToken": []}, {"session": []}],
        "paths": paths,
        "tags": TAGS,
        "components": COMPONENTS,
    }
    # JSON is valid YAML 1.2; keeping it JSON avoids a YAML dependency.
    with open(OUT, "w") as f:
        f.write("# Generated by tools/openapi/generate.py from routes/web.go. Do not edit by hand.\n")
        json.dump(spec, f, indent=2, ensure_ascii=False)
        f.write("\n")
    print(f"wrote {OUT}: {sum(len(v) for v in paths.values())} operations on {len(paths)} paths")


if __name__ == "__main__":
    main()
