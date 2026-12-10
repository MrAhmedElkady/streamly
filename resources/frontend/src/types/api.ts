// Hand-written until docs/api/openapi.yaml lands; then these are generated
// into api.gen.ts and this file re-exports them.

export interface ApiErrorBody {
  code: string
  message: string
  fields?: Record<string, string[]>
  request_id?: string
}

export interface User {
  id: string
  name: string
  email: string
  timezone: string
  preferences: Record<string, unknown>
  last_login_at: string | null
}

export interface Session {
  user: User
  roles: string[]
  permissions: string[]
  account: MyAccount
  csrf_token: string
}

/** Limits for customer accounts. 0 = unlimited. */
export interface Plan {
  id: string
  name: string
  description: string
  max_live_broadcasts: number
  max_broadcasts: number
  max_members: number
  max_sources: number
  max_destinations: number
  max_storage_mb: number
  max_height: number
  max_bitrate_kbps: number
  duration_days: number
}

export interface Usage {
  live_broadcasts: number
  broadcasts: number
  sources: number
  destinations: number
  storage_bytes: number
  members: number
}

export interface MyAccount {
  /** Staff: sees every account's data. */
  all_accounts: boolean
  plan: Plan | null
  expires_at: string | null
  expired: boolean
  usage: Usage
  /** The account (team) the user belongs to: the holder's user id. */
  tenant_id: string
  account_name: string
  /** The user holds the account (not a member of someone else's team). */
  is_holder: boolean
}

export type AccountRole = 'customer' | 'admin' | 'operator' | 'viewer' | 'owner' | 'team_operator' | 'team_viewer'

export interface AccountRow {
  user: User & {
    plan_id: string | null
    plan?: Plan | null
    expires_at: string | null
    disabled_at: string | null
    notes: string
    created_at: string
  }
  role: AccountRole
  usage: Usage
  team_of: string
}

export interface SystemInfo {
  name: string
  env: string
  goravel_version: string
}

export type HealthStatus = 'unknown' | 'healthy' | 'degraded' | 'unreachable'
export type SourceType = 'hls' | 'rtmp' | 'srt' | 'file' | 'playlist'

export interface MediaInfo {
  format_name: string
  duration_sec: number
  bit_rate_kbps: number
  live: boolean
  video?: { codec: string; profile?: string; width: number; height: number; fps: number; pix_fmt?: string }
  audio?: { codec: string; sample_rate: number; channels: number }
  probed_at: string
}

export interface Source {
  id: string
  name: string
  type: SourceType
  url: string
  file_path: string
  asset_ids?: string[]
  options: { timeout_seconds?: number; reconnect: boolean; loop?: boolean; user_agent?: string; referer?: string }
  probe: MediaInfo | null
  health_status: HealthStatus
  last_error: string | null
  last_checked_at: string | null
  created_at: string
  updated_at: string
}

export type DestinationPlatform = 'telegram' | 'youtube' | 'facebook' | 'twitch' | 'kick' | 'custom_rtmp'

export interface Destination {
  id: string
  name: string
  platform: DestinationPlatform
  rtmp_url: string
  has_stream_key: boolean
  stream_key_hint: string | null
  encoding_profile_id: string | null
  enabled: boolean
  health_status: HealthStatus
  last_error: string | null
  last_error_at: string | null
  created_at: string
  updated_at: string
}

export interface EncodingProfile {
  id: string
  name: string
  is_system: boolean
  video: { encoder: string; width?: number; height?: number; fps?: number; bitrate_kbps?: number; preset?: string }
  audio: { encoder: string; bitrate_kbps?: number }
}

export type BroadcastStatus =
  | 'draft' | 'scheduled' | 'starting' | 'live' | 'reconnecting' | 'stopping' | 'stopped' | 'failed'

export interface Progress {
  frame: number
  fps: number
  bitrate_kbps: number
  total_size: number
  out_time_ns: number
  speed: number
  dup_frames: number
  drop_frames: number
  end: boolean
  at: string
}

export type OutputStatus = 'connecting' | 'live' | 'reconnecting' | 'failed' | 'stopped'

export interface RunOutput {
  destination_id: string
  status: OutputStatus
  bytes_sent: number
  reconnect_count: number
  connected_at: string | null
  last_error: string | null
  last_error_at: string | null
  retry_in_seconds?: number
}

export interface CurrentRun {
  outputs: RunOutput[]
  id: string
  status: string
  attempt: number
  started_at: string
  live_at: string | null
  live?: { pid: number; progress: Progress }
}

export interface RecoveryPolicy {
  enabled: boolean
  max_attempts: number
  initial_backoff_secs: number
  max_backoff_secs: number
  reset_after_secs: number
  use_fallback_source: boolean
}

export interface Broadcast {
  id: string
  name: string
  description: string
  status: BroadcastStatus
  encoding_profile_id: string
  encoding_profile?: { id: string; name: string }
  output_strategy: 'auto' | 'tee' | 'fanout'
  overlay_template_id: string | null
  server_id: string | null
  recovery_policy: RecoveryPolicy
  current_run: CurrentRun | null
  sources: { role: 'primary' | 'fallback' | 'slate'; priority: number; source_id: string; source: Partial<Source> & { id: string; name: string; type: SourceType } }[]
  destinations: { enabled: boolean; destination_id: string; encoding_profile_id: string | null; destination: Partial<Destination> & { id: string; name: string; platform: DestinationPlatform } }[]
  created_at: string
  updated_at: string
}

export interface BroadcastRun {
  id: string
  broadcast_id: string
  status: string
  trigger: string
  attempt: number
  started_at: string
  live_at: string | null
  ended_at: string | null
  end_reason: string | null
  error: string | null
  config_snapshot: Record<string, unknown>
}

export interface BroadcastEvent {
  id: number
  broadcast_id: string
  run_id: string | null
  type: string
  from_status: string | null
  to_status: string | null
  data: Record<string, unknown>
  created_at: string
}

export interface LogLine {
  level: 'error' | 'warning' | 'info' | 'debug'
  category: string
  message: string
  occurred_at?: string
}

export interface StatPoint {
  bucket: string
  fps: number
  bitrate_kbps: number
  speed: number
  dropped_frames: number
}

export interface DestinationHistory {
  run_id: string
  broadcast_id: string
  broadcast_name: string
  status: OutputStatus
  bytes_sent: number
  reconnect_count: number
  last_error: string | null
  started_at: string
  ended_at: string | null
}

export type AssetKind = 'image' | 'video' | 'audio' | 'font'

export interface MediaAsset {
  id: string
  folder_id: string | null
  kind: AssetKind
  name: string
  original_filename: string
  mime_type: string
  size_bytes: number
  width: number | null
  height: number | null
  duration_ms: number | null
  metadata: Record<string, unknown>
  status: 'processing' | 'ready' | 'failed'
  error: string | null
  has_thumbnail: boolean
  file_url: string
  thumbnail_url: string
  source_path: string
  created_at: string
  updated_at: string
}

export interface MediaFolder {
  id: string
  parent_id: string | null
  name: string
}

export interface FontInfo {
  id: string
  family: string
  style: string
  source: 'system' | 'upload'
  scripts: ('latin' | 'arabic')[]
}
