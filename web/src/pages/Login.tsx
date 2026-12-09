import React, { useState } from 'react'
import { Flame, Lock } from 'lucide-react'
import { apiFetch, type User } from '../lib/api'

interface LoginProps {
  needsSetup: boolean
  onSuccess: (user: User) => void
}

export const Login: React.FC<LoginProps> = ({ needsSetup, onSuccess }) => {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const endpoint = needsSetup ? '/api/auth/setup' : '/api/auth/login'
      const res = await apiFetch<{ user: User }>(endpoint, {
        method: 'POST',
        body: JSON.stringify({ email, password }),
      })
      onSuccess(res.user)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Authentication failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="min-h-screen flex items-center justify-center px-4">
      <div className="w-full max-w-md overflow-hidden rounded-2xl border-2 border-black bg-white shadow-[8px_8px_0px_0px_#000]">
        <div className="flex items-center gap-3 border-b-2 border-black bg-[#FFE135] px-6 py-5">
          <div className="flex h-11 w-11 items-center justify-center rounded-xl border-2 border-black bg-[#FF6B6B] text-black shadow-[3px_3px_0px_0px_#000]">
            <Flame className="h-6 w-6 stroke-[2.5]" />
          </div>
          <div>
            <h1 className="text-xl font-extrabold tracking-tight text-black">LARAPANEL</h1>
            <p className="text-xs font-bold text-black/75">
              {needsSetup ? 'Initialize your personal admin account' : 'Private Laravel VPS Control Plane'}
            </p>
          </div>
        </div>

        <form onSubmit={handleSubmit} className="p-6 space-y-4">
          {error && (
            <div className="rounded-lg border-2 border-black bg-[#FF6B6B] px-3 py-2 text-xs font-bold text-black shadow-[2px_2px_0px_0px_#000]">
              {error}
            </div>
          )}

          <div>
            <label className="block text-xs font-extrabold uppercase tracking-wider text-black">Admin Email</label>
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="you@domain.com"
              className="nb-input mt-1.5 w-full px-3 py-2.5 text-sm font-medium placeholder-neutral-400"
            />
          </div>

          <div>
            <label className="block text-xs font-extrabold uppercase tracking-wider text-black">
              Password {needsSetup && <span className="font-normal text-neutral-500">(min 8 chars)</span>}
            </label>
            <input
              type="password"
              required
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••••••••"
              className="nb-input mt-1.5 w-full px-3 py-2.5 text-sm font-medium placeholder-neutral-400"
            />
          </div>

          <button
            type="submit"
            disabled={busy}
            className="nb-btn flex w-full items-center justify-center gap-2 bg-[#7BF1A8] px-4 py-2.5 text-sm text-black hover:bg-[#5ee893] disabled:opacity-50"
          >
            <Lock className="h-4 w-4 stroke-[2.5]" />
            {busy ? 'Authenticating...' : needsSetup ? 'Create Admin & Continue' : 'Sign In'}
          </button>
        </form>
      </div>
    </div>
  )
}
