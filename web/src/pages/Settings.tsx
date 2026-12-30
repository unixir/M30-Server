import { Bot, Coins, Copy, FolderTree, Globe, KeyRound, Link2, Shield, Trash2, Type, UserPlus, Users } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useUser } from '../App'
import { Button, Card, copy, cx, IconButton, Input, Modal, PageHeader, toast } from '../components/ui'
import { api, bytes, useApi, type Grant, type User } from '../lib/api'
import { getScale, setScale, type ScaleKey } from '../lib/scale'
import { setNavTop, useNavTop } from '../lib/device'

function Section({ icon, title, children }: { icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <Card className="p-6">
      <h2 className="mb-4 flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300">{icon}</span>{title}</h2>
      {children}
    </Card>
  )
}

export default function Settings() {
  const { user } = useUser()
  const [pw, setPw] = useState({ old: '', new: '', confirm: '' })
  const origin = location.origin
  const links = [
    { label: 'Web app', value: origin },
    ...(user.guest ? [{ label: 'WebDAV (movies, read-only)', value: `${origin}/dav/movies/` }] : [{ label: 'WebDAV (photo backup, file apps)', value: `${origin}/dav/` }]),
    { label: 'FTP for VLC (movies, read-only)', value: `ftp://${location.hostname}:2121` },
  ]

  const changePw = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pw.new !== pw.confirm) return toast('New passwords do not match', 'err')
    try { await api('/api/auth/password', { body: { old: pw.old, new: pw.new } }); toast('Password changed'); setPw({ old: '', new: '', confirm: '' }) } catch (err) { toast((err as Error).message, 'err') }
  }

  return (
    <div>
      <PageHeader title="Settings" subtitle="Accounts and connection details" />
      <div className="grid gap-4 xl:grid-cols-2">
        <Section icon={<Link2 className="size-4" />} title="Connect your devices">
          <div className="space-y-2">
            {links.map((l) => (
              <button key={l.label} onClick={() => copy(l.value, `${l.label} copied`)} className="flex w-full cursor-pointer items-center gap-3 rounded-2xl bg-white/[0.04] p-3 text-left hover:bg-white/[0.08]">
                <div className="min-w-0 flex-1">
                  <div className="text-xs text-zinc-500">{l.label}</div>
                  <code className="block truncate text-sm text-violet-200">{l.value}</code>
                </div>
                <Copy className="size-4 shrink-0 text-zinc-500" />
              </button>
            ))}
            <p className="pt-2 text-xs text-zinc-500">Sign in everywhere with <b className="text-zinc-300">{user.name}</b> and your password. Away from home these addresses work over Tailscale.</p>
          </div>
        </Section>

        <Section icon={<KeyRound className="size-4" />} title="Change password">
          <form onSubmit={changePw} className="space-y-3">
            <Input type="password" aria-label="Current password" placeholder="Current password" autoComplete="current-password" value={pw.old} onChange={(e) => setPw({ ...pw, old: e.target.value })} required />
            <Input type="password" aria-label="New password" placeholder="New password (10+ characters)" autoComplete="new-password" value={pw.new} onChange={(e) => setPw({ ...pw, new: e.target.value })} required />
            <Input type="password" aria-label="Confirm new password" placeholder="Confirm new password" autoComplete="new-password" value={pw.confirm} onChange={(e) => setPw({ ...pw, confirm: e.target.value })} required />
            <Button type="submit" variant="primary">Update password</Button>
          </form>
        </Section>

        {user.admin && <UsersSection me={user} />}

        {user.admin && <PCSection />}
        {user.admin && <MiniSection />}
        {user.admin && <ClaudeTokenSection />}
        {user.admin && <WebSearchSection />}

        {user.admin && <UsageSection />}

        <DisplaySection />

        <Section icon={<Shield className="size-4" />} title="Security">
          <ul className="space-y-2 text-sm text-zinc-400">
            <li>• Sessions last 30 days; changing your password signs out every other device.</li>
            <li>• 10 wrong passwords from one address locks it out for 15 minutes.</li>
            <li>• FTP and WebDAV are only reachable on your home network and Tailscale.</li>
            <li>• Deleted files go to the trash in Drive until you empty it.</li>
          </ul>
        </Section>
      </div>
    </div>
  )
}

function Switch({ on, label, disabled, onClick }: { on: boolean; label: string; disabled?: boolean; onClick: () => void }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} disabled={disabled} onClick={onClick}
      className={cx('relative h-7 w-12 shrink-0 cursor-pointer rounded-full transition-colors disabled:opacity-50', on ? 'bg-violet-500' : 'bg-white/15')}>
      <span className={cx('absolute top-1 size-5 rounded-full bg-white transition-all', on ? 'left-6' : 'left-1')} />
    </button>
  )
}

type Limits = Record<'pc' | 'mini', number>

// How much of its device a model may use. Saved when the slider is let go, not at every step.
function LimitSlider({ device }: { device: 'pc' | 'mini' }) {
  const { data, setData } = useApi<Limits>('/api/localai/limit')
  const [drag, setDrag] = useState<number>()
  if (!data) return null
  const v = drag ?? data[device]
  const save = async () => {
    if (drag === undefined) return
    try { if (drag !== data[device]) setData(await api<Limits>('/api/localai/limit', { method: 'PUT', body: { [device]: drag } })) } catch (e) { toast((e as Error).message, 'err') } finally { setDrag(undefined) }
  }
  return (
    <label className="mt-4 block border-t border-white/10 pt-3">
      <div className="mb-1 flex justify-between text-sm"><span className="text-zinc-300">Usage limit</span><span className="text-zinc-500">{v === 100 ? 'No limit' : `${v}%`}</span></div>
      <input type="range" min={10} max={100} step={10} value={v} onChange={(e) => setDrag(Number(e.target.value))} onPointerUp={save} onKeyUp={save} onBlur={save} className="w-full accent-violet-500" />
      <p className="mt-1 text-xs text-zinc-500">How much of {device === 'pc' ? 'the PC' : 'this phone'} the model may use. Lower is cooler and quieter, but slower.</p>
    </label>
  )
}

type PCStatus = { online: boolean; running: string; ready: boolean; want: string; pending: boolean }

// The PC's model. A helper on the PC (D:\LLM\Helper.bat) does the starting and stopping, with the same .bat file as by hand.
function PCSection() {
  const { data, reload, setData } = useApi<PCStatus>('/api/localai/pc', 3000)
  if (!data) return null
  const set = async (want: string) => {
    try { setData(await api<PCStatus>('/api/localai/pc', { method: 'PUT', body: { want } })) } catch (e) { toast((e as Error).message, 'err'); reload() }
  }
  const row = (id: string, name: string, about: string) => {
    const running = data.running === id
    const on = data.pending ? data.want === id : running
    const state = !data.online ? 'PC not connected' : on ? (running && data.ready ? 'On' : 'Starting… (up to a minute)') : running ? 'Stopping…' : 'Off'
    return (
      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <div className="text-sm text-zinc-300">{name} <span className="text-zinc-500">· {state}</span></div>
          <p className="mt-1 text-xs text-zinc-500">{about}</p>
        </div>
        <Switch on={on} label={name} disabled={!data.online || data.pending} onClick={() => set(on ? '' : id)} />
      </div>
    )
  }
  return (
    <Section icon={<Bot className="size-4" />} title="UniSense-1 (on your PC)">
      <div className="space-y-4">
        {row('us1', 'US-1', 'The big model for chats, coding, stocks, jobs and career.')}
        {!data.online && <p className="text-xs text-zinc-500">To use this switch, open "M30 model helper" on the PC's desktop.</p>}
      </div>
      <LimitSlider device="pc" />
    </Section>
  )
}

type MiniPower = { on: boolean; running: boolean; memory: number; launcher: boolean; idleMin: number }

// US-1 Mini, the small LLM on this phone: off until switched on here, because even idle it holds over 1 GB of
// memory. Off stops it at once; on, the phone's launcher starts it within 30 s and it loads in a few seconds more.
function MiniSection() {
  const { data, error, reload, setData } = useApi<MiniPower>('/api/localai/mini/power', 5000)
  const [busy, setBusy] = useState(false)
  const [idle, setIdle] = useState('')
  if (error && !data) return null // no Mini on this server
  if (!data) return null
  const set = async (on: boolean) => {
    setBusy(true)
    try { setData(await api<MiniPower>('/api/localai/mini/power', { method: 'PUT', body: { on } })); toast(on ? 'US-1 Mini is starting' : 'US-1 Mini switched off') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false); reload() }
  }
  const saveIdle = async () => {
    const n = Number(idle)
    if (!Number.isInteger(n) || n < 0) { toast('Enter whole minutes (0 = never)', 'err'); return }
    try { setData(await api<MiniPower>('/api/localai/mini/power', { method: 'PUT', body: { idleMin: n } })); setIdle(''); toast(n ? `Auto-off after ${n} idle min` : 'Auto-off disabled') } catch (e) { toast((e as Error).message, 'err') }
  }
  const state = data.on
    ? data.running ? `Running, using ${bytes(data.memory)} of memory` : data.launcher ? 'Starting… (within a minute)' : "Can't start: the phone's Mini launcher isn't running. It starts at the next reboot."
    : data.running ? 'Stopping…' : 'Off: its memory is free'
  return (
    <Section icon={<Bot className="size-4" />} title="US-1 Mini (on this phone)">
      <div className="flex items-center gap-4">
        <div className="min-w-0 flex-1">
          <div className="text-sm text-zinc-300">{state}</div>
          <p className="mt-1 text-xs text-zinc-500">A small model for UniSense-1 chats when the PC is off. Switch it on when you need it.</p>
        </div>
        <Switch on={data.on} label="US-1 Mini" disabled={busy} onClick={() => set(!data.on)} />
      </div>
      <LimitSlider device="mini" />
      <div className="mt-4 border-t border-white/10 pt-3">
        <label className="block text-sm text-zinc-300">Switch off by itself when unused for (minutes)</label>
        <div className="mt-2 flex gap-2">
          <Input type="number" min={0} max={10080} inputMode="numeric" aria-label="Auto-off interval in minutes" placeholder={String(data.idleMin)} value={idle} onChange={(e) => setIdle(e.target.value)} />
          <Button onClick={saveIdle} disabled={idle === ''}>Save</Button>
        </div>
        <p className="mt-2 text-xs text-zinc-500">Now: {data.idleMin ? `every ${data.idleMin} min it checks whether anything used Mini; if not, it switches off to save battery.` : 'never switches off by itself.'} 0 = never.</p>
      </div>
    </Section>
  )
}

// Sliders apply live and are saved on this device only (a phone and a TV want different sizes).
function DisplaySection() {
  const navTop = useNavTop()
  const [s, setS] = useState({ ui: getScale('ui'), font: getScale('font') })
  const set = (k: ScaleKey, v: number) => { setScale(k, v); setS((p) => ({ ...p, [k]: v })) }
  const slider = (k: ScaleKey, label: string) => (
    <label className="block">
      <div className="mb-1 flex justify-between text-sm"><span className="text-zinc-300">{label}</span><span className="text-zinc-500">{Math.round(s[k] * 100)}%</span></div>
      <input type="range" min={0.75} max={1.5} step={0.05} value={s[k]} onChange={(e) => set(k, Number(e.target.value))} className="w-full accent-violet-500" />
    </label>
  )
  return (
    <Section icon={<Type className="size-4" />} title="Display">
      <div className="space-y-4">
        {slider('ui', 'Interface size (everything)')}
        {slider('font', 'Text size')}
        <div className="flex items-center gap-4">
          <div className="min-w-0 flex-1">
            <div className="text-sm text-zinc-300">Phone navigation bar at the top</div>
            <p className="text-xs text-zinc-500">Moves the tab bar from the bottom of a phone screen to the top.</p>
          </div>
          <button type="button" role="switch" aria-checked={navTop} aria-label="Navigation bar at the top" onClick={() => setNavTop(!navTop)}
            className={cx('relative h-7 w-12 shrink-0 cursor-pointer rounded-full transition-colors', navTop ? 'bg-violet-500' : 'bg-white/15')}>
            <span className={cx('absolute top-1 size-5 rounded-full bg-white transition-all', navTop ? 'left-6' : 'left-1')} />
          </button>
        </div>
        <div className="flex items-center justify-between">
          <p className="text-xs text-zinc-500">Saved on this device only.</p>
          <Button onClick={() => { set('ui', 1); set('font', 1) }}>Reset</Button>
        </div>
      </div>
    </Section>
  )
}

function UsersSection({ me }: { me: User }) {
  const { data, reload } = useApi<User[]>('/api/users')
  const [form, setForm] = useState({ name: '', password: '', admin: false })
  const [editing, setEditing] = useState<User>()
  const create = async (e: React.FormEvent | null, guest = false) => {
    e?.preventDefault()
    try { await api('/api/users', { body: { ...form, admin: form.admin && !guest, guest } }); toast(`Created ${guest ? 'guest ' : ''}${form.name}`); setForm({ name: '', password: '', admin: false }); reload() } catch (err) { toast((err as Error).message, 'err') }
  }
  return (
    <Section icon={<Users className="size-4" />} title="Family accounts">
      <ul className="mb-4 space-y-2">
        {data?.map((u) => (
          <li key={u.id} className="flex items-center gap-3 rounded-2xl bg-white/[0.04] px-3 py-2">
            <div className="grid size-8 place-items-center rounded-xl bg-gradient-to-br from-fuchsia-500 to-violet-600 text-xs font-bold uppercase">{u.name[0]}</div>
            <span className="flex-1 text-sm">{u.name} {u.admin && <span className="ml-1 text-xs text-violet-300">admin</span>}{u.guest && <span className="ml-1 text-xs text-cyan-300">guest</span>}</span>
            {!u.admin && <IconButton label={`Choose folders for ${u.name}`} onClick={() => setEditing(u)}><FolderTree className="size-4" /></IconButton>}
            {u.id !== me.id && (
              <IconButton label={`Delete ${u.name}`} className="hover:text-rose-300" onClick={async () => {
                if (!confirm(`Delete account ${u.name}? Their files stay on disk.`)) return
                await api(`/api/users/${u.id}`, { method: 'DELETE' }).catch((e) => toast(e.message, 'err'))
                reload()
              }}><Trash2 className="size-4" /></IconButton>
            )}
          </li>
        ))}
      </ul>
      <form onSubmit={(e) => create(e)} className="space-y-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <Input aria-label="New username" placeholder="Username" autoCapitalize="none" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value.toLowerCase() })} required />
          <Input aria-label="New user password" type="password" placeholder="Password (10+)" autoComplete="new-password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} required />
        </div>
        <div className="flex items-center justify-between">
          <label className="flex items-center gap-2 text-sm text-zinc-400"><input type="checkbox" checked={form.admin} onChange={(e) => setForm({ ...form, admin: e.target.checked })} className="accent-violet-500" />Admin</label>
          <div className="flex gap-2">
            <Button type="button" icon={<UserPlus className="size-4" />} onClick={() => create(null, true)} title="Read-only: no Drive or Photos, only the movies you pick">Create guest</Button>
            <Button type="submit" icon={<UserPlus className="size-4" />}>Add account</Button>
          </div>
        </div>
      </form>
      <GrantsModal user={editing} onClose={() => setEditing(undefined)} />
    </Section>
  )
}

type Node = { path: string; dir: boolean }

// Folder tree with checkboxes: ticking a folder grants it and everything below it.
function GrantsModal({ user, onClose }: { user?: User; onClose: () => void }) {
  const [tree, setTree] = useState<Node[]>([])
  const [grants, setGrants] = useState<Record<string, boolean>>({}) // path -> read-write?
  useEffect(() => {
    if (!user) return
    api<Node[]>('/api/access/tree').then((t) => setTree(t.sort((a, b) => a.path.toLowerCase().split('/').join('\0').localeCompare(b.path.toLowerCase().split('/').join('\0'))))).catch((e) => toast(e.message, 'err'))
    api<Grant[]>(`/api/users/${user.id}/grants`).then((g) => setGrants(Object.fromEntries(g.map((x) => [x.path, x.write])))).catch(() => {})
  }, [user])
  const covered = (p: string) => Object.keys(grants).some((g) => g !== p && (g === '' || p.startsWith(g + '/')))
  const toggle = (p: string) => setGrants((g) => { const n = { ...g }; if (p in n) delete n[p]; else n[p] = false; return n })
  const save = async () => {
    try {
      await api(`/api/users/${user!.id}/grants`, { method: 'PUT', body: { grants: Object.entries(grants).map(([path, write]) => ({ path, write })) } })
      toast('Access saved'); onClose()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const row = (p: string, label: string, depth: number, dir: boolean) => {
    const inherited = covered(p), on = p in grants
    return (
      <li key={p || '/'} className="flex items-center gap-2 py-1 text-sm" style={{ paddingLeft: depth * 16 }}>
        <input type="checkbox" aria-label={`Allow ${label}`} className="accent-violet-500" checked={on || inherited} disabled={inherited} onChange={() => toggle(p)} />
        <span className={dir ? 'font-medium' : 'text-zinc-300'}>{label}</span>
        {on && <label className="ml-auto flex items-center gap-1 text-xs text-zinc-400"><input type="checkbox" className="accent-violet-500" checked={grants[p]} onChange={(e) => setGrants({ ...grants, [p]: e.target.checked })} />can delete / add subtitles</label>}
      </li>
    )
  }
  return (
    <Modal open={!!user} onClose={onClose} title={user ? `Movies ${user.name} can open` : ''}>
      <ul className="max-h-96 overflow-auto">
        {row('', 'Entire library', 0, true)}
        {tree.map((n) => row(n.path, n.path.split('/').pop()!, n.path.split('/').length, n.dir))}
      </ul>
      <div className="mt-4 flex justify-end gap-2"><Button onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save}>Save</Button></div>
    </Modal>
  )
}

type Usage = { date: string; models: Record<string, { calls: number; in: number; out: number }> }
const NAMES: Record<string, string> = { 'us-1': 'UniSense-1 (your PC)', 'us-1-mini': 'US-1 Mini (this phone)', 'job-hunter': 'Job hunter (Claude Haiku + Sonnet)' }
// claude-sonnet-5-5 -> Claude Sonnet 5.5
const modelName = (m: string) => NAMES[m] ?? m.replace(/^claude-([a-z]+)-(\d+)-(\d+).*/, (_, f: string, a, b) => `Claude ${f[0].toUpperCase()}${f.slice(1)} ${a}.${b}`)
const num = new Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 1 })

// Today's AI tokens per model: every Claude call the app makes, UniSense-1 (Home AI chats included) and the job hunter.
function UsageSection() {
  const { data } = useApi<Usage>('/api/usage', 30000)
  const rows = Object.entries(data?.models ?? {}).map(([m, c]) => ({ m, ...c, total: c.in + c.out })).sort((a, b) => b.total - a.total)
  const all = rows.reduce((n, r) => n + r.total, 0)
  return (
    <Section icon={<Coins className="size-4" />} title="AI tokens used today">
      {!rows.length ? <p className="text-sm text-zinc-500">{data ? 'None yet today.' : 'Loading…'}</p> : (
        <div className="space-y-3">
          {rows.map((r) => (
            <div key={r.m} className="text-sm">
              <div className="flex items-baseline gap-2">
                <span className="min-w-0 flex-1 truncate font-medium text-zinc-200">{modelName(r.m)}</span>
                <span className="font-semibold text-zinc-100">{num.format(r.total)}</span>
              </div>
              <div className="mt-1 h-1.5 rounded-full bg-white/10"><div className="h-full rounded-full bg-violet-400" style={{ width: `${(r.total / all) * 100}%` }} /></div>
              <div className="mt-0.5 text-xs text-zinc-500">{num.format(r.in)} read · {num.format(r.out)} written · {r.calls} call{r.calls === 1 ? '' : 's'}</div>
            </div>
          ))}
          <p className="border-t border-white/10 pt-2 text-sm text-zinc-300">All models: <b>{num.format(all)}</b> tokens</p>
        </div>
      )}
      <p className="mt-3 text-xs text-zinc-500">“Read” includes Claude’s cached input, which costs far less than new input. Resets at midnight{data ? ` (${data.date})` : ''}.</p>
    </Section>
  )
}

// The Claude Code subscription token every Claude call (Stocks, Career, Code, Improve) logs in with.
function ClaudeTokenSection() {
  const { data, reload } = useApi<{ set: boolean; tail?: string }>('/api/claude/token')
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  async function save(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    try { await api('/api/claude/token', { method: 'PUT', body: { token } }); toast('Claude token switched'); setToken(''); reload() } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Section icon={<KeyRound className="size-4" />} title="Claude Code token">
      <p className="mb-3 text-sm text-zinc-400">{data ? (data.set ? <>Current token ends in <b className="text-zinc-200">…{data.tail}</b>.</> : 'No token set yet.') : 'Loading…'}</p>
      <form onSubmit={save} className="space-y-3">
        <Input type="password" aria-label="New Claude Code token" placeholder="Paste the output of `claude setup-token`" autoComplete="off" value={token} onChange={(e) => setToken(e.target.value)} required />
        <Button type="submit" variant="primary" disabled={busy || !token.trim()}>Switch token</Button>
      </form>
      <p className="mt-3 text-xs text-zinc-500">Used by Stocks, Career, Code and Improve straight away; the job hunter reads it next time it starts. Only the last 4 characters are ever shown back.</p>
    </Section>
  )
}

// The key for US-1's web search. Without one it searches Wikipedia only.
function WebSearchSection() {
  const { data, reload } = useApi<{ key: boolean }>('/api/localai/web')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  async function save(value: string) {
    setBusy(true)
    try { await api('/api/localai/web', { method: 'PUT', body: { key: value } }); toast(value ? 'US-1 now searches the whole web' : 'Key removed'); setKey(''); reload() } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  return (
    <Section icon={<Globe className="size-4" />} title="Web search for UniSense-1">
      <p className="mb-3 text-sm text-zinc-400">{!data ? 'Loading…' : data.key ? 'A Tavily key is saved: US-1 searches the whole web.' : 'No key yet: US-1 searches Wikipedia only.'}</p>
      <form onSubmit={(e) => { e.preventDefault(); save(key.trim()) }} className="space-y-3">
        <Input type="password" aria-label="Tavily API key" placeholder="Paste your Tavily API key (tvly-…)" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)} required />
        <div className="flex gap-2">
          <Button type="submit" variant="primary" disabled={busy || !key.trim()}>Save key</Button>
          {data?.key && <Button type="button" disabled={busy} onClick={() => save('')}>Remove key</Button>}
        </div>
      </form>
      <p className="mt-3 text-xs text-zinc-500">The key is tried once and then kept on this M30; it is never shown again. Only the search words are sent. Switch web search on or off in the UniSense-1 page's ⋮ menu.</p>
    </Section>
  )
}
