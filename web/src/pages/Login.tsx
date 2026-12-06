import { motion } from 'motion/react'
import { Cloud, Lock } from 'lucide-react'
import { useState } from 'react'
import { Button, Card, Input } from '../components/ui'
import { api } from '../lib/api'

export default function Login({ setup, onDone }: { setup: boolean; onDone: () => void }) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    if (setup && password !== confirm) return setError('Passwords do not match')
    setBusy(true)
    try {
      await api(setup ? '/api/auth/setup' : '/api/auth/login', { body: { name: name.trim().toLowerCase(), password } })
      onDone()
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="grid min-h-dvh place-items-center p-4">
      <motion.div initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }} className="w-full max-w-sm">
        <div className="mb-8 flex flex-col items-center text-center">
          <motion.div initial={{ rotate: -10, scale: 0.8 }} animate={{ rotate: 0, scale: 1 }} transition={{ type: 'spring' }}
            className="mb-4 rounded-3xl bg-gradient-to-br from-violet-500 to-cyan-500 p-4 shadow-2xl shadow-violet-500/40">
            <Cloud className="size-8" />
          </motion.div>
          <h1 className="text-3xl font-bold tracking-tight"><span className="text-gradient">M30 Cloud</span></h1>
          <p className="mt-2 text-sm text-zinc-400">{setup ? 'Welcome! Create the admin account to get started.' : 'Your files, photos and movies. Sign in to continue.'}</p>
        </div>
        <Card className="p-6">
          <form onSubmit={submit} className="space-y-3">
            <Input aria-label="Username" placeholder="Username" autoComplete="username" autoCapitalize="none" value={name} onChange={(e) => setName(e.target.value)} required />
            <Input aria-label="Password" placeholder={setup ? 'Password (10+ characters)' : 'Password'} type="password" autoComplete={setup ? 'new-password' : 'current-password'} value={password} onChange={(e) => setPassword(e.target.value)} required />
            {setup && <Input aria-label="Confirm password" placeholder="Confirm password" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />}
            {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}
            <Button type="submit" variant="primary" className="w-full h-11" loading={busy} icon={<Lock className="size-4" />}>
              {setup ? 'Create account' : 'Sign in'}
            </Button>
          </form>
        </Card>
      </motion.div>
    </div>
  )
}
