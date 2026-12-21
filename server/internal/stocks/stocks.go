// Package stocks is a personal stock analyst. Go fetches daily prices, computes indicators and plain rule signals,
// and measures how often each rule was right (backtest + live scorecard). Claude only reads a compact table at the
// scheduled times and turns the signals into explicit verdicts with share counts. Not financial advice.
package stocks

import (
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
	"m30cloud/internal/localai"
	"m30cloud/internal/usage"
)

type Service struct {
	DB            *sql.DB
	Work          string // empty folder the Claude CLI runs in (no project files get picked up)
	JobHunterDir  string // its .env holds CLAUDE_CODE_OAUTH_TOKEN; read on every call, so a renewed token needs no restart
	US1           string // UniSense-1 (llama-server on the owner's PC); used when the model setting is "us-1"
	Mini, MiniKey string // US-1 Mini on this phone, used when the setting is "us-1-mini"
	US1Dir        string // UniSense-1's learned instructions and the example tasks kept to improve them

	mu         sync.Mutex
	running    bool
	dipRunning bool
	asking     string // the analyst question being answered now, if any
	lastErr    string
	cache      map[string]cached
	stats      map[string]Stat
	client     http.Client
}

type cached struct {
	s  Series
	at time.Time
}

var defaults = map[string]string{"stocks_times": "07:00,23:30", "stocks_model": "haiku", "stocks_target": "5000", "stocks_effort": "off", "stocks_dips": "null", "stocks_chat": "[]"}

func (s *Service) setting(k string) string {
	var v string
	if s.DB.QueryRow(`SELECT value FROM settings WHERE key=?`, k).Scan(&v) != nil {
		return defaults[k]
	}
	return v
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	admin := func(h http.HandlerFunc) http.Handler {
		return req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.FromContext(r.Context()).Admin {
				httpx.Error(w, http.StatusForbidden, "admins only")
				return
			}
			h(w, r)
		}))
	}
	mux.Handle("GET /api/stocks", admin(s.get))
	mux.Handle("PUT /api/stocks/holdings", admin(s.putHoldings))
	mux.Handle("PUT /api/stocks/watch", admin(s.putWatch))
	mux.Handle("PUT /api/stocks/settings", admin(s.putSettings))
	mux.Handle("POST /api/stocks/run", admin(s.runNow))
	mux.Handle("POST /api/stocks/dips", admin(s.dipsNow))
	mux.Handle("POST /api/stocks/ask", admin(s.chat))
	mux.Handle("DELETE /api/stocks/ask", admin(s.clearChat))
	mux.Handle("POST /api/stocks/ask/apply", admin(s.applyChat))
	mux.Handle("GET /api/stocks/briefs", admin(s.briefs))
}

// ---------- prices ----------

// series returns cached prices younger than 15 minutes, else fetches them.
func (s *Service) series(ctx context.Context, sym string) (Series, error) {
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	c, ok := s.cache[sym]
	s.mu.Unlock()
	if ok && time.Since(c.at) < 15*time.Minute {
		return c.s, nil
	}
	if s.client.Timeout == 0 {
		s.client.Timeout = 20 * time.Second
	}
	ser, err := fetchSeries(ctx, &s.client, sym)
	if err != nil {
		return Series{}, err
	}
	s.mu.Lock()
	s.cache[sym] = cached{ser, time.Now()}
	s.mu.Unlock()
	return ser, nil
}

// ---------- portfolio ----------

type Holding struct {
	Symbol string  `json:"symbol"`
	Qty    float64 `json:"qty"`
	Avg    float64 `json:"avg"`
}

type Row struct {
	Holding
	Metrics
	Value  float64  `json:"value"`
	Gain   float64  `json:"gain"`   // percent on the average buy price
	Weight float64  `json:"weight"` // percent of the portfolio
	Held   bool     `json:"held"`
	Error  string   `json:"error,omitempty"`
	Sig    []Signal `json:"signals"`
}

// Busy says whether a brief, the dip finder or an analyst answer is being worked on.
func (s *Service) Busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running || s.dipRunning || s.asking != ""
}

func (s *Service) holdings() ([]Holding, []string, error) {
	var hs []Holding
	rows, err := s.DB.Query(`SELECT symbol, qty, avg FROM stock_holdings ORDER BY symbol`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var h Holding
		_ = rows.Scan(&h.Symbol, &h.Qty, &h.Avg)
		hs = append(hs, h)
	}
	rows.Close()
	var ws []string
	rows, err = s.DB.Query(`SELECT symbol FROM stock_watch ORDER BY symbol`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var w string
		_ = rows.Scan(&w)
		ws = append(ws, w)
	}
	rows.Close()
	return hs, ws, nil
}

// notHeld drops the watchlist symbols that are also holdings. A stock in both lists would show up as two rows with
// one symbol, and the page (which finds a holding's row by symbol) could pick the watchlist one and show no data.
func notHeld(hs []Holding, ws []string) []string {
	held := map[string]bool{}
	for _, h := range hs {
		held[h.Symbol] = true
	}
	var out []string
	for _, w := range ws {
		if !held[w] {
			out = append(out, w)
		}
	}
	return out
}

// table prices every holding and watchlist stock, with weights and today's signals.
func (s *Service) table(ctx context.Context) (rows []Row, all []Series, total float64, err error) {
	hs, ws, err := s.holdings()
	if err != nil {
		return nil, nil, 0, err
	}
	for _, h := range hs {
		r := Row{Holding: h, Held: true}
		if ser, e := s.series(ctx, h.Symbol); e != nil {
			r.Error = e.Error()
		} else {
			r.Metrics = metrics(ser)
			r.Value = h.Qty * r.Price
			r.Gain = pct(r.Price, h.Avg)
			total += r.Value
			all = append(all, ser)
		}
		rows = append(rows, r)
	}
	for _, w := range notHeld(hs, ws) {
		r := Row{Holding: Holding{Symbol: w}}
		if ser, e := s.series(ctx, w); e != nil {
			r.Error = e.Error()
		} else {
			r.Metrics = metrics(ser)
			all = append(all, ser)
		}
		rows = append(rows, r)
	}
	for i := range rows {
		r := &rows[i]
		if r.Error != "" {
			continue
		}
		if r.Held && total > 0 {
			r.Weight = r.Value / total * 100
		}
		ser, _ := s.series(ctx, r.Symbol) // cached just above
		r.Sig = signals(r.Symbol, ser, r.Held, r.Gain, r.Weight)
	}
	for _, g := range switches(rows) {
		for i := range rows {
			if rows[i].Held && rows[i].Symbol == g.Symbol {
				rows[i].Sig = append(rows[i].Sig, g)
			}
		}
	}
	return rows, all, total, nil
}

// ---------- API ----------

var symRe = regexp.MustCompile(`^[A-Z0-9&_-]{1,20}(\.NS|\.BO)?$`)

// resolve turns what the user typed, an NSE symbol or a company name as Groww shows it, into a symbol with prices.
func (s *Service) resolve(ctx context.Context, typed string) (string, error) {
	if sym := cleanSym(typed); symRe.MatchString(sym) {
		if _, err := s.series(ctx, sym); err == nil {
			return sym, nil
		}
	}
	if s.client.Timeout == 0 {
		s.client.Timeout = 20 * time.Second
	}
	var found string
	for try := 0; try < 2 && found == ""; try++ { // Yahoo sometimes refuses a burst of requests: one retry
		if try > 0 {
			time.Sleep(time.Second)
		}
		found, _ = searchSymbol(ctx, &s.client, typed)
	}
	if found == "" {
		return "", fmt.Errorf("%q not found on NSE or BSE. Try the symbol shown on the stock's page in Groww (e.g. RELIANCE)", strings.TrimSpace(typed))
	}
	if _, err := s.series(ctx, found); err != nil {
		return "", fmt.Errorf("%q is %s, but its prices could not be loaded (%v); try saving again in a minute", strings.TrimSpace(typed), cleanSym(found), err)
	}
	return cleanSym(found), nil
}

func cleanSym(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if strings.HasSuffix(s, ".NS") {
		s = strings.TrimSuffix(s, ".NS")
	}
	return s
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	rows, all, total, err := s.table(r.Context())
	if err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	var invested float64
	for _, x := range rows {
		if x.Held && x.Error == "" {
			invested += x.Qty * x.Avg
		}
	}
	s.mu.Lock()
	have := s.stats != nil
	s.mu.Unlock()
	if !have && len(all) > 0 {
		bt := backtest(all)
		bt["switch"] = s.switchStat(r.Context(), rows) // fetches prices: must run without s.mu held
		s.mu.Lock()
		s.stats = bt
		s.mu.Unlock()
	}
	s.mu.Lock()
	running, lastErr, stats, dipRunning, asking := s.running, s.lastErr, s.stats, s.dipRunning, s.asking
	s.mu.Unlock()
	if rows == nil {
		rows = []Row{}
	}
	httpx.JSON(w, 200, map[string]any{
		"rows": rows, "total": total, "invested": invested, "running": running, "lastError": lastErr,
		"times": s.setting("stocks_times"), "model": s.setting("stocks_model"), "effort": s.setting("stocks_effort"), "target": s.setting("stocks_target"),
		"rules": s.ruleStats(stats), "usage": s.usage(), "dips": json.RawMessage(s.setting("stocks_dips")), "chat": json.RawMessage(s.setting("stocks_chat")), "dipRunning": dipRunning, "asking": asking,
	})
}

func (s *Service) putHoldings(w http.ResponseWriter, r *http.Request) {
	var in struct{ Holdings []Holding }
	if !httpx.Read(w, r, &in) {
		return
	}
	if len(in.Holdings) > 50 {
		httpx.Error(w, 400, "at most 50 holdings")
		return
	}
	seen := map[string]bool{}
	for i := range in.Holdings {
		h := &in.Holdings[i]
		sym, err := s.resolve(r.Context(), h.Symbol)
		if err != nil {
			httpx.Error(w, 400, err.Error())
			return
		}
		if seen[sym] {
			httpx.Error(w, 400, fmt.Sprintf("%s is in the list twice", sym))
			return
		}
		h.Symbol = sym
		if h.Qty <= 0 || h.Qty > 1e7 || h.Avg < 0 || h.Avg > 1e7 || math.IsNaN(h.Qty+h.Avg) {
			httpx.Error(w, 400, h.Symbol+": quantity must be above 0 and the buy price 0 or more")
			return
		}
		seen[h.Symbol] = true
	}
	if err := s.writeHoldings(in.Holdings); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeHoldings replaces all holdings; callers have resolved and checked them.
func (s *Service) writeHoldings(hs []Holding) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _ = tx.Exec(`DELETE FROM stock_holdings`)
	for _, h := range hs {
		if _, err := tx.Exec(`INSERT INTO stock_holdings(symbol, qty, avg) VALUES(?,?,?)`, h.Symbol, h.Qty, h.Avg); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) putWatch(w http.ResponseWriter, r *http.Request) {
	var in struct{ Symbols []string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if len(in.Symbols) > 30 {
		httpx.Error(w, 400, "at most 30 watchlist stocks")
		return
	}
	var clean []string
	for _, x := range in.Symbols {
		if strings.TrimSpace(x) == "" {
			continue
		}
		sym, err := s.resolve(r.Context(), x)
		if err != nil {
			httpx.Error(w, 400, err.Error())
			return
		}
		clean = append(clean, sym)
	}
	if err := s.writeWatch(clean); err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeWatch replaces the watchlist with resolved symbols.
func (s *Service) writeWatch(syms []string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _ = tx.Exec(`DELETE FROM stock_watch`)
	for _, x := range syms {
		_, _ = tx.Exec(`INSERT OR IGNORE INTO stock_watch(symbol) VALUES(?)`, x)
	}
	return tx.Commit()
}

var timeRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// cleanTimes checks "07:00, 23:30" (1 to 4 times) and returns it tidied.
func cleanTimes(in string) (string, error) {
	var ts []string
	for _, t := range strings.Split(in, ",") {
		if t = strings.TrimSpace(t); t != "" {
			if !timeRe.MatchString(t) {
				return "", fmt.Errorf("time %q: use 24-hour HH:MM, e.g. 07:00", t)
			}
			ts = append(ts, t)
		}
	}
	if len(ts) == 0 || len(ts) > 4 {
		return "", errors.New("give 1 to 4 run times")
	}
	return strings.Join(ts, ","), nil
}

func validTarget(t string) bool {
	n, err := strconv.Atoi(t)
	return err == nil && n >= 0 && n <= 10_000_000
}

func (s *Service) putSetting(k, v string) error {
	_, err := s.DB.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, k, v)
	return err
}

func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct{ Times, Model, Effort, Target string }
	if !httpx.Read(w, r, &in) {
		return
	}
	times, err := cleanTimes(in.Times)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	if !models[in.Model] {
		httpx.Error(w, 400, "model must be haiku, sonnet, opus, us-1 or us-1-mini")
		return
	}
	if ep, local := localai.Pick(in.Model, s.US1, s.Mini, s.MiniKey); local && in.Model != s.setting("stocks_model") && !ep.Up(r.Context()) {
		if in.Model == localai.MiniModel {
			httpx.Error(w, http.StatusConflict, "US-1 Mini is not running: switch it on in Settings first")
		} else {
			httpx.Error(w, http.StatusConflict, "UniSense-1 is offline: start it on your PC first")
		}
		return
	}
	if in.Effort == "" {
		in.Effort = "off" // older page without the effort picker
	}
	if !efforts[in.Effort] {
		httpx.Error(w, 400, "effort must be off, low, medium, high, xhigh or max")
		return
	}
	if !validTarget(in.Target) {
		httpx.Error(w, 400, "monthly target must be a whole number of rupees")
		return
	}
	for k, v := range map[string]string{"stocks_times": times, "stocks_model": in.Model, "stocks_effort": in.Effort, "stocks_target": in.Target} {
		if err := s.putSetting(k, v); err != nil {
			httpx.Error(w, 500, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) runNow(w http.ResponseWriter, _ *http.Request) {
	go s.run(context.Background(), "manual")
	w.WriteHeader(http.StatusAccepted)
}

func (s *Service) briefs(w http.ResponseWriter, _ *http.Request) {
	rows, err := s.DB.Query(`SELECT body FROM stock_briefs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		httpx.Error(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var b string
		_ = rows.Scan(&b)
		out = append(out, json.RawMessage(b))
	}
	httpx.JSON(w, 200, out)
}

// ---------- scorecard ----------

type RuleView struct {
	Stat
	LiveN    int     `json:"liveN"`
	LiveHits int     `json:"liveHits"`
	LiveRate float64 `json:"liveRate"`
}

// ruleStats joins the backtest with the live record of past verdicts judged 4 weeks later.
func (s *Service) ruleStats(bt map[string]Stat) []RuleView {
	live := map[string][2]int{}
	if rows, err := s.DB.Query(`SELECT rule, action, ret4w FROM stock_calls WHERE ret4w IS NOT NULL`); err == nil {
		for rows.Next() {
			var rl, a string
			var ret float64
			_ = rows.Scan(&rl, &a, &ret)
			v := live[rl]
			v[0]++
			if (ret < 0) == bearish(a) {
				v[1]++
			}
			live[rl] = v
		}
		rows.Close()
	}
	var out []RuleView
	for _, r := range append(append(append([]rule{}, priceRules...), holdingRules...), switchRule) {
		v := RuleView{Stat: bt[r.Name]}
		v.Rule, v.Action, v.Desc = r.Name, r.Action, r.Desc
		l := live[r.Name]
		v.LiveN, v.LiveHits = l[0], l[1]
		if l[0] > 0 {
			v.LiveRate = float64(l[1]) / float64(l[0]) * 100
		}
		out = append(out, v)
	}
	return out
}

// score fills in how past verdicts did 1 and 4 weeks later.
func (s *Service) score(ctx context.Context) {
	type call struct {
		id           int64
		into         string
		intoPrice    float64
		at           int64
		sym          string
		price        float64
		need1, need4 bool
	}
	var calls []call
	rows, err := s.DB.Query(`SELECT id, at, symbol, price, into_sym, into_price, ret1w IS NULL, ret4w IS NULL FROM stock_calls WHERE ret4w IS NULL`)
	if err != nil {
		return
	}
	for rows.Next() {
		var c call
		_ = rows.Scan(&c.id, &c.at, &c.sym, &c.price, &c.into, &c.intoPrice, &c.need1, &c.need4)
		calls = append(calls, c)
	}
	rows.Close()
	for _, c := range calls {
		ser, err := s.series(ctx, c.sym)
		if err != nil || c.price == 0 {
			continue
		}
		// ret is the stock's return; for a switch it is the bought stock's return minus the sold one's.
		ret := func(days int64) (float64, bool) {
			p, ok := closeAfter(ser, c.at+days*86400)
			if !ok || c.into == "" {
				return pct(p, c.price), ok
			}
			w, err := s.series(ctx, c.into)
			if err != nil || c.intoPrice == 0 {
				return 0, false
			}
			q, ok := closeAfter(w, c.at+days*86400)
			return pct(q, c.intoPrice) - pct(p, c.price), ok
		}
		if v, ok := ret(7); ok && c.need1 {
			_, _ = s.DB.Exec(`UPDATE stock_calls SET ret1w=? WHERE id=?`, v, c.id)
		}
		if v, ok := ret(28); ok {
			_, _ = s.DB.Exec(`UPDATE stock_calls SET ret4w=? WHERE id=?`, v, c.id)
		}
	}
}

// ---------- the scheduled brief ----------

type Verdict struct {
	Symbol    string  `json:"symbol"`
	Action    string  `json:"action"` // sell | trim | hold | add | buy
	Qty       int     `json:"qty"`    // shares to sell or buy
	Why       string  `json:"why"`
	Rule      string  `json:"rule,omitempty"`
	Rate      float64 `json:"rate"`  // backtest: % of past signals that were right after ~4 weeks
	N         int     `json:"n"`     // backtest sample size
	Base      float64 `json:"base"`  // chance rate for the same direction
	LiveN     int     `json:"liveN"` // live scorecard
	LiveRt    float64 `json:"liveRate"`
	Price     float64 `json:"price"`
	Into      string  `json:"into,omitempty"`    // switch: watchlist stock to buy
	IntoQty   int     `json:"intoQty,omitempty"` // shares of it the sale pays for
	IntoPrice float64 `json:"intoPrice,omitempty"`
}

type Brief struct {
	At        time.Time `json:"at"`
	Slot      string    `json:"slot"`
	Summary   string    `json:"summary"`
	Verdicts  []Verdict `json:"verdicts"`
	Total     float64   `json:"total"`
	Key       string    `json:"key"` // last close + holdings: an unchanged key means no new data since the last brief
	TokensIn  int       `json:"tokensIn"`
	TokensOut int       `json:"tokensOut"`
	Error     string    `json:"error,omitempty"`
}

// Start runs the brief at the configured local times (TZ decides "local"; the phone runs with Asia/Kolkata).
func (s *Service) Start(ctx context.Context) {
	done := map[string]bool{}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			hm := now.Format("15:04")
			for _, slot := range strings.Split(s.setting("stocks_times"), ",") {
				key := now.Format("2006-01-02 ") + slot
				if slot == hm && !done[key] {
					done[key] = true
					go s.run(ctx, slot)
				}
			}
		}
	}
}

func (s *Service) run(ctx context.Context, slot string) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	b, err := s.brief(ctx, slot)
	if err != nil {
		b.Error = err.Error()
		log.Printf("stocks: %s brief: %v", slot, err)
	}
	if body, e := json.Marshal(b); e == nil && (b.Summary != "" || b.Error != "") {
		_, _ = s.DB.Exec(`INSERT INTO stock_briefs(at, body) VALUES(?,?)`, b.At.Unix(), string(body))
		_, _ = s.DB.Exec(`DELETE FROM stock_briefs WHERE id NOT IN (SELECT id FROM stock_briefs ORDER BY id DESC LIMIT 200)`)
	}
	s.mu.Lock()
	s.running, s.lastErr = false, b.Error
	s.mu.Unlock()
}

func (s *Service) lastBrief() (Brief, bool) {
	var body string
	if s.DB.QueryRow(`SELECT body FROM stock_briefs WHERE body NOT LIKE '%"error"%' ORDER BY id DESC LIMIT 1`).Scan(&body) != nil {
		return Brief{}, false
	}
	var b Brief
	return b, json.Unmarshal([]byte(body), &b) == nil
}

func (s *Service) brief(ctx context.Context, slot string) (Brief, error) {
	b := Brief{At: time.Now(), Slot: slot, Verdicts: []Verdict{}}
	rows, all, total, err := s.table(ctx)
	if err != nil {
		return b, err
	}
	b.Total = total
	bt := backtest(all)
	bt["switch"] = s.switchStat(ctx, rows)
	s.mu.Lock()
	s.stats = bt
	s.mu.Unlock()
	s.score(ctx)

	// The key changes only when there is a new close or the holdings change. The 07:00 run usually sees the same
	// closes as 23:30 the night before: then Claude is not asked again (saves tokens) and the last verdicts stand.
	h := sha1.New()
	var sigs []Signal
	for _, r := range rows {
		fmt.Fprintf(h, "%s %v %v %v %d|", r.Symbol, r.Qty, r.Avg, r.Price, r.AsOf.Unix())
		sigs = append(sigs, r.Sig...)
	}
	b.Key = hex.EncodeToString(h.Sum(nil))[:12]
	if last, ok := s.lastBrief(); ok && last.Key == b.Key && slot != "manual" {
		return Brief{}, nil // nothing new: no row, no tokens
	}
	if len(rows) == 0 {
		b.Summary = "Add your holdings first."
		return b, nil
	}
	if len(sigs) == 0 {
		b.Summary = "No rule fired today: hold everything. No watchlist stock is worth switching into yet."
		return b, nil // no Claude call needed
	}
	live := map[string]RuleView{}
	for _, v := range s.ruleStats(bt) {
		live[v.Rule] = v
	}
	answer, in, out, err := s.ask(ctx, system, s.prompt(rows, sigs, live, total), "", 5*time.Minute)
	b.TokensIn, b.TokensOut = in, out
	if err != nil {
		return b, err
	}
	if err := s.parse(&b, answer, rows, sigs, live); err != nil {
		return b, err
	}
	s.record(b)
	return b, nil
}

const system = `You are a careful stock analyst for one Indian retail investor (NSE). Use only the numbers given; do not invent prices, news or probabilities. Prefer doing nothing over weak trades: every trade costs about 0.2% and gains on shares held under a year are taxed at 20%. Answer with JSON only.`

func f1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// prompt is deliberately compact (one line per stock, a few hundred tokens in all).
func (s *Service) prompt(rows []Row, sigs []Signal, live map[string]RuleView, total float64) string {
	return s.facts(rows, sigs, live, total) + `Compare holdings with the watchlist by trend: a holding in a downtrend is worth swapping for a watchlist stock in an uptrend only if the measured rate clearly beats chance. Give one verdict per symbol in SIGNALS. action: sell|trim|hold|add|buy|switch (you may override a weak signal with hold). switch = sell q shares of s and put the money into "into" (a WATCHLIST symbol). qty: whole shares to sell (at most the qty held) or to buy (cash for buys comes from sells or new money; keep any one stock under 35% of the portfolio). Return exactly:
{"summary":"<=70 words, plain English","verdicts":[{"s":"SYM","a":"hold","q":0,"into":"","why":"<=15 words"}]}`
}

// facts is the portfolio as compact tables, shared by the brief and the chat.
func (s *Service) facts(rows []Row, sigs []Signal, live map[string]RuleView, total float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Portfolio ₹%.0f. Goal: about ₹%s a month without big losses.\n", total, s.setting("stocks_target"))
	b.WriteString("HOLDINGS sym|qty|avg|price|gain%|weight%|1w%|1m%|3m%|trend|rsi|vs50d%|vs200d%|from52wHigh%\n")
	for _, r := range rows {
		if r.Held && r.Error == "" {
			fmt.Fprintf(&b, "%s|%v|%s|%s|%s|%s|%s|%s|%s|%s|%.0f|%s|%s|%s\n", r.Symbol, r.Qty, f1(r.Avg), f1(r.Price), f1(r.Gain), f1(r.Weight),
				f1(r.Chg1w), f1(r.Chg1m), f1(r.Chg3m), r.Trend, r.RSI, f1(pct(r.Price, r.SMA50)), f1(pct(r.Price, r.SMA200)), f1(r.Drawdown))
		}
	}
	b.WriteString("WATCHLIST sym|price|1m%|3m%|trend|rsi|vs50d%|vs200d%|from52wHigh%\n")
	for _, r := range rows {
		if !r.Held && r.Error == "" {
			fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%.0f|%s|%s|%s\n", r.Symbol, f1(r.Price), f1(r.Chg1m), f1(r.Chg3m), r.Trend, r.RSI, f1(pct(r.Price, r.SMA50)), f1(pct(r.Price, r.SMA200)), f1(r.Drawdown))
		}
	}
	b.WriteString("SIGNALS sym|rule|action|rightAfter4w% (n) vs chance%\n")
	for _, g := range sigs {
		v := live[g.Rule]
		act := g.Action
		if g.Into != "" {
			act = "sell " + g.Symbol + ", buy " + g.Into
		}
		fmt.Fprintf(&b, "%s|%s|%s|%s (%d) vs %s\n", g.Symbol, g.Rule, act, f1(v.Rate), v.N, f1(v.Base))
	}
	return b.String()
}

func (s *Service) parse(b *Brief, answer string, rows []Row, sigs []Signal, live map[string]RuleView) error {
	i, j := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if i < 0 || j < i {
		return errors.New("claude: no JSON in answer")
	}
	var r struct {
		Summary  string
		Verdicts []struct {
			S, A, Why, Into string
			Q               float64
		}
	}
	if err := json.Unmarshal([]byte(answer[i:j+1]), &r); err != nil {
		return fmt.Errorf("claude: unreadable answer: %v", err)
	}
	b.Summary = r.Summary
	byRow := map[string]Row{}
	for _, x := range rows {
		byRow[x.Symbol] = x
	}
	for _, v := range r.Verdicts {
		row, ok := byRow[cleanSym(v.S)]
		a := strings.ToLower(v.A)
		if !ok || !map[string]bool{"sell": true, "trim": true, "hold": true, "add": true, "buy": true, "switch": true}[a] {
			continue
		}
		if !row.Held && (bearish(a) || a == "switch") {
			continue // cannot sell what is not owned
		}
		into, okInto := byRow[cleanSym(v.Into)]
		if a == "switch" && (!okInto || into.Held || into.Price <= 0) {
			continue // a switch must name a watchlist stock with a price
		}
		q := int(math.Max(0, math.Round(v.Q)))
		if (bearish(a) || a == "switch") && float64(q) > row.Qty {
			q = int(row.Qty)
		}
		if a == "hold" {
			q = 0
		}
		vd := Verdict{Symbol: row.Symbol, Action: a, Qty: q, Why: v.Why, Price: row.Price}
		if a == "switch" {
			vd.Into, vd.IntoPrice = into.Symbol, into.Price
			vd.IntoQty = int(float64(q) * row.Price / into.Price)
		}
		// The probability shown is measured, never Claude's: the best-sampled rule on this stock that agrees.
		for _, g := range sigs {
			st := live[g.Rule]
			if g.Symbol == row.Symbol && a != "hold" && bearish(g.Action) == bearish(a) && (g.Rule == "switch") == (a == "switch") && (vd.Rule == "" || st.N+st.LiveN > vd.N+vd.LiveN) {
				vd.Rule, vd.Rate, vd.N, vd.Base, vd.LiveN, vd.LiveRt = g.Rule, st.Rate, st.N, st.Base, st.LiveN, st.LiveRate
			}
		}
		b.Verdicts = append(b.Verdicts, vd)
	}
	sort.SliceStable(b.Verdicts, func(x, y int) bool { return b.Verdicts[x].Action != "hold" && b.Verdicts[y].Action == "hold" })
	return nil
}

// record keeps each actionable verdict for the live scorecard (one per stock and rule per week, not every run).
func (s *Service) record(b Brief) {
	for _, v := range b.Verdicts {
		if v.Action == "hold" || v.Rule == "" {
			continue
		}
		var n int
		_ = s.DB.QueryRow(`SELECT COUNT(*) FROM stock_calls WHERE symbol=? AND rule=? AND at>?`, v.Symbol, v.Rule, b.At.Add(-7*24*time.Hour).Unix()).Scan(&n)
		if n == 0 {
			_, _ = s.DB.Exec(`INSERT INTO stock_calls(at, symbol, rule, action, price, into_sym, into_price) VALUES(?,?,?,?,?,?,?)`, b.At.Unix(), v.Symbol, v.Rule, v.Action, v.Price, v.Into, v.IntoPrice)
		}
	}
}

// usage sums Claude tokens over the last 30 days of briefs.
func (s *Service) usage() map[string]int {
	var calls, in, out int
	rows, err := s.DB.Query(`SELECT body FROM stock_briefs WHERE at>?`, time.Now().AddDate(0, 0, -30).Unix())
	if err == nil {
		for rows.Next() {
			var body string
			var b Brief
			if rows.Scan(&body) == nil && json.Unmarshal([]byte(body), &b) == nil && b.TokensIn > 0 {
				calls, in, out = calls+1, in+b.TokensIn, out+b.TokensOut
			}
		}
		rows.Close()
	}
	return map[string]int{"calls": calls, "input": in, "output": out}
}

// ask runs the Claude Code CLI once, logged in with CLAUDE_CODE_OAUTH_TOKEN (the subscription token the job hunter
// uses), with only the given tools (none for the brief).
func (s *Service) ask(ctx context.Context, system, prompt, tools string, timeout time.Duration) (string, int, int, error) {
	return s.askWith(ctx, system, prompt, tools, timeout, nil)
}

// Image is one screenshot sent with a chat question: a MIME type and base64 data.
type Image struct {
	Type string `json:"type"`
	Data string `json:"data"`
}

// askWith is ask with screenshots. They go inside the prompt as image blocks (stream-json input), so Claude
// never needs a file-reading tool that could also reach other files on the phone.
func (s *Service) askWith(ctx context.Context, system, prompt, tools string, timeout time.Duration, imgs []Image) (string, int, int, error) {
	model := s.setting("stocks_model")
	if ep, ok := localai.Pick(model, s.US1, s.Mini, s.MiniKey); ok {
		if ep.Up(ctx) {
			return s.askLocal(ctx, ep, system, prompt, tools, imgs)
		}
		log.Printf("stocks: %s is offline, asking Claude Haiku instead", model)
		model = "haiku"
	}
	a, in, out, err := s.claudeCLI(ctx, model, s.setting("stocks_effort"), system, prompt, tools, timeout, imgs)
	if err == nil && len(imgs) == 0 && s.US1Dir != "" { // a real task with Claude's answer: an example to improve US-1 with
		localai.AddSample(filepath.Join(s.US1Dir, "samples-stocks.json"), localai.Sample{System: system, Prompt: prompt, Answer: a})
	}
	return a, in, out, err
}

// AskClaude asks Claude Sonnet without tools; UniSense-1's improver uses it to grade and rewrite US-1's instructions.
func (s *Service) AskClaude(ctx context.Context, system, prompt string) (string, int, int, error) {
	return s.claudeCLI(ctx, "sonnet", "off", system, prompt, "", 15*time.Minute, nil)
}

// ClaudeCLI finds the claude command and its token: CLAUDE_CODE_OAUTH_TOKEN, from the job hunter's .env when set there.
func ClaudeCLI(jobHunterDir string) (bin, token string, err error) {
	token = os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")
	if b, err := os.ReadFile(filepath.Join(jobHunterDir, ".env")); err == nil && jobHunterDir != "" {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "CLAUDE_CODE_OAUTH_TOKEN="); ok && v != "" {
				token = v
			}
		}
	}
	if token == "" {
		return "", "", errors.New("no Claude token: put CLAUDE_CODE_OAUTH_TOKEN=... in the job hunter's .env")
	}
	bin = os.Getenv("CLAUDE_BIN")
	if bin == "" {
		bin = "claude"
	}
	return bin, token, nil
}

func (s *Service) claudeCLI(ctx context.Context, model, effort, system, prompt, tools string, timeout time.Duration, imgs []Image) (string, int, int, error) {
	bin, token, err := ClaudeCLI(s.JobHunterDir)
	if err != nil {
		return "", 0, 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := os.MkdirAll(s.Work, 0o755); err != nil {
		return "", 0, 0, err
	}
	args := cliArgs(model, effort, system, tools)
	stdin := prompt
	if len(imgs) > 0 {
		args[2] = "stream-json" // the --output-format value; stream-json input requires it
		args = append(args, "--input-format", "stream-json", "--verbose")
		content := []map[string]any{{"type": "text", "text": prompt}}
		for _, im := range imgs {
			content = append(content, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": im.Type, "data": im.Data}})
		}
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
		stdin = string(b) + "\n"
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Stdin = s.Work, strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "CLAUDE_CODE_OAUTH_TOKEN="+token)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return "", 0, 0, fmt.Errorf("claude: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	var r struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
		U       struct {
			Input      int `json:"input_tokens"`
			CacheWrite int `json:"cache_creation_input_tokens"`
			CacheRead  int `json:"cache_read_input_tokens"`
			Output     int `json:"output_tokens"`
			Details    struct {
				Thinking int `json:"thinking_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
		Models map[string]struct { // per model ID, e.g. claude-sonnet-5-5
			In         int `json:"inputTokens"`
			Out        int `json:"outputTokens"`
			CacheRead  int `json:"cacheReadInputTokens"`
			CacheWrite int `json:"cacheCreationInputTokens"`
		} `json:"modelUsage"`
	}
	res := out.Bytes()
	if len(imgs) > 0 { // stream-json: one event per line, the answer is the "result" one
		for _, l := range bytes.Split(res, []byte("\n")) {
			if bytes.Contains(l, []byte(`"type":"result"`)) {
				res = l
			}
		}
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return "", 0, 0, fmt.Errorf("claude: unreadable output: %.200s", out.String())
	}
	in := r.U.Input + r.U.CacheWrite + r.U.CacheRead
	for m, u := range r.Models {
		usage.Add(m, u.In+u.CacheRead+u.CacheWrite, u.Out)
	}
	if len(r.Models) == 0 {
		usage.Add(model, in, r.U.Output)
	}
	log.Printf("stocks: claude read %d tokens, wrote %d (%d thinking); answer %d chars", in, r.U.Output, r.U.Details.Thinking, len(r.Result))
	if r.IsError {
		return "", in, r.U.Output, fmt.Errorf("claude: %s", r.Result)
	}
	return r.Result, in, r.U.Output, nil
}

// askLocal asks UniSense-1 on the owner's PC, or US-1 Mini on this phone. They read prompts slowly (a few tokens
// a second), so they get a long time limit; they have no web search, so they are told to work from the prompt alone.
func (s *Service) askLocal(ctx context.Context, ep localai.Endpoint, system, prompt, tools string, imgs []Image) (string, int, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	if tools != "" {
		system += "\n\nYou cannot search the web or open links: answer from the information in this message, and say when you would need fresher data."
	}
	system = localai.WithGuide(system, localai.LoadGuideFor(s.US1Dir, ep.Suffix())["stocks"])
	urls := make([]string, len(imgs))
	for i, im := range imgs {
		urls[i] = "data:" + im.Type + ";base64," + im.Data
	}
	a, in, out, err := ep.Ask(ctx, system, prompt, urls, 0)
	log.Printf("stocks: %s read %d tokens, wrote %d", ep.Name, in, out)
	if err == nil && s.US1Dir != "" { // reviewed by Claude at the next Improve
		p := prompt
		if len(urls) > 0 {
			p += fmt.Sprintf("\n[%d image(s) attached]", len(urls))
		}
		localai.AddWork(filepath.Join(s.US1Dir, "work-stocks"+ep.Suffix()+".json"), localai.Sample{System: system, Prompt: p, Answer: a})
	}
	return a, in, out, err
}

var models = map[string]bool{"haiku": true, "sonnet": true, "opus": true, localai.Model: true, localai.MiniModel: true}
var efforts = map[string]bool{"off": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

// cliArgs builds the claude command line. User settings and hooks are never loaded (they add tokens). Effort "off"
// turns thinking off, the cheapest choice; any other level is passed to the CLI as --effort.
func cliArgs(model, effort, system, tools string) []string {
	a := []string{"-p", "--output-format", "json", "--model", model, "--no-session-persistence", "--tools", tools,
		"--system-prompt", system, "--setting-sources", "project"}
	if tools != "" {
		a = append(a, "--allowedTools", tools) // print mode cannot ask permission
	}
	if effort == "off" || !efforts[effort] {
		return append(a, "--settings", `{"alwaysThinkingEnabled":false}`)
	}
	return append(a, "--effort", effort)
}

// switchStat backtests the switch rule on your holdings against your watchlist.
func (s *Service) switchStat(ctx context.Context, rows []Row) Stat {
	var held, watch []Series
	for _, r := range rows {
		if ser, err := s.series(ctx, r.Symbol); r.Error == "" && err == nil {
			if r.Held {
				held = append(held, ser)
			} else {
				watch = append(watch, ser)
			}
		}
	}
	return backtestSwitch(held, watch)
}
