import React, { useCallback, useEffect, useState } from 'react'
import {
  ArrowLeft,
  Clock,
  Copy,
  Key,
  Play,
  RefreshCw,
  Rocket,
  RotateCcw,
  Save,
  Settings as SettingsIcon,
  Square,
  Terminal,
  Trash2,
} from 'lucide-react'
import { TerminalLog } from '../components/TerminalLog'
import type { Route } from '../components/Layout'
import {
  apiFetch,
  wsURL,
  type ArtisanResult,
  type Deployment,
  type EnvRevision,
  type EnvState,
  type PHPVersionInfo,
  type QueueWorker,
  type Site,
} from '../lib/api'

interface SiteDetailProps {
  siteId: number
  navigate: (r: Route) => void
}

type Tab = 'deploy' | 'env' | 'workers' | 'settings'

export const SiteDetail: React.FC<SiteDetailProps> = ({ siteId, navigate }) => {
  const [site, setSite] = useState<Site | null>(null)
  const [webhookSecret, setWebhookSecret] = useState('')
  const [webhookURL, setWebhookURL] = useState('')
  const [tab, setTab] = useState<Tab>('deploy')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  // Deployments state
  const [deployments, setDeployments] = useState<Deployment[]>([])
  const [activeDeployID, setActiveDeployID] = useState<number | null>(null)
  const [logLines, setLogLines] = useState<string[]>([])
  const [logStatus, setLogStatus] = useState('')
  const [deploying, setDeploying] = useState(false)

  // Env & Artisan state
  const [envState, setEnvState] = useState<EnvState | null>(null)
  const [envContent, setEnvContent] = useState('')
  const [revisions, setRevisions] = useState<EnvRevision[]>([])
  const [artisanOut, setArtisanOut] = useState<ArtisanResult | null>(null)
  const [artisanBusy, setArtisanBusy] = useState('')

  // Workers & Scheduler state
  const [workers, setWorkers] = useState<QueueWorker[]>([])
  const [wName, setWName] = useState('default')
  const [wQueue, setWQueue] = useState('default')
  const [wProcs, setWProcs] = useState(1)
  const [wMem, setWMem] = useState(128)
  const [workerLogText, setWorkerLogText] = useState('')
  const [schedLogText, setSchedLogText] = useState('')

  // Settings form state
  const [editDomain, setEditDomain] = useState('')
  const [editRepo, setEditRepo] = useState('')
  const [editBranch, setEditBranch] = useState('')
  const [editPHPVersion, setEditPHPVersion] = useState('8.3')
  const [phpVersions, setPhpVersions] = useState<PHPVersionInfo[]>([])
  const [editAutoDeploy, setEditAutoDeploy] = useState(false)
  const [editForceHTTPS, setEditForceHTTPS] = useState(true)
  const [editNodeBuild, setEditNodeBuild] = useState(true)
  const [editMigrations, setEditMigrations] = useState(true)
  const [editFpmMax, setEditFpmMax] = useState(6)
  const [editFpmMem, setEditFpmMem] = useState(128)
  const [editKeep, setEditKeep] = useState(5)

  const loadSite = useCallback(async () => {
    const res = await apiFetch<{ site: Site; webhook_secret: string; webhook_url: string }>(
      `/api/sites/${siteId}`
    )
    setSite(res.site)
    setWebhookSecret(res.webhook_secret)
    setWebhookURL(res.webhook_url)
    setEditDomain(res.site.domain)
    setEditRepo(res.site.repo_url)
    setEditBranch(res.site.branch)
    setEditPHPVersion(res.site.php_version || '8.3')
    setEditAutoDeploy(res.site.auto_deploy)
    setEditForceHTTPS(res.site.force_https)
    setEditNodeBuild(res.site.node_build_enabled)
    setEditMigrations(res.site.run_migrations)
    setEditFpmMax(res.site.fpm_max_children)
    setEditFpmMem(res.site.fpm_memory_limit_mb)
    setEditKeep(res.site.keep_releases)
  }, [siteId])

  const loadDeployments = useCallback(async () => {
    const res = await apiFetch<{ deployments: Deployment[] }>(`/api/sites/${siteId}/deployments`)
    setDeployments(res.deployments)
  }, [siteId])

  const loadEnv = useCallback(async () => {
    const [eRes, rRes] = await Promise.all([
      apiFetch<{ env: EnvState }>(`/api/sites/${siteId}/env`),
      apiFetch<{ revisions: EnvRevision[] }>(`/api/sites/${siteId}/env/revisions`),
    ])
    setEnvState(eRes.env)
    setEnvContent(eRes.env.content)
    setRevisions(rRes.revisions)
  }, [siteId])

  const loadWorkers = useCallback(async () => {
    const res = await apiFetch<{ workers: QueueWorker[] }>(`/api/sites/${siteId}/workers`)
    setWorkers(res.workers)
  }, [siteId])

  useEffect(() => {
    apiFetch<{ versions: PHPVersionInfo[] }>('/api/php/versions')
      .then((r) => setPhpVersions(r.versions))
      .catch(() => {})
    Promise.all([loadSite(), loadDeployments(), loadEnv(), loadWorkers()]).catch((e) =>
      setError(e instanceof Error ? e.message : 'Failed to load site')
    )
  }, [loadSite, loadDeployments, loadEnv, loadWorkers])

  // Stream deployment output over WebSocket when activeDeployID is selected
  useEffect(() => {
    if (!activeDeployID) return
    setLogLines([])
    setLogStatus('connecting')
    const ws = new WebSocket(wsURL(`/api/ws/deployments/${activeDeployID}`))
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data) as { line?: string; done?: boolean; status?: string }
        if (msg.line) {
          setLogLines((prev) => [...prev, msg.line!])
        }
        if (msg.done) {
          setLogStatus(msg.status || 'done')
          setDeploying(false)
          void loadDeployments()
          void loadSite()
        }
      } catch {
        // ignore
      }
    }
    ws.onerror = () => setLogStatus('disconnected')
    return () => ws.close()
  }, [activeDeployID, loadDeployments, loadSite])

  const handleDeployNow = async () => {
    setError('')
    setDeploying(true)
    try {
      const res = await apiFetch<{ deployment: Deployment }>(`/api/sites/${siteId}/deploy`, {
        method: 'POST',
      })
      setActiveDeployID(res.deployment.id)
      await loadDeployments()
    } catch (e: unknown) {
      setDeploying(false)
      setError(e instanceof Error ? e.message : 'Deploy failed')
    }
  }

  const handleRollback = async (deployId: number) => {
    setError('')
    setNotice('')
    try {
      const res = await apiFetch<{ deployment: Deployment }>(`/api/sites/${siteId}/rollback/${deployId}`, {
        method: 'POST',
      })
      setNotice(`Rolled back atomically to ${res.deployment.release_name}`)
      await Promise.all([loadSite(), loadDeployments()])
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Rollback failed')
    }
  }

  const handleSaveEnv = async () => {
    setError('')
    setNotice('')
    try {
      const res = await apiFetch<{ env: EnvState }>(`/api/sites/${siteId}/env`, {
        method: 'PUT',
        body: JSON.stringify({ content: envContent }),
      })
      setEnvState(res.env)
      setNotice(`Encrypted .env saved (v${res.env.version}) and synced to shared/.env`)
      await loadEnv()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Failed to save .env')
    }
  }

  const handleArtisan = async (action: string) => {
    setError('')
    setArtisanBusy(action)
    try {
      const res = await apiFetch<{ result: ArtisanResult }>(`/api/sites/${siteId}/artisan`, {
        method: 'POST',
        body: JSON.stringify({ action }),
      })
      setArtisanOut(res.result)
      await loadSite()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Artisan command failed')
    } finally {
      setArtisanBusy('')
    }
  }

  const handleCreateWorker = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    try {
      await apiFetch(`/api/sites/${siteId}/workers`, {
        method: 'POST',
        body: JSON.stringify({
          name: wName,
          connection: 'redis',
          queue: wQueue,
          numprocs: wProcs,
          tries: 3,
          timeout: 90,
          sleep: 3,
          max_time: 3600,
          memory_limit_mb: wMem,
          stopwaitsecs: 60,
          auto_start: true,
        }),
      })
      setNotice(`Worker "${wName}" configured in Supervisor`)
      await loadWorkers()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Failed to save worker')
    }
  }

  const handleWorkerAction = async (workerId: number, action: 'start' | 'stop' | 'restart') => {
    setError('')
    try {
      await apiFetch(`/api/sites/${siteId}/workers/${workerId}/${action}`, { method: 'POST' })
      await loadWorkers()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Worker action failed')
    }
  }

  const handleToggleScheduler = async () => {
    if (!site) return
    setError('')
    try {
      await apiFetch(`/api/sites/${siteId}/scheduler`, {
        method: 'POST',
        body: JSON.stringify({ enabled: !site.scheduler_enabled }),
      })
      await loadSite()
      setNotice(`Laravel cron scheduler ${!site.scheduler_enabled ? 'enabled' : 'disabled'}`)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Failed to toggle scheduler')
    }
  }

  const handleSaveSettings = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!site) return
    setError('')
    setNotice('')
    try {
      await apiFetch(`/api/sites/${siteId}`, {
        method: 'PUT',
        body: JSON.stringify({
          name: site.name,
          domain: editDomain,
          aliases: site.aliases,
          force_https: editForceHTTPS,
          repo_url: editRepo,
          branch: editBranch,
          php_version: editPHPVersion,
          auto_deploy: editAutoDeploy,
          fpm_max_children: editFpmMax,
          fpm_memory_limit_mb: editFpmMem,
          node_build_enabled: editNodeBuild,
          run_migrations: editMigrations,
          keep_releases: editKeep,
          redis_db_index: site.redis_db_index,
        }),
      })
      await loadSite()
      setNotice('Site configuration, PHP-FPM pool, and Caddy route updated')
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Failed to update site')
    }
  }

  const handleDeleteSite = async () => {
    if (!site) return
    if (!window.confirm(`Delete "${site.name}" and remove all releases, workers, and FPM pool?`)) return
    await apiFetch(`/api/sites/${siteId}`, { method: 'DELETE' })
    navigate({ name: 'dashboard' })
  }

  if (!site) {
    return <div className="text-sm text-slate-400">Loading site...</div>
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <button
            onClick={() => navigate({ name: 'dashboard' })}
            className="rounded-lg border border-slate-800 bg-slate-900 p-2 text-slate-300 hover:text-white"
          >
            <ArrowLeft className="h-4 w-4" />
          </button>
          <div>
            <div className="flex items-center gap-2">
              <h1 className="text-xl font-semibold text-white">{site.name}</h1>
              <span className="rounded bg-slate-800 px-2 py-0.5 font-mono text-xs text-slate-300">
                {site.domain}
              </span>
              <span className="rounded bg-indigo-500/15 px-2 py-0.5 font-mono text-xs text-indigo-300 ring-1 ring-indigo-500/30">
                PHP {site.php_version}
              </span>
            </div>
            <p className="text-xs text-slate-400">
              Current release:{' '}
              <span className="font-mono text-slate-200">{site.current_release || 'none'}</span> · User:{' '}
              <span className="font-mono">lp-{site.slug}</span>
            </p>
          </div>
        </div>

        <button
          onClick={handleDeployNow}
          disabled={deploying}
          className="inline-flex items-center gap-2 rounded-lg bg-rose-600 px-4 py-2 text-sm font-medium text-white hover:bg-rose-500 disabled:opacity-50"
        >
          <Rocket className="h-4 w-4" />
          {deploying ? 'Deploying...' : 'Deploy Now'}
        </button>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300">
          {error}
        </div>
      )}
      {notice && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300">
          {notice}
        </div>
      )}

      {/* Tabs */}
      <div className="flex gap-1 border-b border-slate-800">
        {[
          { id: 'deploy' as Tab, label: 'Deployments & Git', icon: <Rocket className="h-4 w-4" /> },
          { id: 'env' as Tab, label: '.env & Artisan', icon: <Terminal className="h-4 w-4" /> },
          { id: 'workers' as Tab, label: 'Workers & Scheduler', icon: <Clock className="h-4 w-4" /> },
          { id: 'settings' as Tab, label: 'Settings', icon: <SettingsIcon className="h-4 w-4" /> },
        ].map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            className={`flex items-center gap-2 border-b-2 px-4 py-2.5 text-sm font-medium transition ${
              tab === t.id
                ? 'border-rose-500 text-white'
                : 'border-transparent text-slate-400 hover:text-slate-200'
            }`}
          >
            {t.icon}
            {t.label}
          </button>
        ))}
      </div>

      {/* TAB 1: DEPLOYMENTS */}
      {tab === 'deploy' && (
        <div className="space-y-6">
          {activeDeployID && (
            <TerminalLog
              lines={logLines}
              title={`Live Deployment #${activeDeployID}`}
              statusBadge={logStatus}
            />
          )}

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                  SSH Deploy Key (Ed25519)
                </span>
                <button
                  onClick={() => navigator.clipboard.writeText(site.deploy_key_pub)}
                  className="inline-flex items-center gap-1 text-xs text-sky-400 hover:text-sky-300"
                >
                  <Copy className="h-3.5 w-3.5" /> Copy
                </button>
              </div>
              <pre className="overflow-x-auto rounded-lg bg-slate-950 p-3 font-mono text-[11px] text-emerald-300">
                {site.deploy_key_pub}
              </pre>
            </div>

            <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-2">
              <span className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                Git Webhook Auto-Deploy
              </span>
              <div className="rounded-lg bg-slate-950 p-2.5 font-mono text-xs text-slate-300">
                POST {window.location.origin}
                {webhookURL}
              </div>
              <div className="flex items-center justify-between gap-2 text-xs text-slate-400">
                <span className="truncate font-mono">Secret: {webhookSecret}</span>
                <button
                  onClick={() => navigator.clipboard.writeText(webhookSecret)}
                  className="shrink-0 text-sky-400 hover:text-sky-300"
                >
                  Copy
                </button>
              </div>
            </div>
          </div>

          <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/50">
            <div className="border-b border-slate-800 px-4 py-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
              Release History
            </div>
            <div className="divide-y divide-slate-800/80">
              {deployments.length === 0 ? (
                <div className="p-6 text-center text-xs text-slate-500">No deployments yet.</div>
              ) : (
                deployments.map((d) => (
                  <div key={d.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs">
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span className="font-mono font-semibold text-white">{d.release_name}</span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] font-medium uppercase ${
                            d.status === 'success'
                              ? 'bg-emerald-500/15 text-emerald-300'
                              : d.status === 'running'
                              ? 'bg-amber-500/15 text-amber-300'
                              : 'bg-rose-500/15 text-rose-300'
                          }`}
                        >
                          {d.status}
                        </span>
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-400">
                          {d.trigger_type}
                        </span>
                        {site.current_release === d.release_name && (
                          <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-sky-300">
                            CURRENT
                          </span>
                        )}
                      </div>
                      <div className="text-slate-400">
                        {d.commit_message || d.error_message || 'Release'} ·{' '}
                        <span className="font-mono">{(d.duration_ms / 1000).toFixed(1)}s</span>
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => setActiveDeployID(d.id)}
                        className="rounded-lg border border-slate-700 px-2.5 py-1 text-slate-300 hover:text-white"
                      >
                        View Log
                      </button>
                      {d.status === 'success' &&
                        d.is_retained &&
                        site.current_release !== d.release_name && (
                          <button
                            onClick={() => handleRollback(d.id)}
                            className="inline-flex items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-amber-300 hover:bg-amber-500/20"
                          >
                            <RotateCcw className="h-3 w-3" /> Rollback
                          </button>
                        )}
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {/* TAB 2: .ENV & ARTISAN */}
      {tab === 'env' && (
        <div className="space-y-6">
          <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                Quick Artisan Actions
              </div>
              <div className="flex items-center gap-2 text-xs">
                <span>Maintenance:</span>
                <span className={site.maintenance_mode ? 'text-amber-300 font-medium' : 'text-emerald-300'}>
                  {site.maintenance_mode ? 'DOWN (503)' : 'LIVE'}
                </span>
                {site.maintenance_mode && site.maintenance_secret && (
                  <span className="font-mono text-sky-300">/{site.maintenance_secret}</span>
                )}
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              {[
                { action: 'migrate', label: 'php artisan migrate --force' },
                { action: 'optimize:clear', label: 'optimize:clear' },
                { action: 'optimize', label: 'optimize' },
                { action: 'storage:link', label: 'storage:link' },
                { action: 'queue:restart', label: 'queue:restart' },
                {
                  action: site.maintenance_mode ? 'up' : 'down',
                  label: site.maintenance_mode ? 'artisan up (Exit Maintenance)' : 'artisan down (Maintenance)',
                },
              ].map((btn) => (
                <button
                  key={btn.action}
                  onClick={() => handleArtisan(btn.action)}
                  disabled={!!artisanBusy}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 font-mono text-xs text-slate-200 hover:border-rose-500/50 hover:text-white disabled:opacity-50"
                >
                  {artisanBusy === btn.action ? 'Running...' : btn.label}
                </button>
              ))}
            </div>
            {artisanOut && (
              <pre className="rounded-lg border border-slate-800 bg-slate-950 p-3 font-mono text-xs text-slate-200 whitespace-pre-wrap">
                $ {artisanOut.command} (exit {artisanOut.exit_code}, {artisanOut.duration_ms}ms)
                {'\n'}
                {artisanOut.output}
              </pre>
            )}
          </div>

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
            <div className="lg:col-span-2 rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-slate-400">
                  <Key className="h-3.5 w-3.5 text-emerald-400" />
                  Encrypted .env Editor (AES-256-GCM · v{envState?.version ?? 0})
                </div>
                <button
                  onClick={handleSaveEnv}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-rose-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-rose-500"
                >
                  <Save className="h-3.5 w-3.5" /> Save & Sync to Disk
                </button>
              </div>
              <textarea
                rows={18}
                value={envContent}
                onChange={(e) => setEnvContent(e.target.value)}
                spellCheck={false}
                className="w-full rounded-lg border border-slate-800 bg-slate-950 p-3 font-mono text-xs leading-relaxed text-emerald-200 focus:border-rose-500 focus:outline-none"
              />
            </div>

            <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-3">
              <div className="text-xs font-semibold uppercase tracking-wider text-slate-400">
                .env Revision History
              </div>
              <div className="space-y-2 max-h-96 overflow-y-auto">
                {revisions.map((rev) => (
                  <div
                    key={rev.id}
                    className="flex items-center justify-between rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-xs"
                  >
                    <div>
                      <div className="font-mono text-slate-200">v{rev.version}</div>
                      <div className="text-[11px] text-slate-500">
                        {new Date(rev.created_at).toLocaleString()}
                      </div>
                    </div>
                    <button
                      onClick={async () => {
                        await apiFetch(`/api/sites/${siteId}/env/restore/${rev.id}`, { method: 'POST' })
                        await loadEnv()
                      }}
                      className="text-sky-400 hover:text-sky-300"
                    >
                      Restore
                    </button>
                  </div>
                ))}
              </div>
            </div>
          </div>
        </div>
      )}

      {/* TAB 3: WORKERS & SCHEDULER */}
      {tab === 'workers' && (
        <div className="space-y-6">
          {/* Scheduler Card */}
          <div className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="text-sm font-semibold text-white">Laravel Cron Scheduler</h3>
                <p className="font-mono text-xs text-slate-400">
                  * * * * * lp-{site.slug} php artisan schedule:run
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  onClick={async () => {
                    const r = await apiFetch<{ log: string }>(`/api/sites/${siteId}/scheduler/log`)
                    setSchedLogText(r.log || '(empty scheduler.log)')
                  }}
                  className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:text-white"
                >
                  Tail Log
                </button>
                <button
                  onClick={handleToggleScheduler}
                  className={`rounded-lg px-3.5 py-1.5 text-xs font-medium ${
                    site.scheduler_enabled
                      ? 'bg-emerald-600 text-white hover:bg-emerald-500'
                      : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
                  }`}
                >
                  {site.scheduler_enabled ? 'Enabled (Click to Disable)' : 'Disabled (Click to Enable)'}
                </button>
              </div>
            </div>
            {schedLogText && (
              <pre className="max-h-48 overflow-y-auto rounded-lg bg-slate-950 p-3 font-mono text-xs text-slate-300">
                {schedLogText}
              </pre>
            )}
          </div>

          {/* Add Worker Form */}
          <form
            onSubmit={handleCreateWorker}
            className="rounded-xl border border-slate-800 bg-slate-900/50 p-4 space-y-3"
          >
            <div className="text-xs font-semibold uppercase tracking-wider text-slate-400">
              Add Supervisor Queue Worker
            </div>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
              <input
                required
                value={wName}
                onChange={(e) => setWName(e.target.value)}
                placeholder="name (default)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
              <input
                required
                value={wQueue}
                onChange={(e) => setWQueue(e.target.value)}
                placeholder="queue (default,emails)"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
              <input
                type="number"
                min={1}
                max={8}
                value={wProcs}
                onChange={(e) => setWProcs(Number(e.target.value))}
                placeholder="procs"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
              <input
                type="number"
                min={32}
                max={1024}
                value={wMem}
                onChange={(e) => setWMem(Number(e.target.value))}
                placeholder="memory MB"
                className="rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
              />
              <button
                type="submit"
                className="rounded-lg bg-rose-600 px-3 py-2 text-xs font-medium text-white hover:bg-rose-500"
              >
                Add Worker
              </button>
            </div>
          </form>

          {/* Workers List */}
          <div className="space-y-3">
            {workers.map((w) => (
              <div
                key={w.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/50 p-4 text-xs"
              >
                <div>
                  <div className="flex items-center gap-2">
                    <span className="font-mono font-semibold text-white">{w.name}</span>
                    <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[11px] text-slate-300">
                      {w.runtime_status || 'UNKNOWN'}
                    </span>
                  </div>
                  <div className="mt-1 text-slate-400">
                    connection={w.connection} · queue={w.queue} · procs={w.numprocs} · mem={w.memory_limit_mb}MB
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={() => handleWorkerAction(w.id, 'start')}
                    className="rounded border border-slate-700 p-1.5 text-emerald-400 hover:bg-slate-800"
                    title="Start"
                  >
                    <Play className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() => handleWorkerAction(w.id, 'restart')}
                    className="rounded border border-slate-700 p-1.5 text-sky-400 hover:bg-slate-800"
                    title="Restart"
                  >
                    <RefreshCw className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() => handleWorkerAction(w.id, 'stop')}
                    className="rounded border border-slate-700 p-1.5 text-amber-400 hover:bg-slate-800"
                    title="Stop"
                  >
                    <Square className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={async () => {
                      const r = await apiFetch<{ log: string }>(`/api/sites/${siteId}/workers/${w.id}/log`)
                      setWorkerLogText(r.log || `(empty worker-${w.name}.log)`)
                    }}
                    className="rounded border border-slate-700 px-2 py-1 text-slate-300 hover:bg-slate-800"
                  >
                    Log
                  </button>
                  <button
                    onClick={async () => {
                      await apiFetch(`/api/sites/${siteId}/workers/${w.id}`, { method: 'DELETE' })
                      await loadWorkers()
                    }}
                    className="rounded border border-slate-700 p-1.5 text-rose-400 hover:bg-slate-800"
                    title="Delete"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
            {workerLogText && (
              <pre className="max-h-60 overflow-y-auto rounded-xl border border-slate-800 bg-slate-950 p-4 font-mono text-xs text-slate-300">
                {workerLogText}
              </pre>
            )}
          </div>
        </div>
      )}

      {/* TAB 4: SETTINGS */}
      {tab === 'settings' && (
        <form
          onSubmit={handleSaveSettings}
          className="rounded-xl border border-slate-800 bg-slate-900/50 p-6 space-y-4"
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label className="block text-xs font-medium text-slate-300">Domain</label>
              <input
                value={editDomain}
                onChange={(e) => setEditDomain(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-300">Branch</label>
              <input
                value={editBranch}
                onChange={(e) => setEditBranch(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-sm text-white"
              />
            </div>
            <div className="sm:col-span-2">
              <label className="block text-xs font-medium text-slate-300">Git Repo URL</label>
              <input
                value={editRepo}
                onChange={(e) => setEditRepo(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-300">PHP Runtime Version</label>
              <select
                value={editPHPVersion}
                onChange={(e) => setEditPHPVersion(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              >
                {(phpVersions.length > 0
                  ? phpVersions
                  : [
                      { version: '8.3', installed: true },
                      { version: '8.4', installed: false },
                      { version: '8.5', installed: false },
                    ]
                ).map((pv) => (
                  <option
                    key={pv.version}
                    value={pv.version}
                    disabled={!pv.installed && pv.version !== site.php_version}
                  >
                    PHP {pv.version} {!pv.installed ? '(not installed — install in Settings)' : ''}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-300">PHP-FPM Max Children</label>
              <input
                type="number"
                value={editFpmMax}
                onChange={(e) => setEditFpmMax(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-300">PHP Memory Limit (MB)</label>
              <input
                type="number"
                value={editFpmMem}
                onChange={(e) => setEditFpmMem(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-300">Keep Releases</label>
              <input
                type="number"
                value={editKeep}
                onChange={(e) => setEditKeep(Number(e.target.value))}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
              />
            </div>
          </div>

          <div className="flex flex-wrap gap-6 pt-2 text-xs text-slate-300">
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={editForceHTTPS}
                onChange={(e) => setEditForceHTTPS(e.target.checked)}
              />
              Pass HTTPS=on to PHP-FPM (Cloudflare Tunnel TLS)
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={editAutoDeploy}
                onChange={(e) => setEditAutoDeploy(e.target.checked)}
              />
              Enable Webhook Auto-Deploy
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={editNodeBuild}
                onChange={(e) => setEditNodeBuild(e.target.checked)}
              />
              Run npm ci/install && npm run build
            </label>
            <label className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={editMigrations}
                onChange={(e) => setEditMigrations(e.target.checked)}
              />
              Run php artisan migrate --force
            </label>
          </div>

          <div className="flex items-center justify-between border-t border-slate-800 pt-4">
            <button
              type="button"
              onClick={handleDeleteSite}
              className="inline-flex items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3.5 py-2 text-xs font-medium text-rose-300 hover:bg-rose-500/20"
            >
              <Trash2 className="h-3.5 w-3.5" /> Delete Site
            </button>
            <button
              type="submit"
              className="rounded-lg bg-rose-600 px-4 py-2 text-xs font-medium text-white hover:bg-rose-500"
            >
              Save Settings & Sync Caddy/FPM
            </button>
          </div>
        </form>
      )}
    </div>
  )
}
