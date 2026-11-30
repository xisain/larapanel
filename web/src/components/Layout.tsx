import React from 'react'
import { Database, Flame, LayoutDashboard, LogOut, Settings, ShieldCheck } from 'lucide-react'
import type { User } from '../lib/api'

export type Route =
  | { name: 'dashboard' }
  | { name: 'site'; id: number }
  | { name: 'databases' }
  | { name: 'settings' }

interface LayoutProps {
  user: User
  cfAccessEnabled: boolean
  route: Route
  navigate: (r: Route) => void
  onLogout: () => void
  children: React.ReactNode
}

export const Layout: React.FC<LayoutProps> = ({
  user,
  cfAccessEnabled,
  route,
  navigate,
  onLogout,
  children,
}) => {
  const navItems: { label: string; active: boolean; icon: React.ReactNode; onClick: () => void }[] = [
    {
      label: 'Overview & Sites',
      active: route.name === 'dashboard' || route.name === 'site',
      icon: <LayoutDashboard className="h-4 w-4" />,
      onClick: () => navigate({ name: 'dashboard' }),
    },
    {
      label: 'PostgreSQL & Redis',
      active: route.name === 'databases',
      icon: <Database className="h-4 w-4" />,
      onClick: () => navigate({ name: 'databases' }),
    },
    {
      label: 'Settings & Audit',
      active: route.name === 'settings',
      icon: <Settings className="h-4 w-4" />,
      onClick: () => navigate({ name: 'settings' }),
    },
  ]

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex flex-col">
      <header className="sticky top-0 z-30 border-b border-slate-800/80 bg-slate-950/90 backdrop-blur">
        <div className="mx-auto flex max-w-7xl items-center justify-between px-4 py-3 sm:px-6">
          <div className="flex items-center gap-6">
            <button
              onClick={() => navigate({ name: 'dashboard' })}
              className="flex items-center gap-2.5 text-left"
            >
              <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-rose-500/15 text-rose-400 ring-1 ring-rose-500/30">
                <Flame className="h-4 w-4" />
              </div>
              <div>
                <div className="text-sm font-semibold tracking-tight text-white">LaraPanel</div>
                <div className="text-[11px] text-slate-400">Tunnel-Only Laravel Control Plane</div>
              </div>
            </button>

            <nav className="hidden md:flex items-center gap-1">
              {navItems.map((item) => (
                <button
                  key={item.label}
                  onClick={item.onClick}
                  className={`flex items-center gap-2 rounded-lg px-3 py-1.5 text-sm font-medium transition ${
                    item.active
                      ? 'bg-slate-800 text-white'
                      : 'text-slate-400 hover:bg-slate-900 hover:text-slate-200'
                  }`}
                >
                  {item.icon}
                  {item.label}
                </button>
              ))}
            </nav>
          </div>

          <div className="flex items-center gap-3">
            {cfAccessEnabled && (
              <span className="hidden sm:inline-flex items-center gap-1.5 rounded-full bg-emerald-500/10 px-2.5 py-1 text-xs font-medium text-emerald-300 ring-1 ring-emerald-500/20">
                <ShieldCheck className="h-3.5 w-3.5" />
                CF Access
              </span>
            )}
            <span className="hidden sm:inline text-xs text-slate-400">{user.email}</span>
            <button
              onClick={onLogout}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-800 bg-slate-900 px-2.5 py-1.5 text-xs font-medium text-slate-300 hover:border-slate-700 hover:text-white"
            >
              <LogOut className="h-3.5 w-3.5" />
              Sign out
            </button>
          </div>
        </div>
        <div className="flex md:hidden border-t border-slate-800/80 px-3 py-2 gap-1 overflow-x-auto">
          {navItems.map((item) => (
            <button
              key={item.label}
              onClick={item.onClick}
              className={`flex items-center gap-1.5 whitespace-nowrap rounded-md px-2.5 py-1 text-xs font-medium ${
                item.active ? 'bg-slate-800 text-white' : 'text-slate-400'
              }`}
            >
              {item.icon}
              {item.label}
            </button>
          ))}
        </div>
      </header>

      <main className="mx-auto w-full max-w-7xl flex-1 px-4 py-6 sm:px-6">{children}</main>
    </div>
  )
}
