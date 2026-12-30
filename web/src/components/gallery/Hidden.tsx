import { Lock } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { api } from '../../lib/api'
import { plural, vaultSource } from '../../lib/gallery'
import { Button, Card, Input, Spinner } from '../ui'
import { PhotoList } from './PhotoList'

const IDLE = 5 * 60_000 // the server locks after the same time

export function Hidden() {
  const [state, setState] = useState<{ set: boolean; open: boolean }>()
  const [reset, setReset] = useState(false)
  const source = useMemo(() => vaultSource('hidden'), [])
  const locked = useCallback(() => setState((s) => s && { ...s, open: false }), [])
  const lock = useCallback(() => { api('/api/photos/hidden/lock', { method: 'POST' }).catch(() => {}); locked() }, [locked])
  useEffect(() => { api<{ set: boolean; open: boolean }>('/api/photos/hidden/state').then(setState).catch(() => setState({ set: true, open: false })) }, [])

  const open = !!state?.open
  useEffect(() => { // leaving the page, another tab, or five idle minutes lock it
    if (!open) return
    let t = setTimeout(lock, IDLE)
    const busy = () => { clearTimeout(t); t = setTimeout(lock, IDLE) }
    const away = () => { if (document.visibilityState === 'hidden') { navigator.sendBeacon('/api/photos/hidden/lock'); locked() } }
    const events = ['pointerdown', 'keydown', 'scroll'] as const
    events.forEach((e) => window.addEventListener(e, busy, { passive: true }))
    document.addEventListener('visibilitychange', away)
    window.addEventListener('pagehide', away)
    return () => {
      clearTimeout(t)
      events.forEach((e) => window.removeEventListener(e, busy))
      document.removeEventListener('visibilitychange', away)
      window.removeEventListener('pagehide', away)
      navigator.sendBeacon('/api/photos/hidden/lock')
    }
  }, [open, lock, locked])

  if (!state) return <div className="grid place-items-center py-20"><Spinner /></div>
  if (open) return (
    <PhotoList source={source} onLocked={locked} buttons={() => <Button className="!h-9 !rounded-full" icon={<Lock className="size-4" />} onClick={lock}>Lock</Button>}
      title={(n) => <><h1 className="text-3xl font-bold tracking-tight">Hidden</h1><p className="text-sm text-zinc-400">{plural(n)}</p></>} />
  )
  return <Unlock key={String(reset)} fresh={!state.set} reset={reset || !state.set} setReset={setReset} done={() => { setReset(false); setState({ set: true, open: true }) }} />
}

function Unlock({ fresh, reset, setReset, done }: { fresh: boolean; reset: boolean; setReset: (r: boolean) => void; done: () => void }) {
  const [password, setPassword] = useState('')
  const [account, setAccount] = useState('')
  const [again, setAgain] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const send = async (e: React.FormEvent) => {
    e.preventDefault()
    if (reset && password !== again) return setError('The two new passwords are not the same.')
    setBusy(true)
    setError('')
    try {
      await api(`/api/photos/hidden/${reset ? 'password' : 'unlock'}`, { body: reset ? { password, account: fresh ? '' : account } : { password } })
      done()
    } catch (x) {
      setError((x as Error).message)
      setBusy(false)
    }
  }
  return (
    <Card className="mx-auto mt-10 max-w-sm p-6">
      <div className="mb-5 text-center">
        <Lock className="mx-auto mb-3 size-10 text-blue-400" />
        <h1 className="text-xl font-bold">{fresh ? 'Protect your hidden photos' : reset ? 'New password' : 'Hidden photos are locked'}</h1>
        <p className="mt-1 text-sm text-zinc-400">{reset ? `Choose a password that nobody else knows, different from the one of your account.${fresh ? ' If you forget it, your account password lets you set a new one.' : ''}` : 'Enter the password of the hidden folder.'}</p>
      </div>
      <form onSubmit={send} className="space-y-3">
        {reset && !fresh && <Field label="Your account password (the one you log in with)" autoComplete="current-password" value={account} set={setAccount} autoFocus />}
        <Field label={reset ? 'New password for the hidden folder (6 or more characters)' : 'Password of the hidden folder'} autoComplete={reset ? 'new-password' : 'off'} minLength={reset ? 6 : undefined} value={password} set={setPassword} autoFocus={fresh || !reset} />
        {reset && <Field label="The new password again" autoComplete="new-password" value={again} set={setAgain} />}
        {error && <p role="alert" className="text-sm text-rose-300">{error[0].toUpperCase() + error.slice(1)}</p>}
        <Button type="submit" variant="primary" loading={busy} className="w-full">{reset ? 'Save and open' : 'Unlock'}</Button>
      </form>
      {!fresh && <button onClick={() => setReset(!reset)} className="mt-4 w-full cursor-pointer text-sm text-blue-400 hover:underline">{reset ? 'Back' : 'Forgot the password?'}</button>}
    </Card>
  )
}

function Field({ label, set, ...rest }: { label: string; set: (v: string) => void } & Omit<React.InputHTMLAttributes<HTMLInputElement>, 'onChange'>) {
  return <label className="block text-sm text-zinc-300">{label}<Input type="password" required className="mt-1" onChange={(e) => set(e.target.value)} {...rest} /></label>
}
