import React, { useEffect, useState } from 'react'
import { Database, Plus, Trash2, Zap } from 'lucide-react'
import {
  apiFetch,
  formatBytes,
  type DatabaseRecord,
  type PostgresStats,
  type RedisStats,
  type Site,
} from '../lib/api'

export const Databases: React.FC = () => {
  const [dbs, setDbs] = useState<DatabaseRecord[]>([])
  const [pgStats, setPgStats] = useState<PostgresStats | null>(null)
  const [redisStats, setRedisStats] = useState<RedisStats | null>(null)
  const [sites, setSites] = useState<Site[]>([])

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

  const loadAll = async () => {
    const [dbRes, rRes, sRes] = await Promise.all([
      apiFetch<{ databases: DatabaseRecord[]; stats: PostgresStats }>('/api/databases'),
      apiFetch<{ stats: RedisStats }>('/api/redis/stats'),
      apiFetch<{ sites: Site[] }>('/api/sites'),
    ])
    setDbs(dbRes.databases)
    setPgStats(dbRes.stats)
    setRedisStats(rRes.stats)
    setSites(sRes.sites)
  }

  useEffect(() => {
    void loadAll()
  }, [])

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
          db_name: dbName,
          db_user: dbUser || undefined,
          site_id: siteId ? Number(siteId) : null,
          inject_env: injectEnv && Boolean(siteId),
          extensions,
        }),
      })
      setCreatedPassword(res.password)
      setMsg(
        `Created PostgreSQL database "${res.database.db_name}" (owner: ${res.database.db_user})${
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

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-xl font-semibold text-white">PostgreSQL 16 & Redis 7</h1>
        <p className="text-xs text-slate-400">
          One-click database & role provisioning with automatic Laravel .env injection.
        </p>
      </div>

      {err && (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          {err}
        </div>
      )}
      {msg && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-200 space-y-1">
          <div>{msg}</div>
          {createdPassword && (
            <div className="font-mono text-amber-200">Generated password: {createdPassword}</div>
          )}
        </div>
      )}

      {/* Stats Row */}
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              PostgreSQL 16
            </span>
            <span
              className={`text-xs ${pgStats?.available ? 'text-emerald-400' : 'text-amber-400'}`}
            >
              {pgStats?.available ? 'Connected' : pgStats?.error || 'Offline'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-4 text-xs text-slate-300">
            <span>Version: {pgStats?.version || '--'}</span>
            <span>
              Connections: {pgStats?.active_connections ?? 0}/{pgStats?.max_connections ?? 60}
            </span>
            <span>Size: {formatBytes(pgStats?.total_size_bytes ?? 0)}</span>
          </div>
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              Redis 7
            </span>
            <span
              className={`text-xs ${redisStats?.available ? 'text-emerald-400' : 'text-amber-400'}`}
            >
              {redisStats?.available ? 'Connected' : redisStats?.error || 'Offline'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-4 text-xs text-slate-300">
            <span>Policy: {redisStats?.memory_policy || 'noeviction'}</span>
            <span>Clients: {redisStats?.connected_clients ?? 0}</span>
            <span>
              Memory: {formatBytes(redisStats?.used_memory_bytes ?? 0)} /{' '}
              {formatBytes(redisStats?.max_memory_bytes ?? 0)}
            </span>
          </div>
        </div>
      </div>

      {/* Create PostgreSQL Database */}
      <form
        onSubmit={handleCreateDB}
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5 space-y-4"
      >
        <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-slate-300">
          <Plus className="h-4 w-4 text-rose-400" />
          Create PostgreSQL Database & Owning Role
        </div>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <input
            required
            value={dbName}
            onChange={(e) => setDbName(e.target.value.toLowerCase())}
            placeholder="db_name (e.g. app_prod)"
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white"
          />
          <input
            value={dbUser}
            onChange={(e) => setDbUser(e.target.value.toLowerCase())}
            placeholder="db_user (default: <db>_user)"
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white"
          />
          <select
            value={siteId}
            onChange={(e) => setSiteId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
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
          <div className="flex flex-wrap items-center gap-3 text-xs text-slate-300">
            <span className="text-slate-400">Extensions:</span>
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
            {siteId && (
              <label className="ml-2 flex items-center gap-1.5 text-emerald-300">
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
            className="rounded-lg bg-rose-600 px-4 py-2 text-xs font-medium text-white hover:bg-rose-500"
          >
            Create Database
          </button>
        </div>
      </form>

      {/* Database List */}
      <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
        <div className="border-b border-slate-800 px-4 py-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
          Managed PostgreSQL Databases ({dbs.length})
        </div>
        <div className="divide-y divide-slate-800/80">
          {dbs.length === 0 ? (
            <div className="p-6 text-center text-xs text-slate-500">No managed databases yet.</div>
          ) : (
            dbs.map((d) => (
              <div key={d.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs">
                <div className="flex items-center gap-3">
                  <Database className="h-4 w-4 text-sky-400" />
                  <div>
                    <div className="font-mono font-semibold text-white">
                      {d.db_name}{' '}
                      <span className="font-normal text-slate-400">owner {d.db_user}</span>
                    </div>
                    <div className="text-slate-400">
                      {d.site_name ? `Linked to ${d.site_name}` : 'Unlinked'} ·{' '}
                      {formatBytes(d.size_bytes ?? 0)}
                      {d.extensions.length > 0 && ` · [${d.extensions.join(', ')}]`}
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  {d.site_id && (
                    <button
                      onClick={async () => {
                        await apiFetch(`/api/databases/${d.id}/inject-env`, {
                          method: 'POST',
                          body: JSON.stringify({ site_id: d.site_id }),
                        })
                        setMsg(`Injected ${d.db_name} credentials into linked site .env`)
                      }}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-sky-300 hover:bg-slate-800"
                    >
                      <Zap className="h-3 w-3" /> Inject .env
                    </button>
                  )}
                  <button
                    onClick={async () => {
                      if (!window.confirm(`Drop PostgreSQL database "${d.db_name}" and role "${d.db_user}"?`))
                        return
                      await apiFetch(`/api/databases/${d.id}`, { method: 'DELETE' })
                      await loadAll()
                    }}
                    className="rounded-lg border border-slate-700 p-1.5 text-rose-400 hover:bg-slate-800"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Redis Keyspace & Env Injection */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
        <div className="text-xs font-semibold uppercase tracking-wider text-slate-300">
          Redis DB Assignment & Keyspace
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <select
            value={redisSiteId}
            onChange={(e) => setRedisSiteId(e.target.value)}
            className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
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
            className="w-24 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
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
            className="rounded-lg bg-slate-800 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-700 disabled:opacity-40"
          >
            Inject Redis Config into .env
          </button>
        </div>

        {redisStats && redisStats.keyspace.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {redisStats.keyspace.map((ks) => (
              <div
                key={ks.db}
                className="flex items-center gap-3 rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-xs"
              >
                <span className="font-mono text-white">db{ks.db}</span>
                <span className="text-slate-400">{ks.keys} keys</span>
                <button
                  onClick={async () => {
                    await apiFetch(`/api/redis/flush/${ks.db}`, { method: 'POST' })
                    await loadAll()
                  }}
                  className="text-rose-400 hover:text-rose-300"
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
