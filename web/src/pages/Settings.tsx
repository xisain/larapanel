import React, { useEffect, useState } from 'react'
import { Copy, Cpu, Download, KeyRound, Plus, RefreshCw, ShieldCheck, Smartphone, Trash2 } from 'lucide-react'
import { apiFetch, type APIToken, type AuditLog, type PHPVersionInfo } from '../lib/api'

export const Settings: React.FC = () => {
  const [team, setTeam] = useState('')
  const [aud, setAud] = useState('')
  const [listenAddr, setListenAddr] = useState('')
  const [caddyAdmin, setCaddyAdmin] = useState('')
  const [phpVersions, setPhpVersions] = useState<PHPVersionInfo[]>([])
  const [phpBusy, setPhpBusy] = useState('')
  const [tokens, setTokens] = useState<APIToken[]>([])
  const [tokenName, setTokenName] = useState('')
  const [tokenScope, setTokenScope] = useState<'read' | 'full'>('read')
  const [newPlainToken, setNewPlainToken] = useState('')
  const [logs, setLogs] = useState<AuditLog[]>([])
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')

  const load = async () => {
    const [sRes, aRes, pRes, tRes] = await Promise.all([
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
      apiFetch<{ tokens: APIToken[] }>('/api/tokens'),
    ])
    setTeam(sRes.settings.cf_access_team)
    setAud(sRes.settings.cf_access_aud)
    setListenAddr(sRes.settings.listen_addr)
    setCaddyAdmin(sRes.settings.caddy_admin)
    setLogs(aRes.logs)
    setPhpVersions(pRes.versions)
    setTokens(tRes.tokens)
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

  const handleCreateToken = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    setMsg('')
    setNewPlainToken('')
    try {
      const res = await apiFetch<{ token: APIToken; plain_token: string }>('/api/tokens', {
        method: 'POST',
        body: JSON.stringify({ name: tokenName, scope: tokenScope }),
      })
      setNewPlainToken(res.plain_token)
      setTokenName('')
      setMsg(`Created API token "${res.token.name}" (${res.token.scope}). Copy it now — it will not be shown again.`)
      await load()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to create token')
    }
  }

  const handleRevokeToken = async (tok: APIToken) => {
    if (!window.confirm(`Revoke API token "${tok.name}" (${tok.token_prefix}...)?`)) return
    setErr('')
    try {
      await apiFetch(`/api/tokens/${tok.id}`, { method: 'DELETE' })
      setMsg(`Revoked API token "${tok.name}".`)
      await load()
    } catch (e: unknown) {
      setErr(e instanceof Error ? e.message : 'Failed to revoke token')
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-extrabold tracking-tight text-black">Panel Settings & Audit Log</h1>
          <p className="text-xs text-neutral-600">
            Listen: <span className="font-mono">{listenAddr}</span> · Caddy Admin:{' '}
            <span className="font-mono">{caddyAdmin}</span>
          </p>
        </div>
        <button
          onClick={handleSyncCaddy}
          className="inline-flex items-center gap-2 nb-btn bg-white px-3.5 py-2 text-xs text-black hover:bg-[#FFE135]"
        >
          <RefreshCw className="h-3.5 w-3.5" /> Re-sync Caddy Config
        </button>
      </div>

      {err && (
        <div className="rounded-lg border-2 border-black bg-[#FF6B6B] px-4 py-2.5 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000]">
          {err}
        </div>
      )}
      {msg && (
        <div className="rounded-lg border-2 border-black bg-[#7BF1A8] px-4 py-2.5 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000]">
          {msg}
        </div>
      )}

      {/* Mobile & API Tokens (Flutter) */}
      <div className="nb-card p-5 space-y-4">
        <div className="flex items-center gap-2 text-sm font-extrabold text-black">
          <Smartphone className="h-4 w-4 text-blue-700 font-bold" />
          Mobile & API Tokens (Flutter Android / REST / WebSocket)
        </div>
        <p className="text-xs text-neutral-600">
          Send <code className="text-black font-semibold">Authorization: Bearer lp_...</code> to{' '}
          <code className="text-blue-800 font-bold">GET /api/mobile/overview</code>,{' '}
          <code className="text-blue-800 font-bold">WSS /api/ws/monitor</code>, or{' '}
          <code className="text-blue-800 font-bold">GET /api/sites/&#123;id&#125;/logs/entries</code>. If behind Cloudflare Access, also include{' '}
          <code className="text-black font-semibold">CF-Access-Client-Id</code> &amp;{' '}
          <code className="text-black font-semibold">CF-Access-Client-Secret</code>.
        </p>

        {newPlainToken && (
          <div className="rounded-lg border-2 border-black bg-[#FFE135] shadow-[3px_3px_0px_0px_#000] p-3 space-y-2">
            <div className="flex items-center justify-between text-xs text-black font-bold">
              <span className="font-semibold">New Bearer Token (shown once):</span>
              <button
                type="button"
                onClick={() => navigator.clipboard.writeText(newPlainToken)}
                className="inline-flex items-center gap-1 text-black font-bold hover:text-black"
              >
                <Copy className="h-3.5 w-3.5" /> Copy Token
              </button>
            </div>
            <div className="break-all rounded bg-[#111111] px-3 py-2 font-mono text-xs text-[#7BF1A8] border-2 border-black">
              {newPlainToken}
            </div>
          </div>
        )}

        <form onSubmit={handleCreateToken} className="grid grid-cols-1 gap-3 sm:grid-cols-4">
          <input
            required
            value={tokenName}
            onChange={(e) => setTokenName(e.target.value)}
            placeholder="Device name (e.g. Pixel Android)"
            className="sm:col-span-2 nb-input px-3 py-2 text-xs font-medium"
          />
          <select
            value={tokenScope}
            onChange={(e) => setTokenScope(e.target.value as 'read' | 'full')}
            className="nb-input px-3 py-2 text-xs font-medium"
          >
            <option value="read">Read-only (Monitoring)</option>
            <option value="full">Full Access (Deploy / Control)</option>
          </select>
          <button
            type="submit"
            className="inline-flex items-center justify-center gap-1.5 rounded-lg nb-btn bg-[#7DD3FC] px-3 py-2 text-xs text-black hover:bg-[#38bdf8]"
          >
            <Plus className="h-3.5 w-3.5" /> Generate Token
          </button>
        </form>

        <div className="divide-y-2 divide-black/15 rounded-lg border-2 border-black bg-[#FAF7F0]">
          {tokens.length === 0 ? (
            <div className="p-4 text-center text-xs text-neutral-500">No API tokens created yet.</div>
          ) : (
            tokens.map((t) => (
              <div key={t.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs">
                <div className="flex items-center gap-2.5">
                  <KeyRound className="h-3.5 w-3.5 text-neutral-600" />
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="font-bold text-black">{t.name}</span>
                      <span className="font-mono text-[11px] text-neutral-600">{t.token_prefix}…</span>
                      <span
                        className={`rounded px-1.5 py-0.5 text-[10px] font-medium uppercase ${
                          t.scope === 'read'
                            ? 'border-2 border-black bg-[#7BF1A8] text-black font-bold'
                            : 'border-2 border-black bg-[#FFE135] text-black font-bold'
                        }`}
                      >
                        {t.scope}
                      </span>
                    </div>
                    <div className="text-[11px] text-neutral-500">
                      Last used: {t.last_used_at ? new Date(t.last_used_at).toLocaleString() : 'never'}
                    </div>
                  </div>
                </div>
                <button
                  onClick={() => handleRevokeToken(t)}
                  className="inline-flex items-center gap-1 nb-btn bg-white px-2.5 py-1 text-black hover:bg-[#FFE135]"
                >
                  <Trash2 className="h-3 w-3" /> Revoke
                </button>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Multi-PHP Runtimes Manager */}
      <div className="nb-card p-5 space-y-4">
        <div className="flex items-center gap-2 text-sm font-extrabold text-black">
          <Cpu className="h-4 w-4 text-indigo-700 font-bold" />
          PHP Runtimes (8.3 – 8.5)
        </div>
        <p className="text-xs text-neutral-600">
          Install and manage multiple PHP-FPM versions side-by-side via Ondrej PPA. Idle sites use{' '}
          <code className="text-black font-semibold">pm = ondemand</code> (~0 MB RAM when idle).
        </p>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          {phpVersions.map((pv) => (
            <div
              key={pv.version}
              className="flex flex-col justify-between gap-3 nb-card-sm bg-[#F6F2E9] p-4"
            >
              <div>
                <div className="flex items-center justify-between">
                  <span className="font-mono text-sm font-extrabold text-black">PHP {pv.version}</span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-medium uppercase ${
                      pv.fpm_active
                        ? 'border-2 border-black bg-[#7BF1A8] text-black font-bold'
                        : pv.installed
                        ? 'border-2 border-black bg-[#FFE135] text-black font-bold'
                        : 'border-2 border-black bg-neutral-200 text-black font-bold'
                    }`}
                  >
                    {pv.installed ? pv.fpm_state : 'not installed'}
                  </span>
                </div>
                <div className="mt-2 space-y-0.5 text-xs text-neutral-600">
                  <div>CLI: {pv.cli_version || '—'}</div>
                  <div>Active Sites: {pv.sites_count}</div>
                </div>
              </div>

              <div className="flex items-center gap-2 pt-1">
                {pv.installed ? (
                  <button
                    onClick={() => handleRestartPHP(pv.version)}
                    disabled={!!phpBusy}
                    className="inline-flex flex-1 items-center justify-center gap-1.5 nb-btn bg-white px-3 py-1.5 text-xs text-black hover:bg-[#FFE135] text-black font-semibold hover:text-black disabled:opacity-50"
                  >
                    <RefreshCw className="h-3.5 w-3.5" />
                    {phpBusy === `restart-${pv.version}` ? 'Restarting...' : 'Restart FPM'}
                  </button>
                ) : (
                  <button
                    onClick={() => handleInstallPHP(pv.version)}
                    disabled={!!phpBusy}
                    className="inline-flex flex-1 items-center justify-center gap-1.5 rounded-lg nb-btn bg-[#C4B5FD] px-3 py-1.5 text-xs text-black hover:bg-[#a78bfa] disabled:opacity-50"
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
        className="nb-card p-5 space-y-4"
      >
        <div className="flex items-center gap-2 text-sm font-extrabold text-black">
          <ShieldCheck className="h-4 w-4 text-emerald-700 font-bold" />
          Cloudflare Zero Trust Access JWT Verification (Optional SSO)
        </div>
        <p className="text-xs text-neutral-600">
          When configured, LaraPanel verifies the <code className="text-black font-semibold">Cf-Access-Jwt-Assertion</code>{' '}
          header against your Cloudflare team JWKS and signs in matching admin emails automatically.
        </p>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label className="block text-xs font-medium text-neutral-800">Team Domain Subdomain</label>
            <input
              value={team}
              onChange={(e) => setTeam(e.target.value)}
              placeholder="myteam (for myteam.cloudflareaccess.com)"
              className="mt-1 w-full nb-input px-3 py-2 text-xs font-medium"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-neutral-800">Application Audience (AUD) Tag</label>
            <input
              value={aud}
              onChange={(e) => setAud(e.target.value)}
              placeholder="64-char hex AUD tag from Cloudflare Access"
              className="mt-1 w-full nb-input px-3 py-2 font-mono text-xs font-medium"
            />
          </div>
        </div>
        <div className="flex justify-end">
          <button
            type="submit"
            className="rounded-lg nb-btn bg-[#FF6B6B] px-4 py-2 text-xs text-black hover:bg-[#ff5252]"
          >
            Save CF Access Settings
          </button>
        </div>
      </form>

      <div className="overflow-hidden nb-card">
        <div className="border-b-2 border-black px-4 py-3 text-xs font-semibold uppercase tracking-wider text-neutral-600">
          Recent Audit Events ({logs.length})
        </div>
        <div className="divide-y-2 divide-black/15 max-h-96 overflow-y-auto">
          {logs.map((l) => (
            <div key={l.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
              <div className="flex items-center gap-2">
                <span className="rounded border border-black bg-[#F6F2E9] px-1.5 py-0.5 text-black font-bold font-mono text-[11px] text-blue-800 font-bold">
                  {l.action}
                </span>
                <span className="text-neutral-800">
                  {l.target_type} {l.target_id}
                </span>
                {l.user_email && <span className="text-neutral-500">by {l.user_email}</span>}
              </div>
              <span className="font-mono text-[11px] text-neutral-500">{l.created_at}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
