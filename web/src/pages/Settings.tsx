import { Copy, KeyRound, Link2, Shield, Trash2, UserPlus, Users } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useUser } from '../App'
import { Button, Card, copy, IconButton, Input, PageHeader, toast } from '../components/ui'
import { api, useApi, type User } from '../lib/api'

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
    { label: 'WebDAV (photo backup, file apps)', value: `${origin}/dav/` },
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

function UsersSection({ me }: { me: User }) {
  const { data, reload } = useApi<User[]>('/api/users')
  const [form, setForm] = useState({ name: '', password: '', admin: false })
  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    try { await api('/api/users', { body: form }); toast(`Created ${form.name}`); setForm({ name: '', password: '', admin: false }); reload() } catch (err) { toast((err as Error).message, 'err') }
  }
  return (
    <Section icon={<Users className="size-4" />} title="Family accounts">
      <ul className="mb-4 space-y-2">
        {data?.map((u) => (
          <li key={u.id} className="flex items-center gap-3 rounded-2xl bg-white/[0.04] px-3 py-2">
            <div className="grid size-8 place-items-center rounded-xl bg-gradient-to-br from-fuchsia-500 to-violet-600 text-xs font-bold uppercase">{u.name[0]}</div>
            <span className="flex-1 text-sm">{u.name} {u.admin && <span className="ml-1 text-xs text-violet-300">admin</span>}</span>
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
      <form onSubmit={create} className="space-y-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <Input aria-label="New username" placeholder="Username" autoCapitalize="none" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value.toLowerCase() })} required />
          <Input aria-label="New user password" type="password" placeholder="Password (10+)" autoComplete="new-password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} required />
        </div>
        <div className="flex items-center justify-between">
          <label className="flex items-center gap-2 text-sm text-zinc-400"><input type="checkbox" checked={form.admin} onChange={(e) => setForm({ ...form, admin: e.target.checked })} className="accent-violet-500" />Admin</label>
          <Button type="submit" icon={<UserPlus className="size-4" />}>Add account</Button>
        </div>
      </form>
    </Section>
  )
}
