import { motion } from 'motion/react'
import { useState } from 'react'
import { Bot, Briefcase, BatteryCharging, Flame, GraduationCap, BatteryMedium, Cpu, Film, HardDrive, Image, Magnet, MemoryStick, Sparkles, Thermometer, Timer, Upload } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Progress, toast, US1Badge } from '../components/ui'
import { api, bytes, duration, useApi, useUS1, type SystemInfo, type Torrent, type US1 } from '../lib/api'
import type { CareerData } from './Career'

function Ring({ value, children, warn }: { value: number; children: ReactNode; warn?: boolean }) {
  const r = 42, c = 2 * Math.PI * r
  return (
    <div className="relative size-28">
      <svg viewBox="0 0 100 100" className="size-full -rotate-90">
        <circle cx="50" cy="50" r={r} className="fill-none stroke-white/10" strokeWidth="8" />
        <motion.circle cx="50" cy="50" r={r} fill="none" strokeWidth="8" strokeLinecap="round"
          stroke={warn ? '#fb7185' : 'url(#ringgrad)'} strokeDasharray={c}
          initial={{ strokeDashoffset: c }} animate={{ strokeDashoffset: c * (1 - Math.min(1, value)) }} transition={{ duration: 1, ease: 'easeOut' }} />
        <defs><linearGradient id="ringgrad"><stop offset="0" stopColor="#8b5cf6" /><stop offset="1" stopColor="#22d3ee" /></linearGradient></defs>
      </svg>
      <div className="absolute inset-0 grid place-items-center text-center">{children}</div>
    </div>
  )
}

function Stat({ icon, label, value, sub, warn, delay = 0 }: { icon: ReactNode; label: string; value: ReactNode; sub?: ReactNode; warn?: boolean; delay?: number }) {
  return (
    <motion.div initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ delay }}>
      <Card className="h-full p-5">
        <div className="mb-3 flex items-center gap-2 text-sm text-zinc-400">
          <span className={cx('rounded-xl p-1.5', warn ? 'bg-rose-500/20 text-rose-300' : 'bg-violet-500/15 text-violet-300')}>{icon}</span>{label}
        </div>
        <div className={cx('text-2xl font-semibold tracking-tight', warn && 'text-rose-300')}>{value}</div>
        {sub && <div className="mt-1 text-xs text-zinc-500">{sub}</div>}
      </Card>
    </motion.div>
  )
}

type Run = { at: string; before: number; after: number; kept: boolean; notes?: string; error?: string; tokens: number; reviewed?: number; review?: { app: string; task: string; score: number; problem: string }[] }
type ImproveModel = { id: string; label: string; online: boolean; history: Run[]; new: Record<string, number> }
type Improve = { running: boolean; step: string; session?: { round: number; times: number; until?: string; stopping?: boolean }; samples: Record<string, number>; new?: Record<string, number>; history: Run[]; models?: ImproveModel[] }

// UniSense-1's status, with the Improve button: Claude reviews everything each of your models (US-1 on the PC, US-1 Mini
// on this phone) did for the apps and the chat since the last press, grades it and rewrites that model's instructions.
// Every model that is reachable right now is improved, one after another; US-1 needs the PC on, Mini needs to be switched on.
function US1Card({ us1 }: { us1: US1 }) {
  const { data: imp, reload } = useApi<Improve>('/api/localai/improve', 5000)
  const [times, setTimes] = useState(() => localStorage.getItem('improve.times') ?? '1')
  const [minutes, setMinutes] = useState(() => localStorage.getItem('improve.minutes') ?? '0')
  const examples = Object.values(imp?.samples ?? {}).reduce((a, b) => a + b, 0)
  const models = imp?.models ?? []
  const count = (m: ImproveModel) => Object.values(m.new).reduce((a, b) => a + b, 0)
  const appName: Record<string, string> = { stocks: 'Stocks', jobs: 'Job Hunter', career: 'Career', chat: 'chat' }
  const ready = models.filter((m) => m.online && (examples > 0 || count(m) > 0))
  const improve = async () => {
    const n = Math.max(1, Math.min(50, Math.floor(Number(times)) || 1)), t = Math.max(0, Math.min(1440, Math.floor(Number(minutes)) || 0))
    localStorage.setItem('improve.times', String(n)); localStorage.setItem('improve.minutes', String(t))
    try { await api('/api/localai/improve', { method: 'POST', body: { times: n, minutes: t } }); toast(`Improving ${ready.map((m) => m.label).join(' and ')}: this takes a while, you can leave this page`); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const stopIt = async () => { try { await api('/api/localai/improve', { method: 'DELETE' }); toast('Stopping after the run in progress'); reload() } catch (e) { toast((e as Error).message, 'err') } }
  const score = (n: number) => (n < 0 ? '–' : n.toFixed(1))
  return (
    <Card className="mb-4 flex flex-wrap items-center gap-4 p-5">
      <Link to="/ai" className="flex min-w-0 grow basis-64 items-center gap-4">
        <div className="rounded-2xl bg-white/10 p-3"><Bot className="size-6 text-cyan-200" /></div>
        <div className="min-w-0"><div className="font-semibold">UniSense-1</div><div className="text-sm text-zinc-400">{{ ok: 'Your own AI is ready: chat with it, or pick it in Stocks, Career and Job Hunter', loading: 'Your PC is loading the model, it takes a minute or two', off: 'Your PC is off or US-1 isn’t started: the apps use Claude meanwhile', checking: 'Checking your PC…', none: '', disabled: '' }[us1]}</div></div>
      </Link>
      <US1Badge h={us1} />
      <Button onClick={improve} loading={imp?.running} disabled={!imp || imp.running || ready.length === 0} icon={<Sparkles className="size-4" />}
        title="Claude reviews and improves every model that is reachable now: US-1 on your PC and US-1 Mini on this phone">
        {imp?.running ? 'Improving…' : 'Improve my models'}
      </Button>
      {imp?.running
        ? <Button onClick={stopIt} disabled={imp.session?.stopping} title="No new run starts; the one in progress finishes first">{imp.session?.stopping ? 'Stopping…' : 'Stop'}</Button>
        : (
          <div className="flex items-end gap-2 text-xs text-zinc-400" title="Go round your models this many times, and start no new run after this many minutes, whichever comes first. Every run costs about 50-150K Claude tokens per model.">
            <label className="block">Times<input type="number" min={1} max={50} inputMode="numeric" aria-label="Times to improve" value={times} onChange={(e) => setTimes(e.target.value)} className="mt-1 block h-10 w-16 rounded-xl border border-white/10 bg-white/[0.05] px-2 text-sm text-zinc-100 outline-none focus:border-violet-400/60" /></label>
            <label className="block">For (min)<input type="number" min={0} max={1440} inputMode="numeric" aria-label="Minutes at most, 0 for no limit" value={minutes} onChange={(e) => setMinutes(e.target.value)} className="mt-1 block h-10 w-20 rounded-xl border border-white/10 bg-white/[0.05] px-2 text-sm text-zinc-100 outline-none focus:border-violet-400/60" /></label>
          </div>
        )}
      {imp && (
        <div className="w-full space-y-2 text-xs text-zinc-500">
          {imp.running && <div className="text-violet-300">{imp.session && imp.session.times > 1 ? `Run ${imp.session.round} of ${imp.session.times}${imp.session.until ? ` · no new run after ${new Date(imp.session.until).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}` : ''} · ` : imp.session?.until ? `No new run after ${new Date(imp.session.until).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} · ` : ''}{imp.step}</div>}
          {models.map((m) => {
            const last = m.history.at(-1)
            const fresh = Object.entries(m.new).filter(([, n]) => n > 0)
            const waiting = fresh.reduce((a, [, n]) => a + n, 0)
            return (
              <div key={m.id} className="space-y-0.5">
                <div><b className="text-zinc-300">{m.label}</b> · {m.online ? <span className="text-emerald-300">reachable</span> : <span className="text-rose-300">{m.id === 'mini' ? 'not running (switch it on in Settings)' : 'offline (turn the PC on)'}</span>}
                  {!imp.running && (waiting > 0 ? <> · waiting for review: {fresh.map(([a, n]) => `${n} from ${appName[a] ?? a}`).join(', ')}{waiting > 24 && ' (24 per press, oldest first)'}</> : ' · nothing new since the last review')}</div>
                {last && <div>Last run {new Date(last.at).toLocaleString()}: score {score(last.before)} → {score(last.after)} of 10{last.kept ? ', new instructions kept' : ', no better instructions found'}{last.error && <span className="text-rose-300"> · {last.error}</span>}{last.notes && <span className="block text-zinc-400">{last.notes}</span>}</div>}
                {!imp.running && !!last?.review?.length && (
                  <details className="text-zinc-400">
                    <summary className="cursor-pointer">What Claude found in {last.reviewed} of {m.label}'s tasks</summary>
                    <ul className="mt-1 space-y-1">{last.review.map((f, i) => <li key={i}><span className={f.score >= 7 ? 'text-emerald-300' : f.score >= 4 ? 'text-amber-300' : 'text-rose-300'}>{f.score}/10</span> · {appName[f.app] ?? f.app} · <span className="text-zinc-500">{f.task}</span>{f.problem && <span className="block pl-4">{f.problem}</span>}</li>)}</ul>
                  </details>
                )}
              </div>
            )
          })}
          {!imp.running && <div>Improve has Claude review each model's new answers, test it on {examples} recent Claude task{examples === 1 ? '' : 's'} and rewrite its instructions (about 50–150K Claude tokens per model). A model is busy while it is improved; Mini is slow (a few words a second), so its turn can take an hour.</div>}
        </div>
      )}
    </Card>
  )
}

// The career coach's daily nudge: today's questions, the streak, and the weakest topic to study.
function CareerCard() {
  const { data: c } = useApi<CareerData>('/api/career')
  const next = [...(c?.topics ?? [])].sort((a, b) => a.level - b.level)[0]
  const left = c ? Math.max(0, c.goal - c.today) : 0
  return (
    <Link to="/career" className="mb-4 flex flex-wrap items-center gap-4 rounded-3xl border border-white/10 bg-gradient-to-r from-emerald-500/15 to-cyan-500/10 p-5 transition hover:border-emerald-400/40">
      <div className="rounded-2xl bg-white/10 p-3"><GraduationCap className="size-6 text-emerald-200" /></div>
      <div className="min-w-0 flex-1">
        <div className="font-semibold">Career coach</div>
        <div className="text-sm text-zinc-400">{!c ? 'Loading…' : left ? `${left} question${left === 1 ? '' : 's'} left today` : 'Today\u2019s 10 are done. Nice!'}{next && <> · study next: <b className="text-zinc-300">{next.name}</b></>}</div>
        {c && <Progress value={Math.min(100, (c.today / c.goal) * 100)} className="mt-2 max-w-xs" />}
      </div>
      {!!c?.streak && <span className="flex items-center gap-1 text-sm text-orange-300"><Flame className="size-4" />{c.streak} day{c.streak === 1 ? '' : 's'}</span>}
      <span className="text-sm text-emerald-300">{left ? 'Answer now →' : 'Open →'}</span>
    </Link>
  )
}

export default function Dashboard() {
  const { user } = useUser()
  const { data: s } = useApi<SystemInfo>('/api/system', 5000)
  const { data: torrents } = useApi<Torrent[]>('/api/torrents', 3000)
  const us1 = useUS1(user.admin)
  const hour = new Date().getHours()
  const greeting = hour < 5 ? 'Up late' : hour < 12 ? 'Good morning' : hour < 17 ? 'Good afternoon' : 'Good evening'
  const used = s ? s.diskTotal - s.diskFree : 0
  const hot = !!s && s.battery.tempC >= 45
  const active = (torrents ?? []).filter((t) => t.status === 'downloading' || t.status === 'queued')

  return (
    <div>
      <div className="mb-8">
        <h1 className="text-3xl font-bold tracking-tight md:text-4xl">{greeting}, <span className="text-gradient">{user.name}</span></h1>
        <p className="mt-1 text-sm text-zinc-400">{s ? <>Server <b className="text-zinc-300">{s.hostname}</b> has been up for {duration(s.uptime)}</> : 'Connecting to your server…'}</p>
      </div>

      {user.admin && us1 !== 'none' && <US1Card us1={us1} />}
      {user.admin && <CareerCard />}

      {user.admin && (
        <Link to="/jobs" className="mb-4 flex items-center gap-4 rounded-3xl border border-white/10 bg-gradient-to-r from-violet-500/20 to-cyan-500/10 p-5 transition hover:border-violet-400/40">
          <div className="rounded-2xl bg-white/10 p-3"><Briefcase className="size-6 text-violet-200" /></div>
          <div className="flex-1"><div className="font-semibold">Job Hunter</div><div className="text-sm text-zinc-400">See the jobs found, their apply links, and change how often it searches</div></div>
          <span className="text-sm text-violet-300">Open →</span>
        </Link>
      )}

      <div className="grid gap-4 lg:grid-cols-3">
        <motion.div initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} className="lg:row-span-2">
          <Card className="flex h-full flex-col items-center justify-center gap-4 p-6 text-center">
            <div className="flex items-center gap-2 self-start text-sm text-zinc-400"><HardDrive className="size-4 text-violet-300" />Storage</div>
            <Ring value={s ? used / (s.diskTotal || 1) : 0} warn={!!s && s.diskFree < 5 * 2 ** 30}>
              <div><div className="text-2xl font-bold">{s ? Math.round((used / (s.diskTotal || 1)) * 100) : '–'}%</div><div className="text-[10px] uppercase tracking-wider text-zinc-500">used</div></div>
            </Ring>
            <div className="text-sm text-zinc-300">{s ? <>{bytes(s.diskFree)} free of {bytes(s.diskTotal)}</> : '…'}</div>
            <div className="mt-2 grid w-full grid-cols-3 gap-2">
              {[{ to: '/drive?upload=1', icon: Upload, l: 'Upload' }, { to: '/photos', icon: Image, l: 'Photos' }, { to: '/torrents?add=1', icon: Magnet, l: 'Magnet' }].map((a) => (
                <Link key={a.l} to={a.to} className="flex flex-col items-center gap-1 rounded-2xl bg-white/[0.05] py-3 text-xs text-zinc-300 transition hover:bg-white/10">
                  <a.icon className="size-5 text-cyan-300" />{a.l}
                </Link>
              ))}
            </div>
          </Card>
        </motion.div>

        <div className="grid grid-cols-2 gap-4 lg:col-span-2 lg:grid-cols-4">
          <Stat delay={0.05} icon={s?.battery.status === 'Charging' ? <BatteryCharging className="size-4" /> : <BatteryMedium className="size-4" />} label="Battery"
            value={s?.battery.present ? `${s.battery.capacity}%` : '–'} sub={s?.battery.present ? s.battery.status : 'not reported'} />
          <Stat delay={0.1} icon={<Thermometer className="size-4" />} label="Battery temp" warn={hot}
            value={s?.battery.present ? `${s.battery.tempC.toFixed(1)}°C` : '–'} sub={hot ? 'Too hot! Check ventilation' : 'Healthy below 45°C'} />
          <Stat delay={0.15} icon={<Cpu className="size-4" />} label="CPU load"
            value={s ? s.load[0].toFixed(2) : '–'} sub={s ? `${s.cpus} cores · ${s.cpuTempC ? s.cpuTempC.toFixed(0) + '°C' : ''}` : ''} />
          <Stat delay={0.2} icon={<MemoryStick className="size-4" />} label="Memory"
            value={s ? bytes(s.memTotal - s.memAvail) : '–'} sub={s ? `of ${bytes(s.memTotal)}` : ''} />
        </div>

        <motion.div initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: 0.25 }} className="lg:col-span-2">
          <Card className="h-full p-5">
            <div className="mb-4 flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm text-zinc-400"><Magnet className="size-4 text-violet-300" />Downloads</div>
              <Link to="/torrents" className="text-xs text-violet-300 hover:underline">View all</Link>
            </div>
            {active.length === 0 ? (
              <div className="flex items-center gap-3 py-6 text-sm text-zinc-500"><Film className="size-5" />Nothing downloading. Paste a magnet link to start.</div>
            ) : (
              <div className="space-y-4">
                {active.slice(0, 4).map((t) => (
                  <div key={t.id}>
                    <div className="mb-1.5 flex justify-between gap-4 text-sm"><span className="truncate">{t.name}</span><span className="shrink-0 text-zinc-400">{t.status === 'queued' ? 'Queued' : `${bytes(t.speed)}/s`}</span></div>
                    <Progress value={t.progress} />
                    <div className="mt-1 flex justify-between text-xs text-zinc-500"><span>{(t.progress * 100).toFixed(1)}%</span><span className="flex items-center gap-1"><Timer className="size-3" />{t.eta >= 0 ? duration(t.eta) : '—'}</span></div>
                  </div>
                ))}
              </div>
            )}
          </Card>
        </motion.div>
      </div>
    </div>
  )
}
