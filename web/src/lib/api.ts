export interface User {
  id: number
  email: string
  created_at: string
}

export interface AuthStatus {
  needs_setup: boolean
  authenticated: boolean
  user?: User
  cf_access_enabled: boolean
}

export interface ServiceStatus {
  name: string
  active: boolean
  state: string
}

export interface MonitorSnapshot {
  timestamp: string
  hostname: string
  cpu_cores: number
  cpu_percent: number
  load_1: number
  load_5: number
  load_15: number
  ram_total_bytes: number
  ram_used_bytes: number
  ram_percent: number
  swap_total_bytes: number
  swap_used_bytes: number
  swap_percent: number
  disk_total_bytes: number
  disk_used_bytes: number
  disk_percent: number
  uptime_seconds: number
  panel_rss_bytes: number
  services: ServiceStatus[]
}

export interface Site {
  id: number
  name: string
  slug: string
  domain: string
  aliases: string[]
  force_https: boolean
  repo_url: string
  branch: string
  deploy_key_pub: string
  auto_deploy: boolean
  php_version: string
  fpm_max_children: number
  fpm_memory_limit_mb: number
  node_build_enabled: boolean
  node_build_command: string
  run_migrations: boolean
  keep_releases: number
  current_release: string
  maintenance_mode: boolean
  maintenance_secret?: string
  scheduler_enabled: boolean
  redis_db_index: number
  status: string
  created_at: string
  updated_at: string
}

export interface Deployment {
  id: number
  site_id: number
  release_name: string
  commit_sha: string
  commit_message: string
  commit_author: string
  trigger_type: string
  status: string
  is_retained: boolean
  error_message?: string
  started_at?: string
  finished_at?: string
  duration_ms: number
  created_at: string
}

export interface EnvState {
  site_id: number
  content: string
  version: number
  in_sync: boolean
  updated_at: string
}

export interface EnvRevision {
  id: number
  site_id: number
  version: number
  created_at: string
}

export interface ArtisanResult {
  command: string
  exit_code: number
  output: string
  duration_ms: number
  maintenance_mode?: boolean
  maintenance_secret?: string
}

export interface QueueWorker {
  id: number
  site_id: number
  name: string
  connection: string
  queue: string
  numprocs: number
  tries: number
  timeout: number
  sleep: number
  max_time: number
  memory_limit_mb: number
  stopwaitsecs: number
  auto_start: boolean
  runtime_status?: string
}

export interface NightwatchState {
  enabled: boolean
  port: number
  ingest_uri: string
  runtime_status: string
  has_token?: boolean
}

export interface DatabaseRecord {
  id: number
  site_id: number | null
  site_name?: string
  engine: 'postgres' | 'mariadb'
  db_name: string
  db_user: string
  encoding: string
  extensions: string[]
  size_bytes?: number
  created_at: string
}

export interface PostgresStats {
  available: boolean
  version: string
  active_connections: number
  max_connections: number
  total_size_bytes: number
  error?: string
}

export interface BackupInfo {
  filename: string
  size_bytes: number
  created_at: string
}

export interface PGTableInfo {
  schema: string
  name: string
  est_rows: number
  total_bytes: number
}

export interface PGColumnInfo {
  name: string
  data_type: string
  is_nullable: boolean
  default_val?: string
}

export interface PGTableRows {
  schema: string
  table: string
  columns: PGColumnInfo[]
  rows: unknown[][]
  total_rows: number
  limit: number
  offset: number
  duration_ms: number
}

export interface PGQueryResult {
  columns: string[]
  rows: unknown[][]
  row_count: number
  truncated: boolean
  command_tag: string
  duration_ms: number
}

export interface RedisKeyspaceEntry {
  db: number
  keys: number
  expires: number
}

export interface RedisStats {
  available: boolean
  version: string
  connected_clients: number
  used_memory_bytes: number
  max_memory_bytes: number
  memory_policy: string
  uptime_seconds: number
  keyspace: RedisKeyspaceEntry[]
  error?: string
}

export interface PHPVersionInfo {
  version: string
  installed: boolean
  cli_version?: string
  fpm_active: boolean
  fpm_state: string
  sites_count: number
}

export interface LogFileInfo {
  name: string
  size_bytes: number
  modified_at: string
}

export interface LogEntry {
  timestamp: string
  environment?: string
  level: string
  message: string
  file?: string
  line?: number
  stack_trace?: string
}

export interface LogQueryResponse {
  file: string
  size_bytes: number
  truncated: boolean
  level_counts: Record<string, number>
  entries: LogEntry[]
}

export interface StorageEntry {
  name: string
  path: string
  is_dir: boolean
  size_bytes: number
  modified_at: string
  mime_type?: string
  preview_kind?: 'image' | 'text' | 'pdf' | ''
}

export interface StorageListResult {
  path: string
  entries: StorageEntry[]
  item_count: number
}

export interface StoragePreview {
  path: string
  name: string
  size_bytes: number
  truncated: boolean
  content: string
}

export interface APIToken {
  id: number
  name: string
  token_prefix: string
  scope: 'read' | 'full'
  last_used_at?: string
  created_at: string
}

export interface AuditLog {
  id: number
  user_email: string
  action: string
  target_type: string
  target_id: string
  metadata_json: string
  ip_address: string
  created_at: string
}

export async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`)
  }
  return data as T
}

export function wsURL(path: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${proto}//${window.location.host}${path}`
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)))
  return `${(bytes / Math.pow(1024, i)).toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function formatDuration(seconds: number): string {
  const d = Math.floor(seconds / 86400)
  const h = Math.floor((seconds % 86400) / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  if (d > 0) return `${d}d ${h}h ${m}m`
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}
