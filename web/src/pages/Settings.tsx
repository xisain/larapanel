import React, { useEffect, useState } from 'react'
import { Cpu, Download, RefreshCw, ShieldCheck } from 'lucide-react'
import { apiFetch, type AuditLog, type PHPVersionInfo } from '../lib/api'

export const Settings: React.FC = () => {
  const [team, setTeam] = useState('')
  const [aud, setAud] = useState('')
  const [listenAddr, setListenAddr] = useState('')
  const [caddyAdmin, setCaddyAdmin] = useState('')
  const [phpVersions, setPhpVersions] = useState<PHPVersionInfo[]>([])
  const [phpBusy, setPhpBusy] = useState('')
  const [logs, setLogs] = useState<AuditLog[]>([])
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')

  const load = async () => {
    const [sRes, aRes, pRes] = await Promise.all([
      apiFetch<{
        settings: {
          cf_access_team: string
          cf_access_aud: string
          listen_addr: string
          caddy_admin: string
        }
      }>('/api/settings'),
      apiFetch<{ logs: AuditLog[] }>('/api/audit-logs'),
      apiFetch<{ versions: PHPVersionInfo[] }>('/api/php/versions'),
    ])
    setTeam(sRes.settings.cf_access_team)
    setAud(sRes.settings.cf_access_aud)
    setListenAddr(sRes.settings.listen_addr)
    setCaddyAdmin(sRes.settings.caddy_admin)
    setLogs(aRes.logs)
    setPhpVersions(pRes.versions)
  }

  useEffect(() => {
    void load()
  }, [])

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    setMsg('')
    try {
      await apiFetch('/api/settings', {
        method: 'PUT',
        body: JSON.stringify({ cf_access_team: team, cf_access_aud: aud }),
      })
      setMsg('Cloudflare Zero Trust Access settings saved.')
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Save failed')
    }
  }

  const handleSyncCaddy = async () => {
    setErr('')
    setMsg('')
    try {
      await apiFetch('/api/caddy/sync', { method: 'POST' })
      setMsg('Pushed declarative configuration to Caddy Admin API (127.0.0.1:2019/load).')
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Caddy sync failed')
    }
  }

  const handleInstallPHP = async (version: string) => {
    setErr('')
    setMsg('')
    setPhpBusy(`install-${version}`)
    try {
      const res = await apiFetch<{ versions: PHPVersionInfo[] }>(`/api/php/${version}/install`, {
        method: 'POST',
      })
      setPhpVersions(res.versions)
      setMsg(`PHP ${version} (CLI + FPM + Laravel extensions) installed and started.`)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : `Install PHP ${version} failed`)
    } finally {
      setPhpBusy('')
    }
  }

  const handleRestartPHP = async (version: string) => {
    setErr('')
    setMsg('')
    setPhpBusy(`restart-${version}`)
    try {
      const res = await apiFetch<{ versions: PHPVersionInfo[] }>(`/api/php/${version}/restart`, {
        method: 'POST',
      })
      setPhpVersions(res.versions)
      setMsg(`Restarted php${version}-fpm.`)
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : `Restart php${version}-fpm failed`)
    } finally {
      setPhpBusy('')
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-white">Panel Settings & Audit Log</h1>
          <p className="text-xs text-slate-400">
            Listen: <span className="font-mono">{listenAddr}</span> · Caddy Admin:{' '}
            <span className="font-mono">{caddyAdmin}</span>
          </p>
        </div>
        <button
          onClick={handleSyncCaddy}
          className="inline-flex items-center gap-2 rounded-lg border border-slate-700 bg-slate-900 px-3.5 py-2 text-xs font-medium text-slate-200 hover:text-white"
        >
          <RefreshCw className="h-3.5 w-3.5" /> Re-sync Caddy Config
        </button>
      </div>

      {err && (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          {err}
        </div>
      )}
      {msg && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {msg}
        </div>
      )}

      {/* Multi-PHP Runtimes Manager */}
      <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-5 space-y-4">
        <div className="flex items-center gap-2 text-sm font-semibold text-white">
          <Cpu className="h-4 w-4 text-indigo-400" />
          PHP Runtimes (8.3 – 8.5)
        </div>
        <p className="text-xs text-slate-400">
          Install and manage multiple PHP-FPM versions side-by-side via Ondrej PPA. Idle sites use{' '}
          <code className="text-slate-200">pm = ondemand</code> (~0 MB RAM when idle).
        </p>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          {phpVersions.map((pv) => (
            <div
              key={pv.version}
              className="flex flex-col justify-between gap-3 rounded-xl border border-slate-800 bg-slate-950/70 p-4"
            >
              <div>
                <div className="flex items-center justify-between">
                  <span className="font-mono text-sm font-semibold text-white">PHP {pv.version}</span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium uppercase ${
                      pv.fpm_active
                        ? 'bg-emerald-500/15 text-emerald-300'
                        : pv.installed
                        ? 'bg-amber-500/15 text-amber-300'
                        : 'bg-slate-800 text-slate-400'
                    }`}
                  >
                    {pv.installed ? pv.fpm_state : 'not installed'}
                  </span>
                </div>
                <div className="mt-2 space-y-0.5 text-xs text-slate-400">
                  <div>CLI: {pv.cli_version || '—'}</div>
                  <div>Active Sites: {pv.sites_count}</div>
                </div>
              </div>

              <div className="flex items-center gap-2 pt-1">
                {pv.installed ? (
                  <button
                    onClick={() => handleRestartPHP(pv.version)}
                    disabled={!!phpBusy}
                    className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs font-medium text-slate-200 hover:text-white disabled:opacity-50"
                  >
                    <RefreshCw className="h-3.5 w-3.5" />
                    {phpBusy === `restart-${pv.version}` ? 'Restarting...' : 'Restart FPM'}
                  </button>
                ) : (
                  <button
                    onClick={() => handleInstallPHP(pv.version)}
                    disabled={!!phpBusy}
                    className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
                  >
                    <Download className="h-3.5 w-3.5" />
                    {phpBusy === `install-${pv.version}` ? 'Installing...' : `Install PHP ${pv.version}`}
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      </div>

      <form
        onSubmit={handleSave}
        className="rounded-xl border border-slate-800 bg-slate-900/50 p-5 space-y-4"
      >
        <div className="flex items-center gap-2 text-sm font-semibold text-white">
          <ShieldCheck className="h-4 w-4 text-emerald-400" />
          Cloudflare Zero Trust Access JWT Verification (Optional SSO)
        </div>
        <p className="text-xs text-slate-400">
          When configured, LaraPanel verifies the <code className="text-slate-200">Cf-Access-Jwt-Assertion</code>{' '}
          header against your Cloudflare team JWKS and signs in matching admin emails automatically.
        </p>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label className="block text-xs font-medium text-slate-300">Team Domain Subdomain</label>
            <input
              value={team}
              onChange={(e) => setTeam(e.target.value)}
              placeholder="myteam (for myteam.cloudflareaccess.com)"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-300">Application Audience (AUD) Tag</label>
            <input
              value={aud}
              onChange={(e) => setAud(e.target.value)}
              placeholder="64-char hex AUD tag from Cloudflare Access"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white"
            />
          </div>
        </div>
        <div className="flex justify-end">
          <button
            type="submit"
            className="rounded-lg bg-rose-600 px-4 py-2 text-xs font-medium text-white hover:bg-rose-500"
          >
            Save CF Access Settings
          </button>
        </div>
      </form>

      <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
        <div className="border-b border-slate-800 px-4 py-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
          Recent Audit Events ({logs.length})
        </div>
        <div className="divide-y divide-slate-800/80 max-h-96 overflow-y-auto">
          {logs.map((l) => (
            <div key={l.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
              <div className="flex items-center gap-2">
                <span className="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[11px] text-sky-300">
                  {l.action}
                </span>
                <span className="text-slate-300">
                  {l.target_type} {l.target_id}
                </span>
                {l.user_email && <span className="text-slate-500">by {l.user_email}</span>}
              </div>
              <span className="font-mono text-[11px] text-slate-500">{l.created_at}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
