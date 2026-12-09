import React, { useEffect, useState } from 'react'
import { Activity, ExternalLink, GitBranch, Plus, Server, X } from 'lucide-react'
import { MetricCard } from '../components/MetricCard'
import type { Route } from '../components/Layout'
import { apiFetch, formatBytes, formatDuration, wsURL, type MonitorSnapshot, type PHPVersionInfo, type Site } from '../lib/api'

interface DashboardProps {
  navigate: (r: Route) => void
}

export const Dashboard: React.FC<DashboardProps> = ({ navigate }) => {
  const [snap, setSnap] = useState<MonitorSnapshot | null>(null)
  const [sites, setSites] = useState<Site[]>([])
  const [loading, setLoading] = useState(true)
  const [showCreate, setShowCreate] = useState(false)
  const [createdKey, setCreatedKey] = useState<{ site: Site } | null>(null)

  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [domain, setDomain] = useState('')
  const [repoURL, setRepoURL] = useState('')
  const [branch, setBranch] = useState('main')
  const [phpVersion, setPhpVersion] = useState('8.3')
  const [phpVersions, setPhpVersions] = useState<PHPVersionInfo[]>([])
  const [fpmMax, setFpmMax] = useState(6)
  const [fpmMem, setFpmMem] = useState(128)
  const [creating, setCreating] = useState(false)
  const [formError, setFormError] = useState('')

  const loadSites = async () => {
    try {
      const res = await apiFetch<{ sites: Site[] }>('/api/sites')
      setSites(res.sites)
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void loadSites()
    apiFetch<{ versions: PHPVersionInfo[] }>('/api/php/versions')
      .then((r) => setPhpVersions(r.versions))
      .catch(() => {})
    apiFetch<{ snapshot: MonitorSnapshot }>('/api/monitor/snapshot')
      .then((r) => setSnap(r.snapshot))
      .catch(() => {})

    const ws = new WebSocket(wsURL('/api/ws/monitor'))
    ws.onmessage = (ev) => {
      try {
        setSnap(JSON.parse(ev.data))
      } catch {
        // ignore parse errors
      }
    }
    return () => ws.close()
  }, [])

  useEffect(() => {
    if (!showCreate) return
    apiFetch<{ versions: PHPVersionInfo[] }>('/api/php/versions')
      .then((r) => setPhpVersions(r.versions))
      .catch(() => {})
  }, [showCreate])

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    setFormError('')
    setCreating(true)
    try {
      const res = await apiFetch<{ site: Site }>('/api/sites', {
        method: 'POST',
        body: JSON.stringify({
          name,
          slug,
          domain,
          repo_url: repoURL,
          branch,
          php_version: phpVersion,
          fpm_max_children: fpmMax,
          fpm_memory_limit_mb: fpmMem,
        }),
      })
      setShowCreate(false)
      setCreatedKey({ site: res.site })
      setName('')
      setSlug('')
      setDomain('')
      setRepoURL('')
      await loadSites()
    } catch (err: unknown) {
      setFormError(err instanceof Error ? err.message : 'Failed to create site')
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-extrabold tracking-tight text-black">Server Overview</h1>
          <p className="text-xs text-neutral-600">
            {snap
              ? `${snap.hostname} · ${snap.cpu_cores} vCPU · Up ${formatDuration(snap.uptime_seconds)} · Load ${snap.load_1.toFixed(2)} ${snap.load_5.toFixed(2)} ${snap.load_15.toFixed(2)} · Panel RSS ${formatBytes(snap.panel_rss_bytes)}`
              : 'Connecting to live server telemetry...'}
          </p>
        </div>
        <button
          onClick={() => setShowCreate(true)}
          className="inline-flex items-center gap-2 rounded-lg nb-btn bg-[#FF6B6B] px-3.5 py-2 text-sm text-black hover:bg-[#ff5252]"
        >
          <Plus className="h-4 w-4" />
          New Laravel Site
        </button>
      </div>

      {/* Live Metrics */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <MetricCard
          label="CPU Usage"
          value={snap ? `${snap.cpu_percent.toFixed(1)}%` : '--'}
          sub={snap ? `${snap.cpu_cores} vCPU cores` : 'Sampling...'}
          percent={snap?.cpu_percent ?? 0}
          accent="sky"
        />
        <MetricCard
          label="Memory (RAM)"
          value={snap ? formatBytes(snap.ram_used_bytes) : '--'}
          sub={snap ? `of ${formatBytes(snap.ram_total_bytes)}` : 'Sampling...'}
          percent={snap?.ram_percent ?? 0}
          accent="emerald"
        />
        <MetricCard
          label="Swap (4 GB Buffer)"
          value={snap ? formatBytes(snap.swap_used_bytes) : '--'}
          sub={snap ? `of ${formatBytes(snap.swap_total_bytes)}` : 'Sampling...'}
          percent={snap?.swap_percent ?? 0}
          accent="amber"
        />
        <MetricCard
          label="Root Disk (/)"
          value={snap ? formatBytes(snap.disk_used_bytes) : '--'}
          sub={snap ? `of ${formatBytes(snap.disk_total_bytes)}` : 'Sampling...'}
          percent={snap?.disk_percent ?? 0}
          accent="rose"
        />
      </div>

      {/* Systemd Services */}
      {snap && (
        <div className="nb-card p-4">
          <div className="mb-3 flex items-center gap-2 text-xs font-medium uppercase tracking-wider text-neutral-600">
            <Activity className="h-3.5 w-3.5 text-emerald-700 font-bold" />
            Host Services (Loopback + Cloudflare Tunnel)
          </div>
          <div className="flex flex-wrap gap-2">
            {snap.services.map((svc) => (
              <div
                key={svc.name}
                className="inline-flex items-center gap-2 rounded-lg border-2 border-black bg-[#F6F2E9] shadow-[2px_2px_0px_0px_#000] px-3 py-1.5 text-xs"
              >
                <span
                  className={`h-2 w-2 rounded-full ${
                    svc.active ? 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.6)]' : 'bg-slate-600'
                  }`}
                />
                <span className="font-mono text-black font-semibold">{svc.name}</span>
                <span className="text-neutral-500">{svc.state}</span>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Sites List */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold uppercase tracking-wider text-neutral-800">
            Laravel Applications ({sites.length})
          </h2>
        </div>

        {loading ? (
          <div className="nb-card p-8 text-center text-sm text-neutral-600">
            Loading sites...
          </div>
        ) : sites.length === 0 ? (
          <div className="rounded-xl border-2 border-dashed border-black bg-white shadow-[4px_4px_0px_0px_#000] p-10 text-center">
            <Server className="mx-auto h-8 w-8 text-slate-600" />
            <h3 className="mt-3 text-sm font-medium text-black font-semibold">No Laravel sites yet</h3>
            <p className="mt-1 text-xs text-neutral-600">
              Create your first site to provision its isolated PHP 8.3-FPM pool, Caddy route, and Ed25519 deploy key.
            </p>
          </div>
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {sites.map((site) => (
              <div
                key={site.id}
                onClick={() => navigate({ name: 'site', id: site.id })}
                className="group cursor-pointer nb-card p-5 transition hover:-translate-x-0.5 hover:-translate-y-0.5 hover:shadow-[6px_6px_0px_0px_#000]"
              >
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <div className="flex items-center gap-2">
                      <h3 className="font-extrabold text-black group-hover:text-rose-700 font-bold">{site.name}</h3>
                      <span className="rounded border border-black bg-[#F6F2E9] px-1.5 py-0.5 text-black font-bold font-mono text-[11px] text-neutral-600">
                        {site.slug}
                      </span>
                    </div>
                    <div className="mt-1 flex items-center gap-1.5 text-xs text-blue-700 font-bold">
                      <ExternalLink className="h-3 w-3" />
                      {site.domain}
                    </div>
                  </div>
                  <span
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium capitalize ${
                      site.status === 'active'
                        ? 'border-2 border-black bg-[#7BF1A8] text-black font-bold'
                        : site.status === 'deploying'
                        ? 'border-2 border-black bg-[#FFE135] text-black font-bold'
                        : 'border-2 border-black bg-[#FF6B6B] text-black font-bold'
                    }`}
                  >
                    {site.status}
                  </span>
                </div>

                <div className="mt-4 flex flex-wrap items-center gap-4 border-t-2 border-black pt-3 text-xs text-neutral-600">
                  <span className="inline-flex items-center gap-1 font-mono">
                    <GitBranch className="h-3.5 w-3.5 text-neutral-500" />
                    {site.branch}
                  </span>
                  <span>
                    Release:{' '}
                    <span className="font-mono text-black font-semibold">
                      {site.current_release || 'not deployed'}
                    </span>
                  </span>
                  <span>PHP {site.php_version} (ondemand:{site.fpm_max_children})</span>
                  {site.maintenance_mode && (
                    <span className="rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] text-black font-bold">
                      Maintenance
                    </span>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Create Site Modal */}
      {showCreate && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
          <div className="w-full max-w-lg rounded-xl border-2 border-black bg-white p-6 shadow-[6px_6px_0px_0px_#000]">
            <div className="flex items-center justify-between">
              <h2 className="text-base font-extrabold text-black">Create Laravel Site</h2>
              <button onClick={() => setShowCreate(false)} className="text-neutral-600 hover:text-black">
                <X className="h-5 w-5" />
              </button>
            </div>
            <form onSubmit={handleCreate} className="mt-4 space-y-3.5">
              {formError && (
                <div className="rounded-lg border-2 border-black bg-[#FF6B6B] px-3 py-2 text-xs font-bold text-black shadow-[2px_2px_0px_0px_#000]">
                  {formError}
                </div>
              )}
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="block text-xs font-medium text-neutral-800">App Name</label>
                  <input
                    required
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value)
                      if (!slug) {
                        setSlug(
                          e.target.value
                            .toLowerCase()
                            .replace(/[^a-z0-9]+/g, '-')
                            .replace(/^-|-$/g, '')
                            .slice(0, 28)
                        )
                      }
                    }}
                    placeholder="My SaaS App"
                    className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-neutral-800">Slug (user lp-&lt;slug&gt;)</label>
                  <input
                    required
                    value={slug}
                    onChange={(e) => setSlug(e.target.value.toLowerCase())}
                    placeholder="my-saas"
                    className="mt-1 w-full nb-input px-3 py-2 font-mono text-sm font-medium"
                  />
                </div>
              </div>

              <div>
                <label className="block text-xs font-medium text-neutral-800">
                  Hostname (matched by Caddy on 127.0.0.1:80 via Cloudflare Tunnel)
                </label>
                <input
                  required
                  value={domain}
                  onChange={(e) => setDomain(e.target.value)}
                  placeholder="app.yourdomain.com"
                  className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
                />
              </div>

              <div className="grid grid-cols-3 gap-3">
                <div className="col-span-2">
                  <label className="block text-xs font-medium text-neutral-800">Git Repository URL (SSH)</label>
                  <input
                    required
                    value={repoURL}
                    onChange={(e) => setRepoURL(e.target.value)}
                    placeholder="git@github.com:user/repo.git"
                    className="mt-1 w-full nb-input px-3 py-2 font-mono text-xs font-medium"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-neutral-800">Branch</label>
                  <input
                    required
                    value={branch}
                    onChange={(e) => setBranch(e.target.value)}
                    className="mt-1 w-full nb-input px-3 py-2 font-mono text-sm font-medium"
                  />
                </div>
              </div>

              <div className="grid grid-cols-3 gap-3">
                <div>
                  <label className="block text-xs font-medium text-neutral-800">PHP Version</label>
                  <select
                    value={phpVersion}
                    onChange={(e) => setPhpVersion(e.target.value)}
                    className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
                  >
                    {(phpVersions.length > 0
                      ? phpVersions
                      : [
                          { version: '8.3', installed: true },
                          { version: '8.4', installed: false },
                          { version: '8.5', installed: false },
                        ]
                    ).map((pv) => (
                      <option key={pv.version} value={pv.version} disabled={!pv.installed}>
                        PHP {pv.version} {!pv.installed ? '(install in Settings)' : ''}
                      </option>
                    ))}
                  </select>
                </div>
                <div>
                  <label className="block text-xs font-medium text-neutral-800">FPM Max Children</label>
                  <input
                    type="number"
                    min={1}
                    max={30}
                    value={fpmMax}
                    onChange={(e) => setFpmMax(Number(e.target.value))}
                    className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
                  />
                </div>
                <div>
                  <label className="block text-xs font-medium text-neutral-800">Memory Limit (MB)</label>
                  <input
                    type="number"
                    min={64}
                    max={1024}
                    value={fpmMem}
                    onChange={(e) => setFpmMem(Number(e.target.value))}
                    className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
                  />
                </div>
              </div>

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setShowCreate(false)}
                  className="rounded-lg border border-black px-4 py-2 text-xs font-medium text-neutral-800"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={creating}
                  className="rounded-lg nb-btn bg-[#FF6B6B] px-4 py-2 text-xs text-black hover:bg-[#ff5252] disabled:opacity-50"
                >
                  {creating ? 'Provisioning...' : 'Provision Site'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Deploy Key Created Modal */}
      {createdKey && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
          <div className="w-full max-w-lg rounded-xl border-2 border-black bg-white p-6 shadow-[6px_6px_0px_0px_#000] space-y-4">
            <h2 className="text-base font-extrabold text-black">Site Provisioned: {createdKey.site.name}</h2>
            <p className="text-xs text-neutral-800">
              1. Add this Ed25519 deploy key to GitHub/GitLab with read access.
              <br />
              2. In Cloudflare Zero Trust Tunnel, route{' '}
              <span className="font-mono text-blue-800 font-bold">{createdKey.site.domain}</span> to{' '}
              <span className="font-mono text-emerald-800 font-bold">http://127.0.0.1:80</span>.
            </p>
            <textarea
              readOnly
              rows={3}
              value={createdKey.site.deploy_key_pub}
              className="w-full rounded-lg border border-black bg-[#111111] p-3 font-mono text-xs text-[#7BF1A8] border-2 border-black"
            />
            <div className="flex justify-end gap-2">
              <button
                onClick={() => {
                  const id = createdKey.site.id
                  setCreatedKey(null)
                  navigate({ name: 'site', id })
                }}
                className="rounded-lg nb-btn bg-[#FF6B6B] px-4 py-2 text-xs text-black hover:bg-[#ff5252]"
              >
                Open Site Console
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
