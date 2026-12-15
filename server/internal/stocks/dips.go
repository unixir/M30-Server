package stocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"m30cloud/internal/httpx"
)

// universe is where the dip finder looks: large NSE companies, roughly the Nifty 100.
// shortcut: a fixed list (late 2026); edit it when the index changes. Symbols that stop trading are just skipped.
var universe = strings.Fields(`ADANIENT ADANIPORTS APOLLOHOSP ASIANPAINT AXISBANK BAJAJ-AUTO BAJFINANCE BAJAJFINSV BEL
BHARTIARTL CIPLA COALINDIA DRREDDY EICHERMOT ETERNAL GRASIM HCLTECH HDFCBANK HDFCLIFE HEROMOTOCO HINDALCO HINDUNILVR
ICICIBANK INDUSINDBK INFY ITC JIOFIN JSWSTEEL KOTAKBANK LT M&M MARUTI NESTLEIND NTPC ONGC POWERGRID RELIANCE SBILIFE
SBIN SHRIRAMFIN SUNPHARMA TATACONSUM TMPV TATASTEEL TCS TECHM TITAN TRENT ULTRACEMCO WIPRO ABB ADANIGREEN ADANIPOWER
AMBUJACEM BAJAJHLDNG BANKBARODA BPCL BRITANNIA CANBK CHOLAFIN DABUR DIVISLAB DLF DMART GAIL GODREJCP HAVELLS HAL
ICICIGI ICICIPRULI INDHOTEL IOC IRFC NAUKRI LICI LODHA LTIM MOTHERSON PIDILITIND PFC PNB RECLTD SIEMENS SHREECEM
TORNTPHARM TVSMOTOR UNITDSPR VBL VEDL ZYDUSLIFE INDIGO BOSCHLTD CGPOWER HYUNDAI JINDALSTEL TATAPOWER POLYCAB PERSISTENT
COFORGE MUTHOOTFIN`)

const dipHorizon = 60 // trading days (~3 months): recoveries from a fall take longer than a month

// dipAt is the "was up, now down" pattern: over the year to its high the stock rose at least 20%, that high was in
// the last ~6 months, and it is now at least 15% below it.
func dipAt(c []float64, i int) (drop float64, ok bool) {
	if i < 250 {
		return 0, false
	}
	hi, at := 0.0, 0
	for k := i - 250; k <= i; k++ {
		if c[k] > hi {
			hi, at = c[k], k
		}
	}
	drop = pct(c[i], hi)
	return drop, drop <= -15 && i-at <= 125 && pct(hi, c[i-250]) >= 20
}

// DipStats is how the pattern did in the past across the whole list: of N cases, the % that were higher 4 weeks and
// 3 months later, and how often any stock in the list was higher 3 months later (chance).
type DipStats struct {
	N      int     `json:"n"`
	Up4w   float64 `json:"up4w"`
	Up3m   float64 `json:"up3m"`
	Base3m float64 `json:"base3m"`
}

func backtestDips(all []Series) DipStats {
	var st DipStats
	var days, ups, up4, up3 int
	for _, s := range all {
		for i := 250; i+dipHorizon < len(s.C); i += 5 {
			up := s.C[i+dipHorizon] > s.C[i]
			days++
			if up {
				ups++
			}
			if _, ok := dipAt(s.C, i); ok {
				st.N++
				if s.C[i+horizon] > s.C[i] {
					up4++
				}
				if up {
					up3++
				}
			}
		}
	}
	if st.N > 0 {
		st.Up4w, st.Up3m = float64(up4)/float64(st.N)*100, float64(up3)/float64(st.N)*100
	}
	if days > 0 {
		st.Base3m = float64(ups) / float64(days) * 100
	}
	return st
}

type Dip struct {
	Symbol string  `json:"symbol"`
	Price  float64 `json:"price"`
	High   float64 `json:"high"`
	Drop   float64 `json:"drop"`
	Why    string  `json:"why"`
	Risk   string  `json:"risk"`
}

type DipScan struct {
	At         time.Time `json:"at"`
	Summary    string    `json:"summary"`
	Picks      []Dip     `json:"picks"`
	Scanned    int       `json:"scanned"`
	Candidates int       `json:"candidates"`
	Stats      DipStats  `json:"stats"`
	TokensIn   int       `json:"tokensIn"`
	TokensOut  int       `json:"tokensOut"`
	Error      string    `json:"error,omitempty"`
}

func (s *Service) dipsNow(w http.ResponseWriter, _ *http.Request) {
	if err := s.startDips(); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// startDips begins a dip search in the background, unless one is already running.
func (s *Service) startDips() error {
	s.mu.Lock()
	busy := s.dipRunning
	s.dipRunning = true
	s.mu.Unlock()
	if busy {
		return errors.New("a dip search is already running")
	}
	go func() {
		d, err := s.findDips(context.Background())
		if err != nil {
			d.Error = err.Error()
			log.Printf("stocks: dip search: %v", err)
		}
		if b, e := json.Marshal(d); e == nil {
			_, _ = s.DB.Exec(`INSERT INTO settings(key,value) VALUES('stocks_dips',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
		}
		s.mu.Lock()
		s.dipRunning = false
		s.mu.Unlock()
	}()
	return nil
}

const dipSystem = `You research Indian large-cap stocks (NSE) for one retail investor. Use web search to find out why each candidate fell. Use only the numbers given for prices; do not invent probabilities. Answer with JSON only.`

func (s *Service) findDips(ctx context.Context) (DipScan, error) {
	d := DipScan{At: time.Now(), Picks: []Dip{}}
	hs, ws, err := s.holdings()
	if err != nil {
		return d, err
	}
	skip := map[string]bool{}
	for _, h := range hs {
		skip[h.Symbol] = true
	}
	for _, w := range ws {
		skip[w] = true
	}
	var all []Series
	type cand struct {
		Dip
		m Metrics
	}
	var cands []cand
	for _, sym := range universe {
		ser, err := s.series(ctx, sym)
		time.Sleep(150 * time.Millisecond) // Yahoo refuses fast bursts
		if err != nil {
			continue
		}
		d.Scanned++
		all = append(all, ser)
		if drop, ok := dipAt(ser.C, len(ser.C)-1); ok && !skip[sym] {
			m := metrics(ser)
			cands = append(cands, cand{Dip{Symbol: sym, Price: m.Price, High: m.High52, Drop: drop}, m})
		}
	}
	if d.Scanned == 0 {
		return d, errors.New("no prices could be loaded; try again later")
	}
	d.Stats, d.Candidates = backtestDips(all), len(cands)
	if len(cands) == 0 {
		d.Summary = fmt.Sprintf("None of the %d stocks fits the pattern today (rose 20%%+ then fell 15%%+ from a recent high). Try again in a few days.", d.Scanned)
		return d, nil
	}
	sort.Slice(cands, func(a, b int) bool { return cands[a].Drop < cands[b].Drop })
	cands = cands[:min(len(cands), 8)] // the deepest falls; caps the web searches
	var p strings.Builder
	fmt.Fprintf(&p, "These stocks rose 20%%+ over a year, then fell 15%%+ from a high set in the last 6 months. Over the last two years this pattern across ~100 large caps was higher 3 months later in %.0f%% of %d cases (chance: %.0f%%).\n", d.Stats.Up3m, d.Stats.N, d.Stats.Base3m)
	p.WriteString("CANDIDATES sym|price|52wHigh|fromHigh%|1m%|3m%|rsi|trend\n")
	for _, c := range cands {
		fmt.Fprintf(&p, "%s|%s|%s|%s|%s|%s|%.0f|%s\n", c.Symbol, f1(c.Price), f1(c.High), f1(c.Drop), f1(c.m.Chg1m), f1(c.m.Chg3m), c.m.RSI, c.m.Trend)
	}
	p.WriteString(`Search the news for why each fell. Pick the 3 (fewer if fewer qualify) whose fall looks most temporary with the business intact. Skip falls caused by fraud, governance problems, regulatory bans, debt trouble or a lasting collapse in earnings. Return exactly:
{"summary":"<=60 words","picks":[{"s":"SYM","why":"<=25 words: why it fell and why it may recover","risk":"<=15 words"}]}`)
	answer, in, out, err := s.ask(ctx, dipSystem, p.String(), "WebSearch", 10*time.Minute)
	d.TokensIn, d.TokensOut = in, out
	if err != nil {
		return d, err
	}
	i, j := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if i < 0 || j < i {
		return d, errors.New("claude: no JSON in answer")
	}
	var r struct {
		Summary string
		Picks   []struct{ S, Why, Risk string }
	}
	if err := json.Unmarshal([]byte(answer[i:j+1]), &r); err != nil {
		return d, fmt.Errorf("claude: unreadable answer: %v", err)
	}
	d.Summary = r.Summary
	for _, pk := range r.Picks {
		for _, c := range cands {
			if c.Symbol == cleanSym(pk.S) && len(d.Picks) < 3 {
				c.Dip.Why, c.Dip.Risk = pk.Why, pk.Risk
				d.Picks = append(d.Picks, c.Dip)
			}
		}
	}
	return d, nil
}
