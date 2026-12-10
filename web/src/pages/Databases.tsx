import React, { useEffect, useState } from 'react'
import {
  Archive,
  ChevronLeft,
  ChevronRight,
  Database,
  Download,
  Play,
  Plus,
  RotateCcw,
  Table2,
  Terminal,
  Trash2,
  X,
  Zap,
} from 'lucide-react'
import {
  apiFetch,
  formatBytes,
  type BackupInfo,
  type DatabaseRecord,
  type PGQueryResult,
  type PGTableInfo,
  type PGTableRows,
  type PostgresStats,
  type RedisStats,
  type Site,
} from '../lib/api'

type ActiveTool =
  | { mode: 'none' }
  | { mode: 'backups'; db: DatabaseRecord }
  | { mode: 'viewer'; db: DatabaseRecord }

export const Databases: React.FC = () => {
  const [dbs, setDbs] = useState<DatabaseRecord[]>([])
  const [pgStats, setPgStats] = useState<PostgresStats | null>(null)
  const [mariaStats, setMariaStats] = useState<PostgresStats | null>(null)
  const [redisStats, setRedisStats] = useState<RedisStats | null>(null)
  const [sites, setSites] = useState<Site[]>([])

  const [engine, setEngine] = useState<'postgres' | 'mariadb'>('postgres')
  const [dbName, setDbName] = useState('')
  const [dbUser, setDbUser] = useState('')
  const [siteId, setSiteId] = useState<string>('')
  const [injectEnv, setInjectEnv] = useState(true)
  const [extensions, setExtensions] = useState<string[]>(['pg_trgm', 'uuid-ossp'])
  const [createdPassword, setCreatedPassword] = useState('')
  const [redisSiteId, setRedisSiteId] = useState('')
  const [redisDbIndex, setRedisDbIndex] = useState(0)
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')

  // Backups & DB Viewer state
  const [tool, setTool] = useState<ActiveTool>({ mode: 'none' })
  const [backups, setBackups] = useState<BackupInfo[]>([])
  const [backupBusy, setBackupBusy] = useState(false)

  const [tables, setTables] = useState<PGTableInfo[]>([])
  const [viewerTab, setViewerTab] = useState<'browse' | 'query'>('browse')
  const [selectedTable, setSelectedTable] = useState<PGTableInfo | null>(null)
  const [tableData, setTableData] = useState<PGTableRows | null>(null)
  const [pageOffset, setPageOffset] = useState(0)
  const [viewerLoading, setViewerLoading] = useState(false)

  const [sqlText, setSqlText] = useState('SELECT table_schema, table_name FROM information_schema.tables WHERE table_schema = \'public\' ORDER BY table_name;')
  const [readOnly, setReadOnly] = useState(true)
  const [queryResult, setQueryResult] = useState<PGQueryResult | null>(null)
  const [queryBusy, setQueryBusy] = useState(false)

  const loadAll = async () => {
    const [dbRes, rRes, sRes] = await Promise.all([
      apiFetch<{ databases: DatabaseRecord[]; stats: PostgresStats; mariadb_stats?: PostgresStats }>('/api/databases'),
      apiFetch<{ stats: RedisStats }>('/api/redis/stats'),
      apiFetch<{ sites: Site[] }>('/api/sites'),
    ])
    setDbs(dbRes.databases)
    setPgStats(dbRes.stats)
    setMariaStats(dbRes.mariadb_stats ?? null)
    setRedisStats(rRes.stats)
    setSites(sRes.sites)
  }

  useEffect(() => {
    void loadAll()
  }, [])

  const openBackups = async (db: DatabaseRecord) => {
    setErr('')
    setTool({ mode: 'backups', db })
    try {
      const res = await apiFetch<{ backups: BackupInfo[] }>(`/api/databases/${db.id}/backups`)
      setBackups(res.backups)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to load backups')
    }
  }

  const handleCreateBackup = async (db: DatabaseRecord) => {
    setErr('')
    setMsg('')
    setBackupBusy(true)
    try {
      const res = await apiFetch<{ backup: BackupInfo }>(`/api/databases/${db.id}/backups`, {
        method: 'POST',
      })
      setMsg(`Created backup ${res.backup.filename} (${formatBytes(res.backup.size_bytes)})`)
      await openBackups(db)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Backup failed')
    } finally {
      setBackupBusy(false)
    }
  }

  const handleRestoreBackup = async (db: DatabaseRecord, filename: string) => {
    if (!window.confirm(`Restore "${filename}" into PostgreSQL database "${db.db_name}"? Existing tables will be replaced.`)) {
      return
    }
    setErr('')
    setMsg('')
    setBackupBusy(true)
    try {
      await apiFetch(`/api/databases/${db.id}/backups/${encodeURIComponent(filename)}/restore`, {
        method: 'POST',
      })
      setMsg(`Restored ${filename} into ${db.db_name}`)
      await loadAll()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Restore failed')
    } finally {
      setBackupBusy(false)
    }
  }

  const handleDeleteBackup = async (db: DatabaseRecord, filename: string) => {
    if (!window.confirm(`Delete backup "${filename}"?`)) return
    setErr('')
    try {
      await apiFetch(`/api/databases/${db.id}/backups/${encodeURIComponent(filename)}`, {
        method: 'DELETE',
      })
      await openBackups(db)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Delete backup failed')
    }
  }

  const loadTablePage = async (db: DatabaseRecord, tbl: PGTableInfo, offset: number) => {
    setViewerLoading(true)
    setErr('')
    try {
      const res = await apiFetch<{ result: PGTableRows }>(
        `/api/databases/${db.id}/tables/${encodeURIComponent(tbl.schema)}/${encodeURIComponent(tbl.name)}?limit=50&offset=${offset}`
      )
      setSelectedTable(tbl)
      setTableData(res.result)
      setPageOffset(offset)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to browse table')
    } finally {
      setViewerLoading(false)
    }
  }

  const openViewer = async (db: DatabaseRecord) => {
    setErr('')
    setTool({ mode: 'viewer', db })
    setViewerTab('browse')
    setSelectedTable(null)
    setTableData(null)
    setQueryResult(null)
    setViewerLoading(true)
    try {
      const res = await apiFetch<{ tables: PGTableInfo[] }>(`/api/databases/${db.id}/tables`)
      setTables(res.tables)
      if (res.tables.length > 0) {
        await loadTablePage(db, res.tables[0], 0)
      }
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to load tables')
    } finally {
      setViewerLoading(false)
    }
  }

  const handleRunQuery = async (db: DatabaseRecord) => {
    if (!sqlText.trim()) return
    setErr('')
    setQueryBusy(true)
    try {
      const res = await apiFetch<{ result: PGQueryResult }>(`/api/databases/${db.id}/query`, {
        method: 'POST',
        body: JSON.stringify({ sql: sqlText, read_only: readOnly }),
      })
      setQueryResult(res.result)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Query failed')
    } finally {
      setQueryBusy(false)
    }
  }

  const handleCreateDB = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    setMsg('')
    setCreatedPassword('')
    try {
      const res = await apiFetch<{
        database: DatabaseRecord
        password: string
        env_injected: boolean
      }>('/api/databases', {
        method: 'POST',
        body: JSON.stringify({
          engine,
          db_name: dbName,
          db_user: dbUser || undefined,
          site_id: siteId ? Number(siteId) : null,
          inject_env: injectEnv && Boolean(siteId),
          extensions: engine === 'postgres' ? extensions : [],
        }),
      })
      setCreatedPassword(res.password)
      setMsg(
        `Created ${engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'} database "${res.database.db_name}" (user: ${res.database.db_user})${
          res.env_injected ? ' and injected credentials into .env' : ''
        }.`
      )
      setDbName('')
      setDbUser('')
      await loadAll()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Create database failed')
    }
  }

  const toggleExt = (ext: string) => {
    setExtensions((prev) => (prev.includes(ext) ? prev.filter((x) => x !== ext) : [...prev, ext]))
  }

  const formatCell = (val: unknown) => {
    if (val === null || val === undefined) {
      return <span className="italic text-slate-600">NULL</span>
    }
    const str = typeof val === 'object' ? JSON.stringify(val) : String(val)
    return str.length > 120 ? str.slice(0, 120) + '…' : str
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-extrabold tracking-tight text-black">PostgreSQL 16, MariaDB & Redis 7</h1>
        <p className="text-xs text-neutral-600">
          One-click PostgreSQL & MariaDB (Snipe-IT / MySQL) provisioning, .sql.gz backups & restore, DB viewer, and Redis management.
        </p>
      </div>

      {err && (
        <div className="rounded-lg border-2 border-black bg-[#FF6B6B] px-4 py-2.5 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000]">
          {err}
        </div>
      )}
      {msg && (
        <div className="rounded-lg border-2 border-black bg-[#7BF1A8] px-4 py-3 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000] space-y-1">
          <div>{msg}</div>
          {createdPassword && (
            <div className="font-mono text-black font-bold">Generated password: {createdPassword}</div>
          )}
        </div>
      )}

      {/* Stats Row */}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <div className="nb-card p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-extrabold uppercase tracking-wider text-black">
              PostgreSQL 16
            </span>
            <span className={`text-xs ${pgStats?.available ? 'text-emerald-700 font-bold' : 'text-amber-700 font-bold'}`}>
              {pgStats?.available ? 'Connected' : 'Offline'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-3 text-xs text-neutral-800">
            <span>v{pgStats?.version || '--'}</span>
            <span>
              Conn: {pgStats?.active_connections ?? 0}/{pgStats?.max_connections ?? 60}
            </span>
            <span>Size: {formatBytes(pgStats?.total_size_bytes ?? 0)}</span>
          </div>
        </div>

        <div className="nb-card p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-extrabold uppercase tracking-wider text-black">
              MariaDB (MySQL)
            </span>
            <span className={`text-xs ${mariaStats?.available ? 'text-emerald-700 font-bold' : 'text-amber-700 font-bold'}`}>
              {mariaStats?.available ? 'Connected' : 'Not Installed / Offline'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-3 text-xs text-neutral-800">
            <span>{mariaStats?.version || '--'}</span>
            <span>
              Conn: {mariaStats?.active_connections ?? 0}/{mariaStats?.max_connections ?? 60}
            </span>
            <span>Size: {formatBytes(mariaStats?.total_size_bytes ?? 0)}</span>
          </div>
        </div>

        <div className="nb-card p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-extrabold uppercase tracking-wider text-black">
              Redis 7
            </span>
            <span className={`text-xs ${redisStats?.available ? 'text-emerald-700 font-bold' : 'text-amber-700 font-bold'}`}>
              {redisStats?.available ? 'Connected' : 'Offline'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-3 text-xs text-neutral-800">
            <span>Policy: {redisStats?.memory_policy || 'noeviction'}</span>
            <span>Clients: {redisStats?.connected_clients ?? 0}</span>
            <span>
              Mem: {formatBytes(redisStats?.used_memory_bytes ?? 0)} / {formatBytes(redisStats?.max_memory_bytes ?? 0)}
            </span>
          </div>
        </div>
      </div>

      {/* Create Database */}
      <form
        onSubmit={handleCreateDB}
        className="nb-card p-5 space-y-4"
      >
        <div className="flex items-center gap-2 text-xs font-extrabold uppercase tracking-wider text-black">
          <Plus className="h-4 w-4 text-rose-700" />
          Create Database & User (PostgreSQL / MariaDB)
        </div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-4">
          <select
            value={engine}
            onChange={(e) => setEngine(e.target.value as 'postgres' | 'mariadb')}
            className="nb-input px-3 py-2 text-xs font-bold"
          >
            <option value="postgres">PostgreSQL 16 (pgsql)</option>
            <option value="mariadb">MariaDB / MySQL (Snipe-IT)</option>
          </select>
          <input
            required
            value={dbName}
            onChange={(e) => setDbName(e.target.value.toLowerCase())}
            placeholder={engine === 'mariadb' ? 'db_name (e.g. snipeit)' : 'db_name (e.g. app_prod)'}
            className="nb-input px-3 py-2 font-mono text-xs font-medium"
          />
          <input
            value={dbUser}
            onChange={(e) => setDbUser(e.target.value.toLowerCase())}
            placeholder="db_user (default: <db>_user)"
            className="nb-input px-3 py-2 font-mono text-xs font-medium"
          />
          <select
            value={siteId}
            onChange={(e) => setSiteId(e.target.value)}
            className="nb-input px-3 py-2 text-xs font-medium"
          >
            <option value="">-- Link to Site (optional) --</option>
            {sites.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ({s.domain})
              </option>
            ))}
          </select>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-wrap items-center gap-3 text-xs text-neutral-800">
            {engine === 'postgres' ? (
              <>
                <span className="text-neutral-600">PG Extensions:</span>
                {['pg_trgm', 'uuid-ossp', 'citext', 'pgcrypto'].map((ext) => (
                  <label key={ext} className="flex items-center gap-1.5 font-mono">
                    <input
                      type="checkbox"
                      checked={extensions.includes(ext)}
                      onChange={() => toggleExt(ext)}
                    />
                    {ext}
                  </label>
                ))}
              </>
            ) : (
              <span className="text-neutral-600">Charset: utf8mb4 / utf8mb4_unicode_ci (port 3306)</span>
            )}
            {siteId && (
              <label className="ml-2 flex items-center gap-1.5 text-emerald-800 font-bold">
                <input
                  type="checkbox"
                  checked={injectEnv}
                  onChange={(e) => setInjectEnv(e.target.checked)}
                />
                Auto-inject into .env
              </label>
            )}
          </div>
          <button
            type="submit"
            className="nb-btn bg-[#FF6B6B] px-4 py-2 text-xs text-black hover:bg-[#ff5252]"
          >
            Create {engine === 'mariadb' ? 'MariaDB' : 'PostgreSQL'} DB
          </button>
        </div>
      </form>

      {/* Database List */}
      <div className="overflow-hidden nb-card">
        <div className="border-b-2 border-black bg-[#FFE135] px-4 py-3 text-xs font-extrabold uppercase tracking-wider text-black">
          Managed Databases ({dbs.length})
        </div>
        <div className="divide-y-2 divide-black/15">
          {dbs.length === 0 ? (
            <div className="p-6 text-center text-xs text-neutral-500">No managed databases yet.</div>
          ) : (
            dbs.map((d) => (
              <div key={d.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs">
                <div className="flex items-center gap-3">
                  <Database className="h-4 w-4 text-blue-700 font-bold" />
                  <div>
                    <div className="flex items-center gap-2 font-mono font-extrabold text-black">
                      <span>{d.db_name}</span>
                      <span
                        className={`rounded border-2 border-black px-1.5 py-0.5 text-[10px] font-extrabold uppercase text-black ${
                          d.engine === 'mariadb' ? 'bg-[#FFE135]' : 'bg-[#7DD3FC]'
                        }`}
                      >
                        {d.engine === 'mariadb' ? 'MariaDB' : 'PGSQL'}
                      </span>
                      <span className="font-normal text-neutral-600">user {d.db_user}</span>
                    </div>
                    <div className="text-neutral-600">
                      {d.site_name ? `Linked to ${d.site_name}` : 'Unlinked'} ·{' '}
                      {formatBytes(d.size_bytes ?? 0)}
                      {d.extensions.length > 0 && ` · [${d.extensions.join(', ')}]`}
                    </div>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    onClick={() => openViewer(d)}
                    className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 transition ${
                      tool.mode === 'viewer' && tool.db.id === d.id
                        ? 'border-indigo-500/50 border-2 border-black bg-[#C4B5FD] text-black font-bold'
                        : 'border-2 border-black bg-white text-black font-bold hover:bg-[#C4B5FD]'
                    }`}
                  >
                    <Table2 className="h-3 w-3" /> Viewer
                  </button>
                  <button
                    onClick={() => openBackups(d)}
                    className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 transition ${
                      tool.mode === 'backups' && tool.db.id === d.id
                        ? 'border-2 border-black bg-[#7BF1A8] text-black font-bold shadow-[2px_2px_0px_0px_#000]'
                        : 'border-black text-emerald-800 font-bold'
                    }`}
                  >
                    <Archive className="h-3 w-3" /> Backups
                  </button>
                  {d.site_id && (
                    <button
                      onClick={async () => {
                        await apiFetch(`/api/databases/${d.id}/inject-env`, {
                          method: 'POST',
                          body: JSON.stringify({ site_id: d.site_id }),
                        })
                        setMsg(`Injected ${d.db_name} credentials into linked site .env`)
                      }}
                      className="inline-flex items-center gap-1 nb-btn bg-white px-2.5 py-1 text-black hover:bg-[#FFE135]"
                    >
                      <Zap className="h-3 w-3" /> Inject .env
                    </button>
                  )}
                  <button
                    onClick={async () => {
                      if (!window.confirm(`Drop PostgreSQL database "${d.db_name}" and role "${d.db_user}"?`))
                        return
                      await apiFetch(`/api/databases/${d.id}`, { method: 'DELETE' })
                      if (tool.mode !== 'none' && tool.db.id === d.id) setTool({ mode: 'none' })
                      await loadAll()
                    }}
                    className="nb-btn bg-white p-1.5 text-black hover:bg-[#FF6B6B]"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {/* BACKUPS PANEL */}
      {tool.mode === 'backups' && (
        <div className="nb-card p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2">
              <Archive className="h-4 w-4 text-emerald-700 font-bold" />
              <h2 className="text-sm font-extrabold text-black">
                Backups — <span className="font-mono text-emerald-800 font-bold">{tool.db.db_name}</span>
              </h2>
            </div>
            <div className="flex items-center gap-2">
              <button
                onClick={() => handleCreateBackup(tool.db)}
                disabled={backupBusy}
                className="inline-flex items-center gap-1.5 rounded-lg nb-btn bg-[#7BF1A8] px-3.5 py-1.5 text-xs text-black hover:bg-[#5ee893] disabled:opacity-50"
              >
                <Plus className="h-3.5 w-3.5" />
                {backupBusy ? 'Working...' : 'Backup Now (.sql.gz)'}
              </button>
              <button
                onClick={() => setTool({ mode: 'none' })}
                className="nb-btn bg-white p-1.5 text-black hover:bg-[#FF6B6B] hover:text-black"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>

          <div className="divide-y-2 divide-black/15 rounded-lg border-2 border-black bg-[#FAF7F0]">
            {backups.length === 0 ? (
              <div className="p-6 text-center text-xs text-neutral-500">
                No backups yet. Click &ldquo;Backup Now (.sql.gz)&rdquo; to create a compressed pg_dump snapshot.
              </div>
            ) : (
              backups.map((b) => (
                <div key={b.filename} className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs">
                  <div>
                    <div className="font-mono text-black font-semibold">{b.filename}</div>
                    <div className="text-[11px] text-neutral-500">
                      {formatBytes(b.size_bytes)} · {new Date(b.created_at).toLocaleString()}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <a
                      href={`/api/databases/${tool.db.id}/backups/${encodeURIComponent(b.filename)}`}
                      className="inline-flex items-center gap-1 nb-btn bg-white px-2.5 py-1 text-black hover:bg-[#FFE135]"
                    >
                      <Download className="h-3 w-3" /> Download
                    </a>
                    <button
                      onClick={() => handleRestoreBackup(tool.db, b.filename)}
                      disabled={backupBusy}
                      className="inline-flex items-center gap-1 nb-btn bg-[#FFE135] px-2.5 py-1 text-black hover:bg-[#ffd60a] disabled:opacity-50"
                    >
                      <RotateCcw className="h-3 w-3" /> Restore
                    </button>
                    <button
                      onClick={() => handleDeleteBackup(tool.db, b.filename)}
                      disabled={backupBusy}
                      className="nb-btn bg-white p-1.5 text-black hover:bg-[#FF6B6B] disabled:opacity-50"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {/* DB VIEWER PANEL */}
      {tool.mode === 'viewer' && (
        <div className="nb-card overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b-2 border-black px-4 py-3">
            <div className="flex items-center gap-3">
              <Table2 className="h-4 w-4 text-indigo-700 font-bold" />
              <h2 className="text-sm font-extrabold text-black">
                DB Viewer — <span className="font-mono text-indigo-300">{tool.db.db_name}</span>
              </h2>
              <div className="flex rounded-lg border-2 border-black bg-[#F6F2E9] p-0.5 text-xs gap-1">
                <button
                  onClick={() => setViewerTab('browse')}
                  className={`rounded-md px-2.5 py-1 font-medium ${
                    viewerTab === 'browse' ? 'border border-black bg-[#FFE135] text-black font-bold' : 'text-neutral-600 hover:text-black'
                  }`}
                >
                  Tables ({tables.length})
                </button>
                <button
                  onClick={() => setViewerTab('query')}
                  className={`inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium ${
                    viewerTab === 'query' ? 'border border-black bg-[#FFE135] text-black font-bold' : 'text-neutral-600 hover:text-black'
                  }`}
                >
                  <Terminal className="h-3 w-3" /> SQL Query
                </button>
              </div>
            </div>
            <button
              onClick={() => setTool({ mode: 'none' })}
              className="nb-btn bg-white p-1.5 text-black hover:bg-[#FF6B6B] hover:text-black"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          {viewerTab === 'browse' ? (
            <div className="grid grid-cols-1 lg:grid-cols-4">
              {/* Tables sidebar */}
              <div className="border-b lg:border-b-0 lg:border-r-2 border-black max-h-96 overflow-y-auto p-2 space-y-1 bg-[#FAF7F0]">
                {tables.length === 0 ? (
                  <div className="p-4 text-xs text-neutral-500">No user tables found.</div>
                ) : (
                  tables.map((t) => {
                    const active = selectedTable?.schema === t.schema && selectedTable?.name === t.name
                    return (
                      <button
                        key={`${t.schema}.${t.name}`}
                        onClick={() => loadTablePage(tool.db, t, 0)}
                        className={`flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition ${
                          active
                            ? 'border-2 border-black bg-[#C4B5FD] text-black font-bold'
                            : 'text-neutral-800/70'
                        }`}
                      >
                        <span className="truncate font-mono">{t.name}</span>
                        <span className="ml-2 shrink-0 text-[10px] text-neutral-500">
                          ~{t.est_rows}
                        </span>
                      </button>
                    )
                  })
                )}
              </div>

              {/* Rows Grid */}
              <div className="lg:col-span-3 p-4 space-y-3 min-w-0">
                {viewerLoading ? (
                  <div className="py-10 text-center text-xs text-neutral-600">Loading table rows...</div>
                ) : !tableData ? (
                  <div className="py-10 text-center text-xs text-neutral-500">Select a table to browse.</div>
                ) : (
                  <>
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-neutral-600">
                      <div>
                        <span className="font-mono font-extrabold text-black">
                          {tableData.schema}.{tableData.table}
                        </span>{' '}
                        · {tableData.total_rows} rows · {tableData.duration_ms}ms
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          disabled={pageOffset === 0}
                          onClick={() =>
                            selectedTable &&
                            loadTablePage(tool.db, selectedTable, Math.max(0, pageOffset - 50))
                          }
                          className="inline-flex items-center gap-1 nb-btn bg-white px-2 py-1 text-black text-neutral-800 disabled:opacity-30"
                        >
                          <ChevronLeft className="h-3.5 w-3.5" /> Prev
                        </button>
                        <span className="font-mono text-[11px]">
                          {pageOffset + 1}–{Math.min(pageOffset + tableData.rows.length, tableData.total_rows)} of{' '}
                          {tableData.total_rows}
                        </span>
                        <button
                          disabled={pageOffset + tableData.limit >= tableData.total_rows}
                          onClick={() =>
                            selectedTable && loadTablePage(tool.db, selectedTable, pageOffset + 50)
                          }
                          className="inline-flex items-center gap-1 nb-btn bg-white px-2 py-1 text-black text-neutral-800 disabled:opacity-30"
                        >
                          Next <ChevronRight className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </div>

                    <div className="overflow-x-auto rounded-lg border-2 border-black bg-white">
                      <table className="w-full border-collapse text-left font-mono text-xs">
                        <thead>
                          <tr className="border-b-2 border-black bg-[#FFE135] text-neutral-800">
                            {tableData.columns.map((c) => (
                              <th key={c.name} className="whitespace-nowrap px-3 py-2 font-semibold">
                                <div>{c.name}</div>
                                <div className="text-[10px] font-normal text-neutral-500">{c.data_type}</div>
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody className="divide-y-2 divide-black/15">
                          {tableData.rows.length === 0 ? (
                            <tr>
                              <td
                                colSpan={Math.max(tableData.columns.length, 1)}
                                className="px-3 py-6 text-center text-neutral-500"
                              >
                                Table is empty.
                              </td>
                            </tr>
                          ) : (
                            tableData.rows.map((row, ri) => (
                              <tr key={ri} className="hover:bg-slate-900/60">
                                {row.map((cell, ci) => (
                                  <td
                                    key={ci}
                                    className="max-w-xs truncate whitespace-nowrap px-3 py-1.5 text-black font-semibold"
                                    title={cell === null ? 'NULL' : String(cell)}
                                  >
                                    {formatCell(cell)}
                                  </td>
                                ))}
                              </tr>
                            ))
                          )}
                        </tbody>
                      </table>
                    </div>
                  </>
                )}
              </div>
            </div>
          ) : (
            <div className="p-4 space-y-3">
              <textarea
                rows={5}
                value={sqlText}
                onChange={(e) => setSqlText(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                    e.preventDefault()
                    void handleRunQuery(tool.db)
                  }
                }}
                spellCheck={false}
                placeholder="SELECT * FROM users LIMIT 20;"
                className="w-full rounded-lg border border-black bg-[#111111] p-3 font-mono text-xs text-[#7BF1A8] border-2 border-black focus:border-indigo-500 focus:outline-none"
              />
              <div className="flex flex-wrap items-center justify-between gap-3">
                <label className="flex items-center gap-2 text-xs text-neutral-800">
                  <input
                    type="checkbox"
                    checked={readOnly}
                    onChange={(e) => setReadOnly(e.target.checked)}
                  />
                  Read-only transaction (recommended; 15s timeout, max 200 rows)
                </label>
                <button
                  onClick={() => handleRunQuery(tool.db)}
                  disabled={queryBusy}
                  className="inline-flex items-center gap-1.5 rounded-lg nb-btn bg-[#C4B5FD] px-3.5 py-1.5 text-xs text-black hover:bg-[#a78bfa] disabled:opacity-50"
                >
                  <Play className="h-3.5 w-3.5" />
                  {queryBusy ? 'Running...' : 'Run Query (Ctrl+Enter)'}
                </button>
              </div>

              {queryResult && (
                <div className="space-y-2">
                  <div className="text-xs text-neutral-600">
                    {queryResult.command_tag} · {queryResult.row_count} row(s)
                    {queryResult.truncated && ' (truncated at 200)'} · {queryResult.duration_ms}ms
                  </div>
                  {queryResult.columns.length > 0 && (
                    <div className="overflow-x-auto rounded-lg border-2 border-black bg-white max-h-80">
                      <table className="w-full border-collapse text-left font-mono text-xs">
                        <thead>
                          <tr className="border-b-2 border-black bg-[#FFE135] text-neutral-800">
                            {queryResult.columns.map((c, i) => (
                              <th key={i} className="whitespace-nowrap px-3 py-2 font-semibold">
                                {c}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody className="divide-y-2 divide-black/15">
                          {queryResult.rows.map((row, ri) => (
                            <tr key={ri} className="hover:bg-slate-900/60">
                              {row.map((cell, ci) => (
                                <td
                                  key={ci}
                                  className="max-w-xs truncate whitespace-nowrap px-3 py-1.5 text-black font-semibold"
                                >
                                  {formatCell(cell)}
                                </td>
                              ))}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* Redis Keyspace & Env Injection */}
      <div className="nb-card p-5 space-y-4">
        <div className="text-xs font-semibold uppercase tracking-wider text-neutral-800">
          Redis DB Assignment & Keyspace
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <select
            value={redisSiteId}
            onChange={(e) => setRedisSiteId(e.target.value)}
            className="nb-input px-3 py-2 text-xs font-medium"
          >
            <option value="">-- Select Site --</option>
            {sites.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} (current DB {s.redis_db_index})
              </option>
            ))}
          </select>
          <input
            type="number"
            min={0}
            max={15}
            value={redisDbIndex}
            onChange={(e) => setRedisDbIndex(Number(e.target.value))}
            className="w-24 nb-input px-3 py-2 text-xs font-medium"
          />
          <button
            disabled={!redisSiteId}
            onClick={async () => {
              await apiFetch('/api/redis/inject-env', {
                method: 'POST',
                body: JSON.stringify({ site_id: Number(redisSiteId), db_index: redisDbIndex }),
              })
              setMsg(`Injected Redis DB ${redisDbIndex} into site .env`)
              await loadAll()
            }}
            className="rounded-lg nb-btn bg-[#FFE135] px-3.5 py-2 text-xs text-black hover:bg-[#ffd60a] disabled:opacity-40"
          >
            Inject Redis Config into .env
          </button>
        </div>

        {redisStats && redisStats.keyspace.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {redisStats.keyspace.map((ks) => (
              <div
                key={ks.db}
                className="flex items-center gap-3 rounded-lg border-2 border-black bg-[#F6F2E9] px-3 py-2 text-xs"
              >
                <span className="font-mono text-white">db{ks.db}</span>
                <span className="text-neutral-600">{ks.keys} keys</span>
                <button
                  onClick={async () => {
                    await apiFetch(`/api/redis/flush/${ks.db}`, { method: 'POST' })
                    await loadAll()
                  }}
                  className="text-rose-700 font-bold hover:text-rose-700 font-bold"
                >
                  Flush
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
