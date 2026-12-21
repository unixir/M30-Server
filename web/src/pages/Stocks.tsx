import { Check, ImagePlus, MessageSquare, Pencil, Play, Plus, Save, Search, Send, Trash2, TrendingUp, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Navigate } from 'react-router-dom'
import { useUser } from '../App'
import { Button, Card, cx, Empty, IconButton, Input, PageHeader, Spinner, toast } from '../components/ui'
import { api, shrink, useApi, useUS1 } from '../lib/api'

type Signal = { symbol: string; rule: string; action: string; into?: string }
type Row = { symbol: string; qty: number; avg: number; Price: number; Chg1d: number; Chg1m: number; Chg3m: number; Trend: string; RSI: number; value: number; gain: number; weight: number; held: boolean; error?: string; signals: Signal[] | null }
type Rule = { rule: string; action: string; desc: string; n: number; rate: number; base: number; liveN: number; liveHits: number; liveRate: number }
type Data = { rows: Row[]; total: number; invested: number; running: boolean; lastError: string; times: string; model: string; effort: string; target: string; rules: Rule[]; usage: { calls: number; input: number; output: number }; dips: DipScan | null; dipRunning: boolean; chat: Chat[]; asking?: string }
type Action = { op: string; symbol?: string; qty?: number; avg?: number; value?: string }
type Chat = { at: string; q: string; a: string; tokensIn: number; tokensOut: number; images?: number; actions?: Action[]; status?: string; applyErr?: string; error?: string }
type DipScan = { at: string; summary: string; picks: { symbol: string; price: number; high: number; drop: number; why: string; risk: string }[]; scanned: number; candidates: number; stats: { n: number; up4w: number; up3m: number; base3m: number }; tokensIn: number; tokensOut: number; error?: string }
type Verdict = { symbol: string; action: string; qty: number; why: string; rule?: string; rate: number; n: number; base: number; liveN: number; liveRate: number; price: number; into?: string; intoQty?: number; intoPrice?: number }
type Brief = { at: string; slot: string; summary: string; verdicts: Verdict[]; total: number; tokensIn: number; tokensOut: number; error?: string }

const inr = (v: number) => (v < 0 ? '-₹' : '₹') + Math.abs(Math.round(v)).toLocaleString('en-IN')
const sign = (v: number) => (v >= 0 ? '+' : '') + v.toFixed(1) + '%'
const tone = (a: string) => (a === 'sell' || a === 'trim' ? 'bg-rose-500/20 text-rose-200' : a === 'buy' || a === 'add' ? 'bg-emerald-500/20 text-emerald-200' : a === 'switch' ? 'bg-amber-500/20 text-amber-200' : 'bg-white/10 text-zinc-300')
const trendChip = (t: string) => <span className={cx('rounded-full px-1.5', t === 'up' ? 'bg-emerald-500/15 text-emerald-300' : t === 'down' ? 'bg-rose-500/15 text-rose-300' : 'bg-white/10 text-zinc-400')}>{t === 'up' ? '↗ uptrend' : t === 'down' ? '↘ downtrend' : '→ sideways'}</span>
const sigLabel = (g: Signal) => (g.into ? `switch → ${g.into}` : g.rule)

export default function Stocks() {
  const { user } = useUser()
  const { data, error, reload } = useApi<Data>(user.admin ? '/api/stocks' : null, 60000)
  const briefs = useApi<Brief[]>(user.admin ? '/api/stocks/briefs' : null, 60000)
  if (!user.admin) return <Navigate to="/" replace />
  const pnl = data ? data.total - data.invested : 0
  return (
    <div>
      <PageHeader title="Stocks" subtitle="Your analyst: runs at the times you set, says what to sell and buy, and shows how often each signal was right. Not financial advice." />
      {error && <p className="mb-4 text-sm text-rose-300">{error}</p>}
      {data && (
        <div className="mb-4 grid grid-cols-2 gap-3 lg:grid-cols-4">
          {[['Worth now', inr(data.total)], ['Invested', inr(data.invested)], ['Profit / loss', `${inr(pnl)} (${sign(data.invested ? (pnl / data.invested) * 100 : 0)})`]].map(([k, v]) => (
            <Card key={k} className="p-4"><div className="text-sm text-zinc-400">{k}</div><div className={cx('mt-1 text-lg font-semibold', k === 'Profit / loss' && (pnl >= 0 ? 'text-emerald-300' : 'text-rose-300'))}>{v}</div></Card>
          ))}
          <GoalTile data={data} reload={reload} />
        </div>
      )}
      <div className="grid gap-4 xl:grid-cols-2">
        <BriefCard data={data} briefs={briefs.data} reload={() => { reload(); briefs.reload() }} />
        <ChatCard data={data} reload={reload} />
        <HoldingsCard data={data} reload={reload} />
        <DipCard data={data} reload={reload} />
        <ScoreCard rules={data?.rules} />
        <SettingsCard data={data} reload={reload} />
      </div>
    </div>
  )
}

function VerdictRow({ v }: { v: Verdict }) {
  const word = { sell: 'Sell', trim: 'Sell', add: 'Buy', buy: 'Buy', hold: 'Hold' }[v.action] ?? v.action
  return (
    <li className="rounded-2xl bg-white/[0.04] p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <span className={cx('rounded-full px-2 py-0.5 text-sm font-semibold uppercase', tone(v.action))}>{v.action}</span>
        <b>{v.symbol}</b>
        {v.action === 'switch' && v.into ? <span className="text-zinc-300">Sell {v.qty} at about {inr(v.price)} ({inr(v.qty * v.price)}), buy {v.intoQty} {v.into} at about {inr(v.intoPrice ?? 0)}</span> : v.qty > 0 && <span className="text-zinc-300">{word} {v.qty} share{v.qty > 1 ? 's' : ''} at about {inr(v.price)} ({inr(v.qty * v.price)})</span>}
      </div>
      {v.why && <div className="mt-1 text-zinc-400">{v.why}</div>}
      {v.rule && (
        <div className="mt-1 text-sm text-zinc-400">
          Signal “{v.rule}”: right <b className="text-zinc-300">{v.n ? `${Math.round(v.rate)}%` : '?'}</b> of {v.n} past cases after 4 weeks (chance: {Math.round(v.base)}%)
          {v.liveN > 0 ? ` · your live record ${Math.round(v.liveRate)}% of ${v.liveN}` : ' · live record: none yet'}
        </div>
      )}
    </li>
  )
}

function BriefCard({ data, briefs, reload }: { data?: Data; briefs?: Brief[]; reload: () => void }) {
  const last = briefs?.[0]
  return (
    <Card className="p-6 xl:col-span-2">
      <div className="mb-3 flex items-center gap-2">
        <h2 className="flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><TrendingUp className="size-4" /></span>Latest brief</h2>
        <Button className="ml-auto" icon={<Play className="size-4" />} loading={data?.running} onClick={async () => { try { await api('/api/stocks/run', { method: 'POST', body: {} }); toast('Analysing… the brief appears in about a minute'); setTimeout(reload, 45000) } catch (e) { toast((e as Error).message, 'err') } }}>Run now</Button>
      </div>
      {!last ? (
        <Empty icon={<TrendingUp className="size-8" />} title="No brief yet">Add your holdings below, then press “Run now”. After that it runs by itself at {data?.times ?? 'the set times'}.</Empty>
      ) : (
        <div className="space-y-3">
          <div className="text-sm text-zinc-400">{new Date(last.at).toLocaleString()} · {last.slot === 'manual' ? 'run by hand' : `scheduled ${last.slot}`}{last.tokensIn > 0 && ` · ${last.tokensIn + last.tokensOut} tokens`}</div>
          {last.error && <p className="text-sm text-rose-300">{last.error}</p>}
          {last.summary && <p className="text-sm leading-relaxed text-zinc-200">{last.summary}</p>}
          <ul className="space-y-2">{last.verdicts?.map((v) => <VerdictRow key={v.symbol} v={v} />)}</ul>
        </div>
      )}
      {briefs && briefs.length > 1 && (
        <details className="mt-4 rounded-2xl bg-white/[0.04] p-3 text-sm">
          <summary className="cursor-pointer text-zinc-300">Earlier briefs ({briefs.length - 1})</summary>
          <div className="mt-3 max-h-96 space-y-3 overflow-auto">
            {briefs.slice(1).map((b) => (
              <div key={b.at} className="rounded-xl bg-black/20 p-3">
                <div className="text-sm text-zinc-400">{new Date(b.at).toLocaleString()} · {inr(b.total)}</div>
                {b.error ? <p className="text-rose-300">{b.error}</p> : <p className="text-zinc-300">{b.summary}</p>}
                <div className="mt-1 flex flex-wrap gap-1.5">{b.verdicts?.filter((v) => v.action !== 'hold').map((v) => <span key={v.symbol} className={cx('rounded-full px-2 py-0.5 text-xs', tone(v.action))}>{v.action} {v.qty || ''} {v.symbol}</span>)}</div>
              </div>
            ))}
          </div>
        </details>
      )}
    </Card>
  )
}

type Edit = { symbol: string; qty: string; avg: string }

function HoldingsCard({ data, reload }: { data?: Data; reload: () => void }) {
  const [rows, setRows] = useState<Edit[]>([])
  const [watch, setWatch] = useState('')
  const [busy, setBusy] = useState(false)
  const loaded = !!data
  // Refill only when the saved holdings change (the analyst applied changes); polls with the same holdings keep edits.
  const serverHold = JSON.stringify(data?.rows.filter((r) => r.held).map((r) => [r.symbol, r.qty, r.avg]) ?? null)
  useEffect(() => {
    if (!data) return
    setRows(data.rows.filter((r) => r.held).map((r) => ({ symbol: r.symbol, qty: String(r.qty), avg: String(r.avg) })))
  }, [serverHold]) // eslint-disable-line react-hooks/exhaustive-deps
  const serverWatch = data?.rows.filter((r) => !r.held).map((r) => r.symbol).join(', ') ?? ''
  useEffect(() => { if (loaded) setWatch(serverWatch) }, [serverWatch]) // eslint-disable-line react-hooks/exhaustive-deps -- the dip finder or prune button changed the list
  const losers = data?.rows.filter((r) => !r.held && !r.error && r.Trend === 'down') ?? []
  const prune = async () => {
    if (!losers.length) { toast('No watchlist stock is in a downtrend: nothing to remove'); return }
    if (!window.confirm(`Remove ${losers.map((r) => r.symbol).join(', ')} from the watchlist? They are in a downtrend, so the app would not switch into them.`)) return
    try {
      await api('/api/stocks/watch', { method: 'PUT', body: { symbols: data!.rows.filter((r) => !r.held && !losers.includes(r)).map((r) => r.symbol) } })
      toast(`Removed ${losers.length}`); reload()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  const set = (i: number, k: keyof Edit, v: string) => setRows(rows.map((r, j) => (j === i ? { ...r, [k]: v } : r)))
  const save = async () => {
    setBusy(true)
    try {
      await api('/api/stocks/holdings', { method: 'PUT', body: { holdings: rows.filter((r) => r.symbol.trim()).map((r) => ({ symbol: r.symbol, qty: Number(r.qty), avg: Number(r.avg) })) } })
      await api('/api/stocks/watch', { method: 'PUT', body: { symbols: watch.split(/[,\n]+/).map((x) => x.trim()).filter(Boolean) } })
      toast('Saved'); reload()
    } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false) }
  }
  const live = new Map((data?.rows ?? []).filter((r) => !r.held).concat((data?.rows ?? []).filter((r) => r.held)).map((r) => [r.symbol, r] as const)) // a holding's row wins if the symbol is also on the watchlist
  return (
    <Card className="p-4 sm:p-6">
      <h2 className="mb-1 font-semibold">Your holdings</h2>
      <p className="mb-3 text-sm text-zinc-400">NSE symbol or company name as in Groww (e.g. RELIANCE or Tata Motors; add .BO for BSE). Average buy price per share.</p>
      <div className="space-y-2">
        {rows.map((r, i) => {
          const x = live.get(r.symbol.trim().toUpperCase())
          return (
            <div key={i} className="rounded-2xl bg-white/[0.04] p-2">
              <div className="flex gap-2">
                <Input aria-label="Symbol" placeholder="SYMBOL" value={r.symbol} onChange={(e) => set(i, 'symbol', e.target.value.toUpperCase())} className="min-w-0 flex-[5]" />
                <Input aria-label="Quantity" placeholder="Qty" type="number" min={0} step="any" value={r.qty} onChange={(e) => set(i, 'qty', e.target.value)} className="min-w-0 flex-[2]" />
                <Input aria-label="Average buy price" placeholder="Avg ₹" type="number" min={0} step="any" value={r.avg} onChange={(e) => set(i, 'avg', e.target.value)} className="min-w-0 flex-[2]" />
                <IconButton label={`Remove ${r.symbol || 'row'}`} onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
              </div>
              {x && x.held && (x.error ? <div className="px-1 pt-1 text-sm text-rose-300">{x.error}</div> : (
                <div className="flex flex-wrap gap-x-3 px-1 pt-1 text-sm text-zinc-400">
                  <span>{inr(x.Price)} <span className={x.Chg1d >= 0 ? 'text-emerald-300' : 'text-rose-300'}>{sign(x.Chg1d)}</span></span>
                  <span>worth {inr(x.value)}</span>
                  <span className={x.gain >= 0 ? 'text-emerald-300' : 'text-rose-300'}>{sign(x.gain)}</span>
                  <span>{x.weight.toFixed(0)}% of portfolio</span>
                  {trendChip(x.Trend)}
                  {x.signals?.map((g) => <span key={g.rule} className={cx('rounded-full px-1.5', tone(g.action))}>{sigLabel(g)}</span>)}
                </div>
              ))}
            </div>
          )
        })}
      </div>
      <Button className="mt-2" icon={<Plus className="size-4" />} onClick={() => setRows([...rows, { symbol: '', qty: '', avg: '' }])}>Add stock</Button>
      <label className="mt-4 block text-sm text-zinc-400">Watchlist: stocks you would consider buying (symbols or names, comma separated)
        <textarea value={watch} onChange={(e) => setWatch(e.target.value.toUpperCase())} rows={2} className="mt-1 w-full rounded-2xl border border-white/10 bg-white/[0.04] p-3 text-sm text-zinc-100 outline-none focus:border-violet-400/60" />
      </label>
      <div className="mt-1 flex flex-wrap gap-1.5 text-sm">
        {data?.rows.filter((r) => !r.held).map((r) => <span key={r.symbol} className="rounded-full bg-white/10 px-2 py-0.5 text-zinc-300">{r.symbol} {r.error ? '⚠' : `${inr(r.Price)} ${r.Trend === 'up' ? '↗' : r.Trend === 'down' ? '↘' : '→'} ${sign(r.Chg3m)} 3m`} {r.signals?.map((g) => g.rule).join(', ')}</span>)}
      </div>
      <div className="mt-3 flex flex-wrap gap-2">
        <Button variant="primary" icon={<Save className="size-4" />} loading={busy} onClick={save}>Save holdings and watchlist</Button>
        <Button icon={<Trash2 className="size-4" />} onClick={prune}>Remove downtrend stocks{losers.length > 0 && ` (${losers.length})`}</Button>
      </div>
      <p className="mt-2 text-sm text-zinc-400">“Remove downtrend stocks” drops watchlist stocks trading below their 50- and 200-day averages: the switch signal only ever moves money into uptrending stocks, so these are the least likely to earn you anything.</p>
    </Card>
  )
}

function ScoreCard({ rules }: { rules?: Rule[] }) {
  return (
    <Card className="p-6">
      <h2 className="mb-1 font-semibold">How often each signal was right</h2>
      <p className="mb-3 text-sm text-zinc-400">Judged 4 weeks after the signal. “Past” replays the last two years of your stocks; “live” counts this app's own verdicts. A signal is only worth following when it beats chance.</p>
      <ul className="space-y-2 text-sm">
        {rules?.map((r) => (
          <li key={r.rule} className="rounded-2xl bg-white/[0.04] p-3">
            <div className="flex items-center gap-2"><span className={cx('rounded-full px-2 py-0.5 text-xs uppercase', tone(r.action))}>{r.action}</span><b>{r.rule}</b>
              {r.n > 0 && <span className={cx('ml-auto text-sm', r.rate > r.base + 3 ? 'text-emerald-300' : 'text-zinc-400')}>{Math.round(r.rate)}% vs {Math.round(r.base)}% chance</span>}
            </div>
            <div className="mt-1 text-sm text-zinc-400">{r.desc} · past: {r.n ? `${r.n} cases` : 'not testable (depends on your holding)'} · live: {r.liveN ? `${r.liveHits}/${r.liveN} right` : 'none judged yet'}</div>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function SettingsCard({ data, reload }: { data?: Data; reload: () => void }) {
  const [f, setF] = useState({ times: '', model: 'haiku', effort: 'off', target: '' })
  const us1 = useUS1()
  const mini = useUS1(true, '/api/localai/mini')
  useEffect(() => { if (data) setF({ times: data.times, model: data.model, effort: data.effort, target: data.target }) }, [data?.times, data?.model, data?.effort, data?.target]) // eslint-disable-line react-hooks/exhaustive-deps
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    try { await api('/api/stocks/settings', { method: 'PUT', body: f }); toast('Settings saved'); reload() } catch (err) { toast((err as Error).message, 'err') }
  }
  return (
    <Card className="p-6">
      <h2 className="mb-3 font-semibold">Settings</h2>
      <form onSubmit={save} className="space-y-3">
        <label className="block text-sm text-zinc-400">Run at (24-hour, comma separated)<Input value={f.times} onChange={(e) => setF({ ...f, times: e.target.value })} placeholder="07:00, 23:30" /></label>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="block text-sm text-zinc-400">Model
            <select value={f.model} onChange={(e) => setF({ ...f, model: e.target.value })} className="mt-1 h-10 w-full rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
              <option value="haiku">Haiku (cheapest)</option><option value="sonnet">Sonnet (more careful)</option><option value="opus">Opus (most careful, uses the most of your limit)</option>
              <option value="us-1" disabled={us1 !== 'ok' && data?.model !== 'us-1'}>UniSense-1 (free, on your PC{us1 === 'ok' ? '' : ': offline'})</option>
              <option value="us-1-mini" disabled={mini !== 'ok' && data?.model !== 'us-1-mini'}>US-1 Mini (free, on this phone{mini === 'ok' ? '' : mini === 'disabled' ? ': switched off in Settings' : mini === 'none' ? ': not installed' : ': not running'})</option>
            </select>
            {f.model === 'us-1' && <span className="mt-1 block text-xs text-zinc-500">Slow (minutes per answer) and can't search the web. If your PC is off when a brief runs, Haiku answers instead.</span>}
            {f.model === 'us-1-mini' && <span className="mt-1 block text-xs text-zinc-500">Runs on this phone, so no PC is needed, but it is small and slow and can't search the web. If it isn't running when a brief runs, Haiku answers instead.</span>}
          </label>
          <label className="block text-sm text-zinc-400">Effort
            <select value={f.effort} onChange={(e) => setF({ ...f, effort: e.target.value })} className="mt-1 h-10 w-full rounded-2xl border border-white/10 bg-zinc-900 px-3 text-sm text-zinc-100">
              <option value="off">Off: no thinking (cheapest)</option>
              {['low', 'medium', 'high', 'xhigh', 'max'].map((e) => <option key={e} value={e}>{e === 'xhigh' ? 'Extra high' : e[0].toUpperCase() + e.slice(1)}</option>)}
            </select>
          </label>
          <label className="block text-sm text-zinc-400 sm:col-span-2">Monthly goal (₹)<Input type="number" min={0} value={f.target} onChange={(e) => setF({ ...f, target: e.target.value })} /></label>
        </div>
        <Button type="submit" variant="primary">Save</Button>
      </form>
      {data && <p className="mt-4 text-sm text-zinc-400">Claude use, last 30 days: {data.usage.calls} briefs · {Math.round((data.usage.input + data.usage.output) / 1000)}K tokens. A run with no new closing prices, or with no signal, does not call Claude at all. Higher effort and bigger models give more careful answers but use more of your Claude limit.{data.lastError && <span className="block text-rose-300">Last problem: {data.lastError}</span>}</p>}
    </Card>
  )
}

// The monthly goal, edited in place: tap the amount, type, Enter or tap away to save, Escape to cancel.
function GoalTile({ data, reload }: { data: Data; reload: () => void }) {
  const [edit, setEdit] = useState<string | null>(null)
  const save = async () => {
    if (edit === null) return
    const v = edit.trim()
    setEdit(null)
    if (v === data.target) return
    try {
      await api('/api/stocks/settings', { method: 'PUT', body: { times: data.times, model: data.model, effort: data.effort, target: v } })
      toast('Monthly goal saved'); reload()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <Card className="p-4">
      <div className="flex items-center text-sm text-zinc-400">Monthly goal{edit === null && <Pencil className="ml-auto size-3.5" aria-hidden />}</div>
      {edit === null ? (
        <button type="button" onClick={() => setEdit(data.target)} aria-label={`Monthly goal ${inr(Number(data.target))}, tap to edit`} className="mt-1 cursor-pointer text-left text-lg font-semibold hover:text-violet-200">{inr(Number(data.target))}</button>
      ) : (
        <div className="mt-1 flex items-center gap-1 text-lg font-semibold">₹
          <input autoFocus type="number" min={0} inputMode="numeric" aria-label="Monthly goal in rupees" value={edit} onChange={(e) => setEdit(e.target.value)} onBlur={save}
            onKeyDown={(e) => { if (e.key === 'Enter') e.currentTarget.blur(); if (e.key === 'Escape') setEdit(null) }}
            className="w-full min-w-0 rounded-lg border border-violet-400/60 bg-white/[0.04] px-2 py-0.5 outline-none" />
        </div>
      )}
    </Card>
  )
}

// Manual only: scans ~100 large NSE stocks for "rose, then fell" and has Claude read the news (web search) to pick 3.
function DipCard({ data, reload }: { data?: Data; reload: () => void }) {
  const d = data?.dips
  const busy = !!data?.dipRunning
  useEffect(() => { if (!busy) return; const t = setInterval(reload, 15000); return () => clearInterval(t) }, [busy]) // eslint-disable-line react-hooks/exhaustive-deps
  const start = async () => {
    try { await api('/api/stocks/dips', { method: 'POST', body: {} }); toast('Searching… takes a few minutes'); reload() } catch (e) { toast((e as Error).message, 'err') }
  }
  const meets = d && d.stats.n > 0 && d.stats.up3m >= 70
  const watched = new Set(data?.rows.map((r) => r.symbol))
  const fresh = d?.picks.filter((p) => !watched.has(p.symbol)) ?? []
  const addPicks = async () => {
    try {
      await api('/api/stocks/watch', { method: 'PUT', body: { symbols: [...(data?.rows.filter((r) => !r.held).map((r) => r.symbol) ?? []), ...fresh.map((p) => p.symbol)] } })
      toast(`Added ${fresh.map((p) => p.symbol).join(', ')} to the watchlist`); reload()
    } catch (e) { toast((e as Error).message, 'err') }
  }
  return (
    <Card className="p-6 xl:col-span-2">
      <div className="mb-1 flex items-center gap-2">
        <h2 className="font-semibold">Dip finder</h2>
        <Button className="ml-auto" variant="primary" icon={<Search className="size-4" />} loading={busy} onClick={start}>Find 3 dip buys</Button>
      </div>
      <p className="mb-3 text-sm text-zinc-400">Looks at about 100 large NSE stocks (not yours or your watchlist) that rose 20%+ in a year, then fell 15%+ from a recent high. Claude searches the news for why each fell and picks up to 3 that look temporary. Uses many tokens (web searches): run it by hand only.</p>
      {busy && <p className="text-sm text-zinc-400">Searching… checking prices, then reading the news. This takes a few minutes.</p>}
      {!busy && d && (
        <div className="space-y-3">
          <div className="text-sm text-zinc-400">{new Date(d.at).toLocaleString()} · {d.scanned} stocks checked · {d.candidates} fit the pattern{d.tokensIn > 0 && ` · ${d.tokensIn + d.tokensOut} tokens`}</div>
          {d.error && <p className="text-sm text-rose-300">{d.error}</p>}
          {d.stats.n > 0 && (
            <p className={cx('rounded-2xl p-3 text-sm', meets ? 'bg-emerald-500/10 text-emerald-200' : 'bg-amber-500/10 text-amber-200')}>
              Measured: in the last two years this pattern was higher 3 months later in <b>{Math.round(d.stats.up3m)}%</b> of {d.stats.n} cases (4 weeks later: {Math.round(d.stats.up4w)}%; any stock, 3 months: {Math.round(d.stats.base3m)}%).
              {meets ? ' That meets your 70% bar.' : ' That is below your 70% bar: treat these as ideas to research, not likely winners.'}
            </p>
          )}
          {d.summary && <p className="text-sm text-zinc-200">{d.summary}</p>}
          <ul className="space-y-2">
            {d.picks.map((p) => (
              <li key={p.symbol} className="rounded-2xl bg-white/[0.04] p-3 text-sm">
                <div className="flex flex-wrap items-center gap-2"><span className={cx('rounded-full px-2 py-0.5 text-sm font-semibold uppercase', tone('buy'))}>idea</span><b>{p.symbol}</b>
                  <span className="text-zinc-300">{inr(p.price)}, {Math.abs(p.drop).toFixed(0)}% below its high of {inr(p.high)}</span></div>
                {p.why && <div className="mt-1 text-zinc-400">{p.why}</div>}
                {p.risk && <div className="mt-1 text-sm text-rose-300/80">Risk: {p.risk}</div>}
              </li>
            ))}
          </ul>
          {d.picks.length > 0 && (fresh.length > 0
            ? <Button icon={<Plus className="size-4" />} onClick={addPicks}>Add {fresh.length === d.picks.length ? (fresh.length === 1 ? 'it' : `all ${fresh.length}`) : fresh.map((p) => p.symbol).join(', ')} to my watchlist</Button>
            : <p className="text-sm text-zinc-400">All picks are on your watchlist.</p>)}
        </div>
      )}
    </Card>
  )
}

const actionText = (a: Action) => ({
  watch_add: `Add ${a.symbol} to the watchlist`,
  watch_remove: `Remove ${a.symbol} from the watchlist`,
  holding_set: `Holding ${a.symbol}: ${a.qty} share${a.qty === 1 ? '' : 's'} at ${inr(a.avg ?? 0)} average`,
  holding_remove: `Remove holding ${a.symbol}`,
  set_goal: `Set the monthly goal to ${inr(Number(a.value))}`,
  set_times: `Run briefs at ${a.value}`,
  run_brief: 'Run a brief now',
  find_dips: 'Start the dip finder (uses many tokens)',
}[a.op] ?? a.op)

// The changes one answer proposes. Nothing changes until Apply; the server applies all of them or none.
function Proposed({ c, onDone }: { c: Chat; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const decide = async (apply: boolean) => {
    setBusy(true)
    try { await api('/api/stocks/ask/apply', { body: { at: c.at, apply } }); toast(apply ? 'Changes applied' : 'Dismissed') } catch (e) { toast((e as Error).message, 'err') } finally { setBusy(false); onDone() }
  }
  return (
    <div className="mt-2 rounded-xl bg-black/20 p-3">
      <div className="mb-1 text-zinc-400">{c.status === 'applied' ? 'Applied:' : c.status === 'dismissed' ? 'Dismissed:' : 'Proposed changes:'}</div>
      <ul className="space-y-0.5 text-zinc-200">{c.actions!.map((a, i) => <li key={i}>• {actionText(a)}</li>)}</ul>
      {c.applyErr && <p className="mt-1 text-rose-300">Not applied: {c.applyErr}</p>}
      {!c.status && (
        <div className="mt-2 flex gap-2">
          <Button variant="primary" icon={<Check className="size-4" />} loading={busy} onClick={() => decide(true)}>Apply</Button>
          <Button icon={<X className="size-4" />} disabled={busy} onClick={() => decide(false)}>Dismiss</Button>
        </div>
      )}
    </div>
  )
}

// Ask Claude about the portfolio, optionally with screenshots. Older questions fold up; tap one to read its answer.
function ChatCard({ data, reload }: { data?: Data; reload: () => void }) {
  const [q, setQ] = useState('')
  const [imgs, setImgs] = useState<{ type: string; data: string; url: string }[]>([])
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState('') // asked here, before the next poll shows the server working on it
  const asking = data?.asking || sent
  const shown = data?.chat ?? []
  useEffect(() => { // the answer is written on the server; look for it often until it lands
    if (!asking) return
    const t = setInterval(reload, 10000)
    return () => clearInterval(t)
  }, [asking, reload])
  useEffect(() => { if (data && !data.asking) setSent('') }, [data])
  const add = async (files: FileList | File[]) => {
    const list = [...files].filter((f) => f.type.startsWith('image/'))
    if (imgs.length + list.length > 4) toast('At most 4 screenshots per question', 'err')
    try { const got = await Promise.all(list.slice(0, 4 - imgs.length).map((f) => shrink(f, 8000))); setImgs((p) => [...p, ...got].slice(0, 4)) } catch (e) { toast((e as Error).message, 'err') }
  }
  const send = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!q.trim()) return
    setBusy(true)
    try {
      await api('/api/stocks/ask', { body: { q, images: imgs.map(({ type, data }) => ({ type, data })) } })
      setSent(q); setQ(''); setImgs([]); reload()
    } catch (err) { toast((err as Error).message, 'err') } finally { setBusy(false) }
  }
  const clear = async () => { try { await api('/api/stocks/ask', { method: 'DELETE' }); reload() } catch (err) { toast((err as Error).message, 'err') } }
  const newest = shown[shown.length - 1]?.at
  return (
    <Card className="p-4 sm:p-6 xl:col-span-2">
      <div className="mb-1 flex items-center gap-2">
        <h2 className="flex items-center gap-2 font-semibold"><span className="rounded-xl bg-violet-500/15 p-1.5 text-violet-300"><MessageSquare className="size-4" /></span>Ask the analyst</h2>
        {shown.length > 0 && <Button className="ml-auto" onClick={clear}>Clear</Button>}
      </div>
      <p className="mb-3 text-sm text-zinc-400">Ask about your holdings, watchlist or the latest brief, or attach screenshots (e.g. from Groww) and say what to do: “shortlist good ones and add them to my watchlist”, “update my holdings from this”. Changes it proposes wait for you to tap Apply. Each question uses about 2–3K tokens, more with screenshots.</p>
      <form onSubmit={send} className="space-y-2">
        <div className="flex gap-2">
          <Input value={q} onChange={(e) => setQ(e.target.value)} onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); add(e.clipboardData.files) } }} placeholder="Ask a question… (you can paste a screenshot)" maxLength={1000} className="min-w-0 flex-1" aria-label="Question for the analyst" />
          <label className={cx('inline-flex h-10 shrink-0 cursor-pointer items-center justify-center rounded-2xl border border-white/[0.08] bg-white/[0.06] px-3 hover:bg-white/[0.12]', imgs.length >= 4 && 'pointer-events-none opacity-50')} title="Attach screenshots (up to 4)">
            <ImagePlus className="size-4" /><span className="sr-only">Attach screenshots</span>
            <input type="file" accept="image/*" multiple className="hidden" onChange={(e) => { if (e.target.files) add(e.target.files); e.target.value = '' }} />
          </label>
          <Button type="submit" variant="primary" icon={<Send className="size-4" />} loading={busy} disabled={!!asking}>Ask</Button>
        </div>
        {imgs.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {imgs.map((im, i) => (
              <div key={i} className="relative">
                <img src={im.url} alt={`Screenshot ${i + 1}`} className="h-16 w-16 rounded-xl object-cover" />
                <button type="button" aria-label={`Remove screenshot ${i + 1}`} onClick={() => setImgs(imgs.filter((_, j) => j !== i))} className="absolute -right-1.5 -top-1.5 grid size-5 cursor-pointer place-items-center rounded-full bg-zinc-800 text-zinc-200 hover:bg-rose-500"><X className="size-3" /></button>
              </div>
            ))}
          </div>
        )}
      </form>
      {asking && <p className="mt-3 flex items-center gap-2 text-sm text-zinc-400"><Spinner className="size-4 shrink-0" />Thinking about “{asking}”… with screenshots or deep thinking this can take several minutes. You can leave the page; the answer appears here.</p>}
      <div className="mt-3 space-y-2">
        {[...shown].reverse().map((c) => (
          <details key={c.at} open={c.at === newest} className="group rounded-2xl bg-white/[0.04] p-3 text-sm">
            <summary className="flex cursor-pointer list-none items-start gap-2 font-medium text-zinc-200">
              <span className="text-zinc-500 transition-transform group-open:rotate-90">›</span>
              <span className="min-w-0 flex-1">{c.q}</span>
              {!!c.images && <span className="shrink-0 text-xs text-zinc-500">{c.images} 📷</span>}
              {c.actions?.length && !c.status ? <span className="shrink-0 rounded-full bg-amber-500/20 px-2 text-xs text-amber-200">changes to review</span> : null}
            </summary>
            {c.error ? <div className="mt-2 text-rose-300">Couldn’t answer: {c.error}</div> : <div className="mt-2 whitespace-pre-wrap leading-relaxed text-zinc-300">{c.a}</div>}
            {!!c.actions?.length && <Proposed c={c} onDone={reload} />}
            <div className="mt-1 text-sm text-zinc-400">{new Date(c.at).toLocaleString()} · {c.tokensIn + c.tokensOut} tokens</div>
          </details>
        ))}
      </div>
    </Card>
  )
}
