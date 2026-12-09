import React, { useState } from 'react'
import { Database, Flame, LayoutDashboard, LogOut, Menu, Settings, ShieldCheck, X } from 'lucide-react'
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
  const [mobileOpen, setMobileOpen] = useState(false)

  const navItems: { label: string; active: boolean; icon: React.ReactNode; onClick: () => void }[] = [
    {
      label: 'Overview & Sites',
      active: route.name === 'dashboard' || route.name === 'site',
      icon: <LayoutDashboard className="h-4 w-4 shrink-0" />,
      onClick: () => {
        navigate({ name: 'dashboard' })
        setMobileOpen(false)
      },
    },
    {
      label: 'PostgreSQL & Redis',
      active: route.name === 'databases',
      icon: <Database className="h-4 w-4 shrink-0" />,
      onClick: () => {
        navigate({ name: 'databases' })
        setMobileOpen(false)
      },
    },
    {
      label: 'Settings & Audit',
      active: route.name === 'settings',
      icon: <Settings className="h-4 w-4 shrink-0" />,
      onClick: () => {
        navigate({ name: 'settings' })
        setMobileOpen(false)
      },
    },
  ]

  const sidebarContent = (
    <div className="flex h-full flex-col bg-white">
      {/* Brand */}
      <div className="flex items-center justify-between border-b-2 border-black bg-[#FFE135] px-4 py-4">
        <button
          onClick={() => {
            navigate({ name: 'dashboard' })
            setMobileOpen(false)
          }}
          className="flex items-center gap-2.5 text-left"
        >
          <div className="flex h-9 w-9 items-center justify-center rounded-lg border-2 border-black bg-[#FF6B6B] text-black shadow-[2px_2px_0px_0px_#000]">
            <Flame className="h-5 w-5 stroke-[2.5]" />
          </div>
          <div>
            <div className="text-base font-extrabold tracking-tight text-black leading-none">LARAPANEL</div>
            <div className="mt-0.5 text-[10px] font-bold uppercase tracking-wider text-black/75">
              Laravel Control Plane
            </div>
          </div>
        </button>
        <button
          onClick={() => setMobileOpen(false)}
          className="rounded-lg border-2 border-black bg-white p-1 text-black shadow-[2px_2px_0px_0px_#000] md:hidden"
          aria-label="Close menu"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Navigation */}
      <nav className="flex-1 space-y-2 px-3 py-4">
        <div className="px-2 pb-1 text-[10px] font-extrabold uppercase tracking-widest text-neutral-500">
          Navigation
        </div>
        {navItems.map((item) => (
          <button
            key={item.label}
            onClick={item.onClick}
            className={`flex w-full items-center gap-2.5 rounded-lg border-2 px-3 py-2.5 text-sm font-bold transition ${
              item.active
                ? 'border-black bg-[#FFE135] text-black shadow-[3px_3px_0px_0px_#000]'
                : 'border-transparent text-neutral-700 hover:border-black hover:bg-[#F6F2E9] hover:text-black'
            }`}
          >
            {item.icon}
            <span>{item.label}</span>
          </button>
        ))}
      </nav>

      {/* Footer / User */}
      <div className="border-t-2 border-black bg-[#F6F2E9] p-3 space-y-2.5">
        {cfAccessEnabled && (
          <div className="inline-flex items-center gap-1.5 rounded-md border-2 border-black bg-[#7BF1A8] px-2.5 py-0.5 text-[11px] font-bold text-black shadow-[2px_2px_0px_0px_#000]">
            <ShieldCheck className="h-3.5 w-3.5" />
            CF Access Active
          </div>
        )}
        <div className="truncate px-1 font-mono text-xs font-bold text-black" title={user.email}>
          {user.email}
        </div>
        <button
          onClick={onLogout}
          className="nb-btn flex w-full items-center justify-center gap-1.5 bg-white px-3 py-1.5 text-xs text-black hover:bg-[#FF6B6B]"
        >
          <LogOut className="h-3.5 w-3.5" />
          Sign out
        </button>
      </div>
    </div>
  )

  return (
    <div className="min-h-screen text-black flex flex-col md:flex-row">
      {/* Mobile top bar */}
      <div className="sticky top-0 z-30 flex items-center justify-between border-b-2 border-black bg-[#FFE135] px-4 py-3 md:hidden">
        <button
          onClick={() => navigate({ name: 'dashboard' })}
          className="flex items-center gap-2 text-left"
        >
          <div className="flex h-7 w-7 items-center justify-center rounded-md border-2 border-black bg-[#FF6B6B] text-black shadow-[2px_2px_0px_0px_#000]">
            <Flame className="h-4 w-4 stroke-[2.5]" />
          </div>
          <span className="text-sm font-extrabold tracking-tight text-black">LARAPANEL</span>
        </button>
        <button
          onClick={() => setMobileOpen(true)}
          className="rounded-lg border-2 border-black bg-white p-1.5 text-black shadow-[2px_2px_0px_0px_#000]"
          aria-label="Open menu"
        >
          <Menu className="h-4 w-4" />
        </button>
      </div>

      {/* Mobile slide-over drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 flex md:hidden">
          <div className="fixed inset-0 bg-black/50" onClick={() => setMobileOpen(false)} />
          <aside className="relative z-10 w-64 max-w-[82vw] border-r-2 border-black bg-white shadow-[6px_0px_0px_0px_#000]">
            {sidebarContent}
          </aside>
        </div>
      )}

      {/* Desktop persistent left sidebar */}
      <aside className="hidden md:flex md:w-64 md:shrink-0 md:flex-col md:sticky md:top-0 md:h-screen border-r-2 border-black bg-white">
        {sidebarContent}
      </aside>

      {/* Main content */}
      <main className="min-w-0 flex-1 px-4 py-6 sm:px-6 lg:px-8">
        <div className="mx-auto max-w-6xl">{children}</div>
      </main>
    </div>
  )
}
