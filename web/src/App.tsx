import React, { useEffect, useState } from 'react'
import { Layout, type Route } from './components/Layout'
import { apiFetch, type AuthStatus, type User } from './lib/api'
import { Dashboard } from './pages/Dashboard'
import { Databases } from './pages/Databases'
import { Login } from './pages/Login'
import { Settings } from './pages/Settings'
import { SiteDetail } from './pages/SiteDetail'

export const App: React.FC = () => {
  const [status, setStatus] = useState<AuthStatus | null>(null)
  const [user, setUser] = useState<User | null>(null)
  const [route, setRoute] = useState<Route>({ name: 'dashboard' })

  const checkAuth = async () => {
    const res = await apiFetch<AuthStatus>('/api/auth/status')
    setStatus(res)
    setUser(res.user ?? null)
  }

  useEffect(() => {
    void checkAuth()
  }, [])

  const handleLogout = async () => {
    await apiFetch('/api/auth/logout', { method: 'POST' })
    setUser(null)
    await checkAuth()
  }

  if (!status) {
    return (
      <div className="min-h-screen flex items-center justify-center text-xs font-extrabold uppercase tracking-wider text-black">
        Loading LaraPanel...
      </div>
    )
  }

  if (!user) {
    return (
      <Login
        needsSetup={status.needs_setup}
        onSuccess={(u) => {
          setUser(u)
          setStatus({ ...status, needs_setup: false, authenticated: true, user: u })
        }}
      />
    )
  }

  return (
    <Layout
      user={user}
      cfAccessEnabled={status.cf_access_enabled}
      route={route}
      navigate={setRoute}
      onLogout={handleLogout}
    >
      {route.name === 'dashboard' && <Dashboard navigate={setRoute} />}
      {route.name === 'site' && <SiteDetail siteId={route.id} navigate={setRoute} />}
      {route.name === 'databases' && <Databases />}
      {route.name === 'settings' && <Settings />}
    </Layout>
  )
}

export default App
