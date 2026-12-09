import React, { useCallback, useEffect, useState } from 'react'
import {
  ArrowLeft,
  Bug,
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Eye,
  File as FileIcon,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  Image as ImageIcon,
  Key,
  Play,
  RefreshCw,
  Rocket,
  RotateCcw,
  Save,
  Search,
  Settings as SettingsIcon,
  Square,
  Terminal,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { TerminalLog } from '../components/TerminalLog'
import type { Route } from '../components/Layout'
import {
  apiFetch,
  formatBytes,
  wsURL,
  type ArtisanResult,
  type Deployment,
  type EnvRevision,
  type EnvState,
  type LogFileInfo,
  type LogQueryResponse,
  type NightwatchState,
  type PHPVersionInfo,
  type QueueWorker,
  type Site,
  type StorageEntry,
  type StorageListResult,
  type StoragePreview,
} from '../lib/api'

interface SiteDetailProps {
  siteId: number
  navigate: (r: Route) => void
}

type Tab = 'deploy' | 'env' | 'logs' | 'storage' | 'workers' | 'settings'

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
  const [shellEntries, setShellEntries] = useState<ArtisanResult[]>([])
  const [shellInput, setShellInput] = useState('')
  const [shellHistory, setShellHistory] = useState<string[]>([])
  const [historyIdx, setHistoryIdx] = useState(-1)
  const [artisanBusy, setArtisanBusy] = useState('')

  // Logs & Errors state
  const [logFiles, setLogFiles] = useState<LogFileInfo[]>([])
  const [selectedLogFile, setSelectedLogFile] = useState('laravel.log')
  const [logLevelFilter, setLogLevelFilter] = useState('ALL')
  const [logSearch, setLogSearch] = useState('')
  const [logData, setLogData] = useState<LogQueryResponse | null>(null)
  const [logLoading, setLogLoading] = useState(false)
  const [expandedTraces, setExpandedTraces] = useState<Record<number, boolean>>({})

  // Storage Viewer state
  const [storagePath, setStoragePath] = useState('app/public')
  const [storageData, setStorageData] = useState<StorageListResult | null>(null)
  const [storageLoading, setStorageLoading] = useState(false)
  const [storageUploading, setStorageUploading] = useState(false)
  const [previewEntry, setPreviewEntry] = useState<StorageEntry | null>(null)
  const [textPreview, setTextPreview] = useState<StoragePreview | null>(null)

  // Workers & Scheduler state
  const [workers, setWorkers] = useState<QueueWorker[]>([])
  const [wName, setWName] = useState('default')
  const [wQueue, setWQueue] = useState('default')
  const [wProcs, setWProcs] = useState(1)
  const [wMem, setWMem] = useState(128)
  const [workerLogText, setWorkerLogText] = useState('')
  const [schedLogText, setSchedLogText] = useState('')

  // Nightwatch Agent state
  const [nightwatch, setNightwatch] = useState<NightwatchState | null>(null)
  const [nwPort, setNwPort] = useState(2407)
  const [nwToken, setNwToken] = useState('')
  const [nwInjectEnv, setNwInjectEnv] = useState(true)
  const [nwBusy, setNwBusy] = useState(false)
  const [nwLogText, setNwLogText] = useState('')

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
    const [wRes, nwRes] = await Promise.all([
      apiFetch<{ workers: QueueWorker[] }>(`/api/sites/${siteId}/workers`),
      apiFetch<{ nightwatch: NightwatchState }>(`/api/sites/${siteId}/nightwatch`),
    ])
    setWorkers(wRes.workers)
    setNightwatch(nwRes.nightwatch)
    setNwPort(nwRes.nightwatch.port)
  }, [siteId])

  const loadLogEntries = useCallback(
    async (file: string, level: string, q: string) => {
      setLogLoading(true)
      try {
        const params = new URLSearchParams({ file, level, q, limit: '150' })
        const res = await apiFetch<{ log: LogQueryResponse }>(`/api/sites/${siteId}/logs/entries?${params}`)
        setLogData(res.log)
        setExpandedTraces({})
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : 'Failed to load logs')
      } finally {
        setLogLoading(false)
      }
    },
    [siteId]
  )

  const loadLogFilesAndEntries = useCallback(async () => {
    try {
      const res = await apiFetch<{ files: LogFileInfo[] }>(`/api/sites/${siteId}/logs`)
      setLogFiles(res.files)
      const target =
        res.files.some((f) => f.name === selectedLogFile)
          ? selectedLogFile
          : res.files[0]?.name || 'laravel.log'
      setSelectedLogFile(target)
      await loadLogEntries(target, logLevelFilter, logSearch)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Failed to list log files')
    }
  }, [siteId, selectedLogFile, logLevelFilter, logSearch, loadLogEntries])

  useEffect(() => {
    if (tab === 'logs') {
      void loadLogFilesAndEntries()
    }
  }, [tab, loadLogFilesAndEntries])

  const loadStorage = useCallback(
    async (relPath: string) => {
      setStorageLoading(true)
      setError('')
      try {
        const res = await apiFetch<{ storage: StorageListResult }>(
          `/api/sites/${siteId}/storage?path=${encodeURIComponent(relPath)}`
        )
        setStorageData(res.storage)
        setStoragePath(res.storage.path)
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : 'Failed to load storage')
      } finally {
        setStorageLoading(false)
      }
    },
    [siteId]
  )

  useEffect(() => {
    if (tab === 'storage') {
      void loadStorage(storagePath)
    }
  }, [tab, loadStorage, storagePath])

  const handleOpenPreview = async (entry: StorageEntry) => {
    setPreviewEntry(entry)
    setTextPreview(null)
    if (entry.preview_kind === 'text') {
      try {
        const res = await apiFetch<{ preview: StoragePreview }>(
          `/api/sites/${siteId}/storage/preview?path=${encodeURIComponent(entry.path)}`
        )
        setTextPreview(res.preview)
      } catch (e: unknown) {
        setError(e instanceof Error ? e.message : 'Preview failed')
      }
    }
  }

  const handleStorageUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setError('')
    setNotice('')
    setStorageUploading(true)
    try {
      const form = new FormData()
      form.append('path', storagePath)
      form.append('file', file)
      const res = await fetch(`/api/sites/${siteId}/storage/upload`, {
        method: 'POST',
        credentials: 'same-origin',
        body: form,
      })
      const data = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(data.error || `Upload failed (${res.status})`)
      setNotice(`Uploaded ${file.name} to storage/${storagePath || ''}`)
      await loadStorage(storagePath)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Upload failed')
    } finally {
      setStorageUploading(false)
    }
  }

  const handleStorageMkdir = async () => {
    const name = window.prompt('New folder name:')
    if (!name || !name.trim()) return
    setError('')
    try {
      await apiFetch(`/api/sites/${siteId}/storage/mkdir`, {
        method: 'POST',
        body: JSON.stringify({ path: storagePath, name: name.trim() }),
      })
      await loadStorage(storagePath)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Create folder failed')
    }
  }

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
      setShellEntries((prev) => [...prev, res.result])
      await loadSite()
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : 'Artisan command failed')
    } finally {
      setArtisanBusy('')
    }
  }

  const handleArtisanShell = async (e: React.FormEvent) => {
    e.preventDefault()
    const raw = shellInput.trim()
    if (!raw || artisanBusy) return
    setError('')
    setArtisanBusy('shell')
    setShellHistory((prev) => [raw, ...prev.filter((c) => c !== raw)].slice(0, 50))
    setHistoryIdx(-1)
    try {
      const res = await apiFetch<{ result: ArtisanResult }>(`/api/sites/${siteId}/artisan`, {
        method: 'POST',
        body: JSON.stringify({ command: raw }),
      })
      setShellEntries((prev) => [...prev, res.result])
      setShellInput('')
      await loadSite()
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : 'Artisan command failed'
      setShellEntries((prev) => [
        ...prev,
        {
          command: `php artisan ${raw.replace(/^(php\s+)?artisan\s+/i, '')}`,
          exit_code: 1,
          output: `ERROR: ${msg}`,
          duration_ms: 0,
        },
      ])
    } finally {
      setArtisanBusy('')
    }
  }

  const handleShellKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowUp') {
      if (shellHistory.length === 0) return
      e.preventDefault()
      const next = Math.min(historyIdx + 1, shellHistory.length - 1)
      setHistoryIdx(next)
      setShellInput(shellHistory[next])
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (historyIdx <= 0) {
        setHistoryIdx(-1)
        setShellInput('')
      } else {
        const next = historyIdx - 1
        setHistoryIdx(next)
        setShellInput(shellHistory[next])
      }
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
    return <div className="text-sm text-neutral-600">Loading site...</div>
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <button
            onClick={() => navigate({ name: 'dashboard' })}
            className="nb-btn bg-white p-2 text-black hover:bg-[#FFE135]"
          >
            <ArrowLeft className="h-4 w-4" />
          </button>
          <div>
            <div className="flex items-center gap-2">
              <h1 className="text-2xl font-extrabold tracking-tight text-black">{site.name}</h1>
              <span className="rounded border border-black bg-[#F6F2E9] px-2 py-0.5 text-black font-bold font-mono text-xs text-neutral-800">
                {site.domain}
              </span>
              <span className="rounded bg-indigo-500/15 px-2 py-0.5 font-mono text-xs text-indigo-300 ring-1 ring-indigo-500/30">
                PHP {site.php_version}
              </span>
            </div>
            <p className="text-xs text-neutral-600">
              Current release:{' '}
              <span className="font-mono text-black font-semibold">{site.current_release || 'none'}</span> · User:{' '}
              <span className="font-mono">lp-{site.slug}</span>
            </p>
          </div>
        </div>

        <button
          onClick={handleDeployNow}
          disabled={deploying}
          className="inline-flex items-center gap-2 rounded-lg nb-btn bg-[#FF6B6B] px-4 py-2 text-sm text-black hover:bg-[#ff5252] disabled:opacity-50"
        >
          <Rocket className="h-4 w-4" />
          {deploying ? 'Deploying...' : 'Deploy Now'}
        </button>
      </div>

      {error && (
        <div className="rounded-lg border-2 border-black bg-[#FF6B6B] px-4 py-2.5 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000]">
          {error}
        </div>
      )}
      {notice && (
        <div className="rounded-lg border-2 border-black bg-[#7BF1A8] px-4 py-2.5 text-xs font-bold text-black shadow-[3px_3px_0px_0px_#000]">
          {notice}
        </div>
      )}

      {/* Tabs */}
      <div className="flex gap-1 overflow-x-auto border-b-2 border-black">
        {[
          { id: 'deploy' as Tab, label: 'Deployments & Git', icon: <Rocket className="h-4 w-4" /> },
          { id: 'env' as Tab, label: '.env & Artisan', icon: <Terminal className="h-4 w-4" /> },
          { id: 'logs' as Tab, label: 'Logs & Errors', icon: <Bug className="h-4 w-4" /> },
          { id: 'storage' as Tab, label: 'Storage', icon: <FolderOpen className="h-4 w-4" /> },
          { id: 'workers' as Tab, label: 'Workers & Scheduler', icon: <Clock className="h-4 w-4" /> },
          { id: 'settings' as Tab, label: 'Settings', icon: <SettingsIcon className="h-4 w-4" /> },
        ].map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            className={`flex items-center gap-2 border-b-2 px-4 py-2.5 text-sm font-medium transition ${
              tab === t.id
                ? 'border-black bg-[#FFE135] text-black font-extrabold rounded-t-lg'
                : 'border-transparent text-neutral-600 hover:text-black'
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
            <div className="nb-card p-4 space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold uppercase tracking-wider text-neutral-600">
                  SSH Deploy Key (Ed25519)
                </span>
                <button
                  onClick={() => navigator.clipboard.writeText(site.deploy_key_pub)}
                  className="inline-flex items-center gap-1 text-xs text-blue-700 font-bold hover:text-blue-900"
                >
                  <Copy className="h-3.5 w-3.5" /> Copy
                </button>
              </div>
              <pre className="overflow-x-auto rounded-lg bg-[#111111] p-3 font-mono text-[11px] text-[#7BF1A8] border-2 border-black">
                {site.deploy_key_pub}
              </pre>
            </div>

            <div className="nb-card p-4 space-y-2">
              <span className="text-xs font-semibold uppercase tracking-wider text-neutral-600">
                Git Webhook Auto-Deploy
              </span>
              <div className="rounded-lg bg-[#111111] p-2.5 font-mono text-xs text-[#FFE135] border-2 border-black">
                POST {window.location.origin}
                {webhookURL}
              </div>
              <div className="flex items-center justify-between gap-2 text-xs text-neutral-600">
                <span className="truncate font-mono">Secret: {webhookSecret}</span>
                <button
                  onClick={() => navigator.clipboard.writeText(webhookSecret)}
                  className="shrink-0 text-blue-700 font-bold hover:text-blue-900"
                >
                  Copy
                </button>
              </div>
            </div>
          </div>

          <div className="overflow-hidden nb-card">
            <div className="border-b-2 border-black px-4 py-3 text-xs font-semibold uppercase tracking-wider text-neutral-600">
              Release History
            </div>
            <div className="divide-y-2 divide-black/15">
              {deployments.length === 0 ? (
                <div className="p-6 text-center text-xs text-neutral-500">No deployments yet.</div>
              ) : (
                deployments.map((d) => (
                  <div key={d.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-xs">
                    <div className="space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span className="font-mono font-extrabold text-black">{d.release_name}</span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] font-medium uppercase ${
                            d.status === 'success'
                              ? 'border-2 border-black bg-[#7BF1A8] text-black font-bold'
                              : d.status === 'running'
                              ? 'border-2 border-black bg-[#FFE135] text-black font-bold'
                              : 'border-2 border-black bg-[#FF6B6B] text-black font-bold'
                          }`}
                        >
                          {d.status}
                        </span>
                        <span className="rounded border border-black bg-[#F6F2E9] px-1.5 py-0.5 text-black font-bold text-[10px] text-neutral-600">
                          {d.trigger_type}
                        </span>
                        {site.current_release === d.release_name && (
                          <span className="rounded bg-sky-500/15 px-1.5 py-0.5 text-[10px] text-blue-800 font-bold">
                            CURRENT
                          </span>
                        )}
                      </div>
                      <div className="text-neutral-600">
                        {d.commit_message || d.error_message || 'Release'} ·{' '}
                        <span className="font-mono">{(d.duration_ms / 1000).toFixed(1)}s</span>
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <button
                        onClick={() => setActiveDeployID(d.id)}
                        className="nb-btn bg-white px-2.5 py-1 text-black hover:bg-[#FFE135] hover:text-black"
                      >
                        View Log
                      </button>
                      {d.status === 'success' &&
                        d.is_retained &&
                        site.current_release !== d.release_name && (
                          <button
                            onClick={() => handleRollback(d.id)}
                            className="inline-flex items-center gap-1 nb-btn bg-[#FFE135] px-2.5 py-1 text-black hover:bg-[#ffd60a]"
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
          <div className="nb-card p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="text-xs font-semibold uppercase tracking-wider text-neutral-600">
                Quick Artisan Actions
              </div>
              <div className="flex items-center gap-2 text-xs">
                <span>Maintenance:</span>
                <span className={site.maintenance_mode ? 'text-black font-bold font-medium' : 'text-emerald-800 font-bold'}>
                  {site.maintenance_mode ? 'DOWN (503)' : 'LIVE'}
                </span>
                {site.maintenance_mode && site.maintenance_secret && (
                  <span className="font-mono text-blue-800 font-bold">/{site.maintenance_secret}</span>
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
                  className="nb-btn bg-white px-3 py-1.5 text-black hover:bg-[#FFE135] font-mono text-xs text-black font-semibold hover:border-rose-500/50 hover:text-black disabled:opacity-50"
                >
                  {artisanBusy === btn.action ? 'Running...' : btn.label}
                </button>
              ))}
            </div>
            {/* Artisan-Only Web Shell */}
            <div className="overflow-hidden rounded-xl border-2 border-black bg-[#111111] shadow-[4px_4px_0px_0px_#000]">
              <div className="flex items-center justify-between border-b-2 border-black bg-[#FFE135] px-3.5 py-2">
                <div className="flex items-center gap-2">
                  <Terminal className="h-3.5 w-3.5 text-black stroke-[2.5]" />
                  <span className="text-xs font-extrabold uppercase tracking-wider text-black">
                    Artisan Web Shell (php{site.php_version} artisan only)
                  </span>
                </div>
                {shellEntries.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setShellEntries([])}
                    className="rounded border-2 border-black bg-white px-2 py-0.5 text-[11px] font-bold text-black hover:bg-[#FF6B6B]"
                  >
                    Clear
                  </button>
                )}
              </div>

              <div className="max-h-72 overflow-y-auto p-3.5 font-mono text-xs space-y-3">
                {shellEntries.length === 0 ? (
                  <div className="text-neutral-400">
                    Type any Laravel Artisan command below (e.g.{' '}
                    <span className="text-[#FFE135]">db:seed --class=DatabaseSeeder --force</span>,{' '}
                    <span className="text-[#FFE135]">migrate:status</span>,{' '}
                    <span className="text-[#FFE135]">route:list</span>,{' '}
                    <span className="text-[#FFE135]">about</span>). Use ↑/↓ for history.
                  </div>
                ) : (
                  shellEntries.map((entry, idx) => (
                    <div key={idx} className="space-y-1">
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[#FFE135] font-bold">
                        <span>$ {entry.command}</span>
                        <span
                          className={`rounded px-1.5 py-0.5 text-[10px] ${
                            entry.exit_code === 0
                              ? 'border border-black bg-[#7BF1A8] text-black font-bold'
                              : 'border border-black bg-[#FF6B6B] text-black font-bold'
                          }`}
                        >
                          exit {entry.exit_code} · {entry.duration_ms}ms
                        </span>
                      </div>
                      {entry.output && (
                        <pre className="whitespace-pre-wrap break-all text-neutral-100 leading-relaxed">
                          {entry.output}
                        </pre>
                      )}
                    </div>
                  ))
                )}
              </div>

              <form
                onSubmit={handleArtisanShell}
                className="flex items-center gap-2 border-t-2 border-black bg-[#1b1b1b] px-3 py-2"
              >
                <span className="shrink-0 font-mono text-xs text-[#7BF1A8] font-bold">
                  lp-{site.slug} $ php artisan
                </span>
                <input
                  type="text"
                  value={shellInput}
                  onChange={(e) => setShellInput(e.target.value)}
                  onKeyDown={handleShellKeyDown}
                  disabled={!!artisanBusy}
                  placeholder="db:seed --class=UserSeeder --force"
                  spellCheck={false}
                  autoComplete="off"
                  className="w-full bg-transparent font-mono text-xs text-white placeholder-neutral-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={!!artisanBusy || !shellInput.trim()}
                  className="shrink-0 nb-btn bg-[#FFE135] px-3 py-1 text-xs text-black hover:bg-[#7BF1A8] disabled:opacity-40"
                >
                  {artisanBusy === 'shell' ? 'Running...' : 'Run'}
                </button>
              </form>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
            <div className="lg:col-span-2 nb-card p-4 space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-neutral-600">
                  <Key className="h-3.5 w-3.5 text-emerald-700 font-bold" />
                  Encrypted .env Editor (AES-256-GCM · v{envState?.version ?? 0})
                </div>
                <button
                  onClick={handleSaveEnv}
                  className="inline-flex items-center gap-1.5 rounded-lg nb-btn bg-[#FF6B6B] px-3 py-1.5 text-xs text-black hover:bg-[#ff5252]"
                >
                  <Save className="h-3.5 w-3.5" /> Save & Sync to Disk
                </button>
              </div>
              <textarea
                rows={18}
                value={envContent}
                onChange={(e) => setEnvContent(e.target.value)}
                spellCheck={false}
                className="w-full rounded-lg border border-black bg-[#111111] p-3 font-mono text-xs leading-relaxed text-[#7BF1A8] border-2 border-black focus:border-rose-500 focus:outline-none"
              />
            </div>

            <div className="nb-card p-4 space-y-3">
              <div className="text-xs font-semibold uppercase tracking-wider text-neutral-600">
                .env Revision History
              </div>
              <div className="space-y-2 max-h-96 overflow-y-auto">
                {revisions.map((rev) => (
                  <div
                    key={rev.id}
                    className="flex items-center justify-between rounded-lg border-2 border-black bg-[#F6F2E9] px-3 py-2 text-xs"
                  >
                    <div>
                      <div className="font-mono text-black font-semibold">v{rev.version}</div>
                      <div className="text-[11px] text-neutral-500">
                        {new Date(rev.created_at).toLocaleString()}
                      </div>
                    </div>
                    <button
                      onClick={async () => {
                        await apiFetch(`/api/sites/${siteId}/env/restore/${rev.id}`, { method: 'POST' })
                        await loadEnv()
                      }}
                      className="text-blue-700 font-bold hover:text-blue-900"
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

      {/* TAB 2.5: LOGS & ERRORS */}
      {tab === 'logs' && (
        <div className="space-y-4">
          <div className="nb-card p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2">
                <select
                  value={selectedLogFile}
                  onChange={(e) => {
                    const next = e.target.value
                    setSelectedLogFile(next)
                    void loadLogEntries(next, logLevelFilter, logSearch)
                  }}
                  className="nb-input px-3 py-1.5 font-mono text-xs font-medium"
                >
                  {logFiles.length === 0 ? (
                    <option value="laravel.log">laravel.log</option>
                  ) : (
                    logFiles.map((f) => (
                      <option key={f.name} value={f.name}>
                        {f.name} ({formatBytes(f.size_bytes)})
                      </option>
                    ))
                  )}
                </select>

                <div className="relative">
                  <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-neutral-500" />
                  <input
                    value={logSearch}
                    onChange={(e) => setLogSearch(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        void loadLogEntries(selectedLogFile, logLevelFilter, logSearch)
                      }
                    }}
                    placeholder="Filter message, file, trace..."
                    className="w-56 nb-input pl-8 pr-3 py-1.5 text-xs font-medium placeholder-slate-500"
                  />
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <button
                  onClick={() => void loadLogEntries(selectedLogFile, logLevelFilter, logSearch)}
                  disabled={logLoading}
                  className="inline-flex items-center gap-1.5 nb-btn bg-white px-3 py-1.5 text-black hover:bg-[#FFE135] text-xs text-black font-semibold hover:text-black disabled:opacity-50"
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${logLoading ? 'animate-spin' : ''}`} />
                  Refresh
                </button>
                <a
                  href={`/api/sites/${siteId}/logs/download?file=${encodeURIComponent(selectedLogFile)}`}
                  className="inline-flex items-center gap-1.5 nb-btn bg-white px-3 py-1.5 text-black hover:bg-[#FFE135] text-xs text-blue-800 font-bold hover:text-blue-900"
                >
                  <Download className="h-3.5 w-3.5" />
                  Download
                </a>
                <button
                  onClick={async () => {
                    if (!window.confirm(`Clear all contents of ${selectedLogFile}?`)) return
                    await apiFetch(`/api/sites/${siteId}/logs/clear`, {
                      method: 'POST',
                      body: JSON.stringify({ file: selectedLogFile }),
                    })
                    setNotice(`Cleared ${selectedLogFile}`)
                    await loadLogFilesAndEntries()
                  }}
                  className="inline-flex items-center gap-1.5 nb-btn bg-[#FF6B6B] px-3 py-1.5 text-xs text-black hover:bg-[#ff5252]"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  Clear
                </button>
              </div>
            </div>

            {/* Level Filter Pills */}
            <div className="flex flex-wrap items-center gap-2 text-xs">
              {[
                {
                  id: 'ALL',
                  label: 'All',
                  count: Object.values(logData?.level_counts || {}).reduce((a, b) => a + b, 0),
                },
                {
                  id: 'ERRORS',
                  label: 'Errors & Critical',
                  count:
                    (logData?.level_counts?.ERROR || 0) +
                    (logData?.level_counts?.CRITICAL || 0) +
                    (logData?.level_counts?.ALERT || 0) +
                    (logData?.level_counts?.EMERGENCY || 0),
                },
                { id: 'WARNING', label: 'Warning', count: logData?.level_counts?.WARNING || 0 },
                { id: 'INFO', label: 'Info', count: logData?.level_counts?.INFO || 0 },
                { id: 'DEBUG', label: 'Debug', count: logData?.level_counts?.DEBUG || 0 },
              ].map((pill) => (
                <button
                  key={pill.id}
                  onClick={() => {
                    setLogLevelFilter(pill.id)
                    void loadLogEntries(selectedLogFile, pill.id, logSearch)
                  }}
                  className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 font-medium transition ${
                    logLevelFilter === pill.id
                      ? 'border-2 border-black bg-[#FF6B6B] text-black font-bold'
                      : 'border-2 border-black bg-white text-black font-bold hover:bg-[#FFE135] hover:text-black'
                  }`}
                >
                  <span>{pill.label}</span>
                  <span className="font-mono text-[10px] opacity-80">{pill.count}</span>
                </button>
              ))}
              {logData?.truncated && (
                <span className="ml-auto text-[11px] text-black font-bold">
                  Showing newest entries from last 2 MB of {formatBytes(logData.size_bytes)}
                </span>
              )}
            </div>
          </div>

          {/* Parsed Entries List */}
          <div className="space-y-2">
            {logLoading && !logData ? (
              <div className="nb-card p-8 text-center text-xs text-neutral-600">
                Parsing {selectedLogFile}...
              </div>
            ) : !logData || logData.entries.length === 0 ? (
              <div className="nb-card p-8 text-center text-xs text-neutral-500">
                No matching log entries in {selectedLogFile}.
              </div>
            ) : (
              logData.entries.map((entry, idx) => {
                const isErr = ['ERROR', 'CRITICAL', 'ALERT', 'EMERGENCY'].includes(entry.level)
                const isWarn = entry.level === 'WARNING'
                const expanded = !!expandedTraces[idx]
                return (
                  <div
                    key={idx}
                    className={`rounded-xl border-2 border-black bg-white shadow-[3px_3px_0px_0px_#000] overflow-hidden ${
                      isErr
                        ? 'border-black'
                        : isWarn
                        ? 'border-black'
                        : 'border-black'
                    }`}
                  >
                    <button
                      type="button"
                      onClick={() =>
                        entry.stack_trace &&
                        setExpandedTraces((prev) => ({ ...prev, [idx]: !prev[idx] }))
                      }
                      className="flex w-full items-start justify-between gap-3 p-3.5 text-left hover:bg-[#FFE135]/40"
                    >
                      <div className="min-w-0 flex-1 space-y-1.5">
                        <div className="flex flex-wrap items-center gap-2 text-[11px]">
                          <span
                            className={`rounded px-1.5 py-0.5 font-mono font-semibold ${
                              isErr
                                ? 'border-2 border-black bg-[#FF6B6B] text-black font-bold'
                                : isWarn
                                ? 'bg-amber-500/20 text-black font-bold'
                                : 'border-2 border-black bg-[#7DD3FC] text-black font-bold'
                            }`}
                          >
                            {entry.level}
                          </span>
                          {entry.timestamp && (
                            <span className="font-mono text-neutral-600">{entry.timestamp}</span>
                          )}
                          {entry.file && (
                            <span className="rounded border-2 border-black bg-[#FFE135] px-2 py-0.5 font-mono text-black font-bold">
                              {entry.file}
                              {entry.line ? `:${entry.line}` : ''}
                            </span>
                          )}
                        </div>
                        <div className="font-mono text-xs text-black font-semibold break-words">
                          {entry.message}
                        </div>
                      </div>
                      {entry.stack_trace && (
                        <span className="shrink-0 pt-0.5 text-neutral-600">
                          {expanded ? (
                            <ChevronDown className="h-4 w-4" />
                          ) : (
                            <ChevronRight className="h-4 w-4" />
                          )}
                        </span>
                      )}
                    </button>
                    {expanded && entry.stack_trace && (
                      <pre className="max-h-80 overflow-auto border-t-2 border-black bg-[#111111] p-3.5 font-mono text-[11px] leading-relaxed text-neutral-100 whitespace-pre-wrap break-all">
                        {entry.stack_trace}
                      </pre>
                    )}
                  </div>
                )
              })
            )}
          </div>
        </div>
      )}

      {/* TAB 2.75: STORAGE VIEWER */}
      {tab === 'storage' && (
        <div className="space-y-4">
          <div className="nb-card p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              {/* Breadcrumbs */}
              <div className="flex flex-wrap items-center gap-1 font-mono text-xs">
                <button
                  onClick={() => void loadStorage('')}
                  className="rounded border-2 border-black bg-[#FFE135] px-2 py-0.5 font-bold text-black hover:bg-[#7BF1A8]"
                >
                  storage
                </button>
                {storagePath
                  .split('/')
                  .filter(Boolean)
                  .map((seg, i, arr) => {
                    const target = arr.slice(0, i + 1).join('/')
                    return (
                      <React.Fragment key={target}>
                        <span className="text-neutral-500 font-bold">/</span>
                        <button
                          onClick={() => void loadStorage(target)}
                          className="rounded border-2 border-black bg-white px-2 py-0.5 font-bold text-black hover:bg-[#FFE135]"
                        >
                          {seg}
                        </button>
                      </React.Fragment>
                    )
                  })}
              </div>

              {/* Actions */}
              <div className="flex flex-wrap items-center gap-2">
                <button
                  onClick={() => void loadStorage(storagePath)}
                  disabled={storageLoading}
                  className="nb-btn inline-flex items-center gap-1.5 bg-white px-3 py-1.5 text-xs text-black hover:bg-[#FFE135]"
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${storageLoading ? 'animate-spin' : ''}`} />
                  Refresh
                </button>
                <button
                  onClick={handleStorageMkdir}
                  className="nb-btn inline-flex items-center gap-1.5 bg-[#7DD3FC] px-3 py-1.5 text-xs text-black hover:bg-[#38bdf8]"
                >
                  <FolderPlus className="h-3.5 w-3.5" />
                  New Folder
                </button>
                <label className="nb-btn inline-flex items-center gap-1.5 bg-[#7BF1A8] px-3 py-1.5 text-xs text-black hover:bg-[#5ee893] cursor-pointer">
                  <Upload className="h-3.5 w-3.5" />
                  {storageUploading ? 'Uploading...' : 'Upload File'}
                  <input
                    type="file"
                    onChange={handleStorageUpload}
                    disabled={storageUploading}
                    className="hidden"
                  />
                </label>
              </div>
            </div>

            {/* Quick shortcuts */}
            <div className="flex flex-wrap items-center gap-2 text-[11px]">
              <span className="font-bold uppercase tracking-wider text-neutral-500">Quick Jump:</span>
              {[
                { label: 'app/public (Uploads)', path: 'app/public' },
                { label: 'app (Private)', path: 'app' },
                { label: 'logs', path: 'logs' },
                { label: 'storage root', path: '' },
              ].map((s) => (
                <button
                  key={s.label}
                  onClick={() => void loadStorage(s.path)}
                  className={`rounded-md border-2 border-black px-2 py-0.5 font-mono font-bold ${
                    storagePath === s.path
                      ? 'bg-[#C4B5FD] text-black'
                      : 'bg-[#F6F2E9] text-black hover:bg-[#FFE135]'
                  }`}
                >
                  {s.label}
                </button>
              ))}
            </div>
          </div>

          {/* Preview Panel */}
          {previewEntry && (
            <div className="nb-card overflow-hidden">
              <div className="flex items-center justify-between border-b-2 border-black bg-[#FFE135] px-4 py-2">
                <div className="font-mono text-xs font-extrabold text-black">
                  Preview: storage/{previewEntry.path} ({formatBytes(previewEntry.size_bytes)})
                </div>
                <div className="flex items-center gap-2">
                  <a
                    href={`/api/sites/${siteId}/storage/file?path=${encodeURIComponent(previewEntry.path)}`}
                    className="nb-btn inline-flex items-center gap-1 bg-white px-2.5 py-1 text-[11px] text-black"
                  >
                    <Download className="h-3 w-3" /> Download
                  </a>
                  <button
                    onClick={() => {
                      setPreviewEntry(null)
                      setTextPreview(null)
                    }}
                    className="nb-btn bg-white p-1 text-black hover:bg-[#FF6B6B]"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
              <div className="p-4 bg-[#FAF7F0]">
                {previewEntry.preview_kind === 'image' ? (
                  <div className="flex justify-center">
                    <img
                      src={`/api/sites/${siteId}/storage/file?path=${encodeURIComponent(previewEntry.path)}&inline=1`}
                      alt={previewEntry.name}
                      className="max-h-96 rounded-lg border-2 border-black bg-white shadow-[4px_4px_0px_0px_#000]"
                    />
                  </div>
                ) : previewEntry.preview_kind === 'pdf' ? (
                  <div className="text-center py-6 space-y-3">
                    <div className="text-xs font-bold text-black">PDF Document: {previewEntry.name}</div>
                    <a
                      href={`/api/sites/${siteId}/storage/file?path=${encodeURIComponent(previewEntry.path)}&inline=1`}
                      target="_blank"
                      rel="noreferrer"
                      className="nb-btn inline-flex items-center gap-1.5 bg-[#7DD3FC] px-4 py-2 text-xs text-black"
                    >
                      <Eye className="h-3.5 w-3.5" /> Open PDF in New Tab
                    </a>
                  </div>
                ) : textPreview ? (
                  <div className="space-y-2">
                    {textPreview.truncated && (
                      <div className="text-xs font-bold text-amber-800">
                        Preview truncated at 512 KB. Download file to view full contents.
                      </div>
                    )}
                    <pre className="max-h-96 overflow-auto rounded-lg border-2 border-black bg-[#111111] p-3.5 font-mono text-xs text-neutral-100 whitespace-pre-wrap break-all">
                      {textPreview.content}
                    </pre>
                  </div>
                ) : (
                  <div className="py-6 text-center text-xs text-neutral-600">Loading preview...</div>
                )}
              </div>
            </div>
          )}

          {/* File Browser Table */}
          <div className="nb-card overflow-hidden">
            <div className="border-b-2 border-black bg-[#FFE135] px-4 py-2.5 text-xs font-extrabold uppercase tracking-wider text-black">
              shared/storage/{storagePath} ({storageData?.item_count ?? 0} items)
            </div>
            <div className="divide-y-2 divide-black/15">
              {storageLoading && !storageData ? (
                <div className="p-8 text-center text-xs text-neutral-600">Loading files...</div>
              ) : !storageData || storageData.entries.length === 0 ? (
                <div className="p-8 text-center text-xs text-neutral-500">This folder is empty.</div>
              ) : (
                storageData.entries.map((entry) => (
                  <div
                    key={entry.path}
                    className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5 text-xs hover:bg-[#FFE135]/25"
                  >
                    <button
                      type="button"
                      onClick={() => {
                        if (entry.is_dir) {
                          void loadStorage(entry.path)
                        } else if (entry.preview_kind) {
                          void handleOpenPreview(entry)
                        }
                      }}
                      className="flex min-w-0 flex-1 items-center gap-2.5 text-left"
                    >
                      {entry.is_dir ? (
                        <Folder className="h-4 w-4 shrink-0 text-amber-600 fill-[#FFE135]" />
                      ) : entry.preview_kind === 'image' ? (
                        <ImageIcon className="h-4 w-4 shrink-0 text-indigo-700" />
                      ) : entry.preview_kind === 'text' ? (
                        <FileText className="h-4 w-4 shrink-0 text-emerald-700" />
                      ) : (
                        <FileIcon className="h-4 w-4 shrink-0 text-neutral-600" />
                      )}
                      <span className="truncate font-mono font-bold text-black">{entry.name}</span>
                    </button>

                    <div className="flex items-center gap-3">
                      <span className="font-mono text-[11px] text-neutral-600">
                        {entry.is_dir ? 'DIR' : formatBytes(entry.size_bytes)}
                      </span>
                      <span className="hidden sm:inline font-mono text-[11px] text-neutral-500">
                        {new Date(entry.modified_at).toLocaleString()}
                      </span>
                      <div className="flex items-center gap-1.5">
                        {!entry.is_dir && entry.preview_kind && (
                          <button
                            onClick={() => void handleOpenPreview(entry)}
                            className="nb-btn inline-flex items-center gap-1 bg-[#C4B5FD] px-2 py-1 text-[11px] text-black"
                          >
                            <Eye className="h-3 w-3" /> View
                          </button>
                        )}
                        {!entry.is_dir && (
                          <a
                            href={`/api/sites/${siteId}/storage/file?path=${encodeURIComponent(entry.path)}`}
                            className="nb-btn inline-flex items-center gap-1 bg-white px-2 py-1 text-[11px] text-black hover:bg-[#7DD3FC]"
                          >
                            <Download className="h-3 w-3" />
                          </a>
                        )}
                        <button
                          onClick={async () => {
                            if (!window.confirm(`Delete "${entry.path}" from storage?`)) return
                            setError('')
                            try {
                              await apiFetch(
                                `/api/sites/${siteId}/storage?path=${encodeURIComponent(entry.path)}`,
                                { method: 'DELETE' }
                              )
                              if (previewEntry?.path === entry.path) setPreviewEntry(null)
                              await loadStorage(storagePath)
                            } catch (err: unknown) {
                              setError(err instanceof Error ? err.message : 'Delete failed')
                            }
                          }}
                          className="nb-btn bg-white p-1 text-black hover:bg-[#FF6B6B]"
                          title="Delete"
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </div>
                    </div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {/* TAB 3: WORKERS & SCHEDULER */}
      {tab === 'workers' && (
        <div className="space-y-6">
          {/* Scheduler Card */}
          <div className="nb-card p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h3 className="text-sm font-extrabold text-black">Laravel Cron Scheduler</h3>
                <p className="font-mono text-xs text-neutral-600">
                  * * * * * lp-{site.slug} php artisan schedule:run
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  onClick={async () => {
                    const r = await apiFetch<{ log: string }>(`/api/sites/${siteId}/scheduler/log`)
                    setSchedLogText(r.log || '(empty scheduler.log)')
                  }}
                  className="rounded-lg border border-black px-3 py-1.5 text-xs text-neutral-800 hover:text-black"
                >
                  Tail Log
                </button>
                <button
                  onClick={handleToggleScheduler}
                  className={`rounded-lg px-3.5 py-1.5 text-xs font-medium ${
                    site.scheduler_enabled
                      ? 'bg-emerald-600 text-white hover:bg-emerald-500'
                      : 'bg-slate-800 text-neutral-800 hover:bg-slate-700'
                  }`}
                >
                  {site.scheduler_enabled ? 'Enabled (Click to Disable)' : 'Disabled (Click to Enable)'}
                </button>
              </div>
            </div>
            {schedLogText && (
              <pre className="max-h-48 overflow-y-auto rounded-lg bg-[#111111] p-3 font-mono text-xs text-neutral-100">
                {schedLogText}
              </pre>
            )}
          </div>

          {/* Laravel Nightwatch Agent (Supervisor) */}
          <div className="nb-card overflow-hidden">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b-2 border-black bg-[#C4B5FD] px-4 py-2.5">
              <div className="flex items-center gap-2">
                <h3 className="text-sm font-extrabold text-black">Laravel Nightwatch Agent (Supervisor)</h3>
                <span
                  className={`rounded border-2 border-black px-2 py-0.5 font-mono text-[10px] font-bold uppercase text-black ${
                    nightwatch?.runtime_status === 'RUNNING'
                      ? 'bg-[#7BF1A8]'
                      : nightwatch?.enabled
                      ? 'bg-[#FFE135]'
                      : 'bg-white'
                  }`}
                >
                  {nightwatch?.runtime_status || 'DISABLED'}
                </span>
              </div>
              {nightwatch?.enabled && (
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={nwBusy}
                    onClick={async () => {
                      await apiFetch(`/api/sites/${siteId}/nightwatch/start`, { method: 'POST' })
                      await loadWorkers()
                    }}
                    className="nb-btn bg-[#7BF1A8] p-1.5 text-black"
                    title="Start Nightwatch Agent"
                  >
                    <Play className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={nwBusy}
                    onClick={async () => {
                      await apiFetch(`/api/sites/${siteId}/nightwatch/restart`, { method: 'POST' })
                      await loadWorkers()
                    }}
                    className="nb-btn bg-[#7DD3FC] p-1.5 text-black"
                    title="Restart Nightwatch Agent"
                  >
                    <RefreshCw className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={nwBusy}
                    onClick={async () => {
                      await apiFetch(`/api/sites/${siteId}/nightwatch/stop`, { method: 'POST' })
                      await loadWorkers()
                    }}
                    className="nb-btn bg-[#FFE135] p-1.5 text-black"
                    title="Stop Nightwatch Agent"
                  >
                    <Square className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const r = await apiFetch<{ log: string }>(`/api/sites/${siteId}/nightwatch/log`)
                      setNwLogText(r.log || '(empty nightwatch.log)')
                    }}
                    className="nb-btn bg-white px-2.5 py-1 text-xs text-black"
                  >
                    Tail Log
                  </button>
                </div>
              )}
            </div>

            <form
              onSubmit={async (e) => {
                e.preventDefault()
                setError('')
                setNotice('')
                setNwBusy(true)
                try {
                  await apiFetch(`/api/sites/${siteId}/nightwatch`, {
                    method: 'POST',
                    body: JSON.stringify({
                      enabled: true,
                      port: nwPort,
                      token: nwToken,
                      inject_env: nwInjectEnv,
                    }),
                  })
                  setNwToken('')
                  setNotice(`Nightwatch agent configured on 127.0.0.1:${nwPort} under Supervisor`)
                  await Promise.all([loadWorkers(), loadEnv(), loadSite()])
                } catch (err: unknown) {
                  setError(err instanceof Error ? err.message : 'Failed to configure Nightwatch agent')
                } finally {
                  setNwBusy(false)
                }
              }}
              className="p-4 space-y-3"
            >
              <p className="text-xs text-neutral-600">
                Runs <code className="font-mono font-bold text-black">php{site.php_version} artisan nightwatch:agent</code>{' '}
                under Supervisor with a dedicated loopback port (<code className="font-mono font-bold text-black">127.0.0.1:{nwPort}</code>) and auto-restarts on deploy.
              </p>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-4">
                <div className="sm:col-span-2">
                  <label className="block text-[11px] font-extrabold uppercase tracking-wider text-black">
                    NIGHTWATCH_TOKEN {nightwatch?.has_token && <span className="text-emerald-700">(configured in .env)</span>}
                  </label>
                  <input
                    type="password"
                    value={nwToken}
                    onChange={(e) => setNwToken(e.target.value)}
                    placeholder={nightwatch?.has_token ? 'Leave blank to keep existing token' : 'Paste token from nightwatch.laravel.com'}
                    className="nb-input mt-1 w-full px-3 py-2 font-mono text-xs"
                  />
                </div>
                <div>
                  <label className="block text-[11px] font-extrabold uppercase tracking-wider text-black">
                    Agent Port (unique/site)
                  </label>
                  <input
                    type="number"
                    min={1024}
                    max={65535}
                    required
                    value={nwPort}
                    onChange={(e) => setNwPort(Number(e.target.value))}
                    className="nb-input mt-1 w-full px-3 py-2 font-mono text-xs"
                  />
                </div>
                <div className="flex items-end gap-2">
                  <button
                    type="submit"
                    disabled={nwBusy}
                    className="nb-btn flex-1 bg-[#7BF1A8] px-3 py-2 text-xs text-black hover:bg-[#5ee893] disabled:opacity-50"
                  >
                    {nwBusy ? 'Saving...' : nightwatch?.enabled ? 'Update Agent' : 'Enable & Start'}
                  </button>
                  {nightwatch?.enabled && (
                    <button
                      type="button"
                      disabled={nwBusy}
                      onClick={async () => {
                        if (!window.confirm('Disable and remove Nightwatch Supervisor agent for this site?')) return
                        setNwBusy(true)
                        try {
                          await apiFetch(`/api/sites/${siteId}/nightwatch`, {
                            method: 'POST',
                            body: JSON.stringify({ enabled: false, port: nwPort }),
                          })
                          setNotice('Nightwatch agent disabled')
                          await Promise.all([loadWorkers(), loadSite()])
                        } finally {
                          setNwBusy(false)
                        }
                      }}
                      className="nb-btn bg-[#FF6B6B] px-3 py-2 text-xs text-black"
                    >
                      Disable
                    </button>
                  )}
                </div>
              </div>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-neutral-800">
                <input
                  type="checkbox"
                  checked={nwInjectEnv}
                  onChange={(e) => setNwInjectEnv(e.target.checked)}
                />
                Auto-inject <code className="font-mono font-bold">NIGHTWATCH_INGEST_URI=127.0.0.1:{nwPort}</code> (and token) into <code className="font-mono">.env</code>
              </label>

              {nwLogText && (
                <pre className="max-h-48 overflow-y-auto rounded-lg border-2 border-black bg-[#111111] p-3 font-mono text-xs text-neutral-100">
                  {nwLogText}
                </pre>
              )}
            </form>
          </div>

          {/* Add Worker Form */}
          <form
            onSubmit={handleCreateWorker}
            className="nb-card p-4 space-y-3"
          >
            <div className="text-xs font-semibold uppercase tracking-wider text-neutral-600">
              Add Supervisor Queue Worker
            </div>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-5">
              <input
                required
                value={wName}
                onChange={(e) => setWName(e.target.value)}
                placeholder="name (default)"
                className="nb-input px-3 py-2 text-xs font-medium"
              />
              <input
                required
                value={wQueue}
                onChange={(e) => setWQueue(e.target.value)}
                placeholder="queue (default,emails)"
                className="nb-input px-3 py-2 text-xs font-medium"
              />
              <input
                type="number"
                min={1}
                max={8}
                value={wProcs}
                onChange={(e) => setWProcs(Number(e.target.value))}
                placeholder="procs"
                className="nb-input px-3 py-2 text-xs font-medium"
              />
              <input
                type="number"
                min={32}
                max={1024}
                value={wMem}
                onChange={(e) => setWMem(Number(e.target.value))}
                placeholder="memory MB"
                className="nb-input px-3 py-2 text-xs font-medium"
              />
              <button
                type="submit"
                className="rounded-lg nb-btn bg-[#FF6B6B] px-3 py-2 text-xs text-black hover:bg-[#ff5252]"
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
                className="flex flex-wrap items-center justify-between gap-3 nb-card p-4 text-xs"
              >
                <div>
                  <div className="flex items-center gap-2">
                    <span className="font-mono font-extrabold text-black">{w.name}</span>
                    <span className="rounded border border-black bg-[#F6F2E9] px-1.5 py-0.5 text-black font-bold text-[11px] text-neutral-800">
                      {w.runtime_status || 'UNKNOWN'}
                    </span>
                  </div>
                  <div className="mt-1 text-neutral-600">
                    connection={w.connection} · queue={w.queue} · procs={w.numprocs} · mem={w.memory_limit_mb}MB
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    onClick={() => handleWorkerAction(w.id, 'start')}
                    className="nb-btn bg-white p-1.5 text-black text-emerald-700 font-bold"
                    title="Start"
                  >
                    <Play className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() => handleWorkerAction(w.id, 'restart')}
                    className="nb-btn bg-white p-1.5 text-black text-blue-700 font-bold"
                    title="Restart"
                  >
                    <RefreshCw className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={() => handleWorkerAction(w.id, 'stop')}
                    className="nb-btn bg-white p-1.5 text-black text-amber-700 font-bold"
                    title="Stop"
                  >
                    <Square className="h-3.5 w-3.5" />
                  </button>
                  <button
                    onClick={async () => {
                      const r = await apiFetch<{ log: string }>(`/api/sites/${siteId}/workers/${w.id}/log`)
                      setWorkerLogText(r.log || `(empty worker-${w.name}.log)`)
                    }}
                    className="nb-btn bg-white px-2 py-1 text-black text-neutral-800"
                  >
                    Log
                  </button>
                  <button
                    onClick={async () => {
                      await apiFetch(`/api/sites/${siteId}/workers/${w.id}`, { method: 'DELETE' })
                      await loadWorkers()
                    }}
                    className="nb-btn bg-white p-1.5 text-black text-rose-700 font-bold"
                    title="Delete"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
            {workerLogText && (
              <pre className="max-h-60 overflow-y-auto rounded-xl border border-black bg-[#111111] p-4 font-mono text-xs text-neutral-100 border-2 border-black">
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
          className="nb-card p-6 space-y-4"
        >
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label className="block text-xs font-medium text-neutral-800">Domain</label>
              <input
                value={editDomain}
                onChange={(e) => setEditDomain(e.target.value)}
                className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-neutral-800">Branch</label>
              <input
                value={editBranch}
                onChange={(e) => setEditBranch(e.target.value)}
                className="mt-1 w-full nb-input px-3 py-2 font-mono text-sm font-medium"
              />
            </div>
            <div className="sm:col-span-2">
              <label className="block text-xs font-medium text-neutral-800">Git Repo URL</label>
              <input
                value={editRepo}
                onChange={(e) => setEditRepo(e.target.value)}
                className="mt-1 w-full nb-input px-3 py-2 font-mono text-xs font-medium"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-neutral-800">PHP Runtime Version</label>
              <select
                value={editPHPVersion}
                onChange={(e) => setEditPHPVersion(e.target.value)}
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
              <label className="block text-xs font-medium text-neutral-800">PHP-FPM Max Children</label>
              <input
                type="number"
                value={editFpmMax}
                onChange={(e) => setEditFpmMax(Number(e.target.value))}
                className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-neutral-800">PHP Memory Limit (MB)</label>
              <input
                type="number"
                value={editFpmMem}
                onChange={(e) => setEditFpmMem(Number(e.target.value))}
                className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-neutral-800">Keep Releases</label>
              <input
                type="number"
                value={editKeep}
                onChange={(e) => setEditKeep(Number(e.target.value))}
                className="mt-1 w-full nb-input px-3 py-2 text-sm font-medium"
              />
            </div>
          </div>

          <div className="flex flex-wrap gap-6 pt-2 text-xs text-neutral-800">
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

          <div className="flex items-center justify-between border-t-2 border-black pt-4">
            <button
              type="button"
              onClick={handleDeleteSite}
              className="inline-flex items-center gap-1.5 nb-btn bg-[#FF6B6B] px-3.5 py-2 text-xs text-black hover:bg-[#ff5252]"
            >
              <Trash2 className="h-3.5 w-3.5" /> Delete Site
            </button>
            <button
              type="submit"
              className="rounded-lg nb-btn bg-[#FF6B6B] px-4 py-2 text-xs text-black hover:bg-[#ff5252]"
            >
              Save Settings & Sync Caddy/FPM
            </button>
          </div>
        </form>
      )}
    </div>
  )
}
