package stocks

import "sort"

// A rule is a plain, checkable signal. Price rules can be backtested on history; holding rules (profit, weight)
// depend on what you own, so only the live scorecard can measure them.
type rule struct {
	Name, Action, Desc string
	fire               func(c []float64, i int) bool // nil for holding rules
}

const horizon = 20 // trading days (~4 weeks) after a signal at which it is judged right or wrong

var priceRules = []rule{
	{"overbought", "trim", "RSI above 75: ran up fast, often cools off", func(c []float64, i int) bool { return rsi(c, i) > 75 }},
	{"dip-in-uptrend", "add", "RSI below 35 while above its 200-day average", func(c []float64, i int) bool {
		m := sma(c, 200, i)
		return m > 0 && c[i] > m && rsi(c, i) < 35
	}},
	{"downtrend", "sell", "below the 200-day average and the 50-day under the 200-day", func(c []float64, i int) bool {
		m200, m50 := sma(c, 200, i), sma(c, 50, i)
		return m200 > 0 && c[i] < m200 && m50 < m200
	}},
	{"pullback-in-uptrend", "add", "above 50 > 200-day averages with RSI 40-50", func(c []float64, i int) bool {
		m200, m50, r := sma(c, 200, i), sma(c, 50, i), rsi(c, i)
		return m200 > 0 && c[i] > m50 && m50 > m200 && r >= 40 && r <= 50
	}},
}

var holdingRules = []rule{
	{Name: "take-profit", Action: "trim", Desc: "up 25%+ on your buy price with RSI above 65"},
	{Name: "too-concentrated", Action: "trim", Desc: "more than 35% of the portfolio in one stock"},
}

func bearish(action string) bool { return action == "sell" || action == "trim" }

// Stat is how often a rule was right: hits of n signals; Base is how often the same direction would have been
// right by chance (any day), so a rule is only useful when Rate beats Base.
type Stat struct {
	Rule   string  `json:"rule"`
	Action string  `json:"action"`
	Desc   string  `json:"desc"`
	N      int     `json:"n"`
	Hits   int     `json:"hits"`
	Rate   float64 `json:"rate"`
	Base   float64 `json:"base"`
}

// backtest replays every price rule over the given histories, judging each signal `horizon` days later.
// Days are sampled every 5th trading day so one long streak does not count dozens of times.
func backtest(all []Series) map[string]Stat {
	out := map[string]Stat{}
	var days, ups int
	for _, s := range all {
		for i := 200; i+horizon < len(s.C); i += 5 {
			up := s.C[i+horizon] > s.C[i]
			days++
			if up {
				ups++
			}
			for _, r := range priceRules {
				if !r.fire(s.C, i) {
					continue
				}
				st := out[r.Name]
				st.N++
				if up != bearish(r.Action) {
					st.Hits++
				}
				out[r.Name] = st
			}
		}
	}
	upRate := 0.0
	if days > 0 {
		upRate = float64(ups) / float64(days) * 100
	}
	for _, r := range priceRules {
		st := out[r.Name]
		st.Rule, st.Action, st.Desc = r.Name, r.Action, r.Desc
		if st.N > 0 {
			st.Rate = float64(st.Hits) / float64(st.N) * 100
		}
		st.Base = upRate
		if bearish(r.Action) {
			st.Base = 100 - upRate
		}
		out[r.Name] = st
	}
	return out
}

// Signal is one rule firing on one stock today.
type Signal struct {
	Symbol string `json:"symbol"`
	Rule   string `json:"rule"`
	Action string `json:"action"`
	Into   string `json:"into,omitempty"` // switch: the watchlist stock to buy with the money
}

// signals lists today's rules per stock. weight and gain are in percent; held=false means a watchlist stock
// (its "add" becomes "buy" and its sell rules are ignored: you cannot sell what you do not own).
func signals(sym string, s Series, held bool, gain, weight float64) []Signal {
	var out []Signal
	i := len(s.C) - 1
	for _, r := range priceRules {
		if !r.fire(s.C, i) {
			continue
		}
		a := r.Action
		if !held {
			if bearish(a) {
				continue
			}
			a = "buy"
		}
		out = append(out, Signal{Symbol: sym, Rule: r.Name, Action: a})
	}
	if held && gain >= 25 && rsi(s.C, i) > 65 {
		out = append(out, Signal{Symbol: sym, Rule: "take-profit", Action: "trim"})
	}
	if held && weight > 35 {
		out = append(out, Signal{Symbol: sym, Rule: "too-concentrated", Action: "trim"})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Rule < out[b].Rule })
	return out
}

// trend is "up" when the price is above its 50-day average and that is above the 200-day one, "down" for the
// mirror image, otherwise "flat".
func trend(c []float64, i int) string {
	m50, m200 := sma(c, 50, i), sma(c, 200, i)
	switch {
	case m200 == 0:
		return "flat"
	case c[i] > m50 && m50 > m200:
		return "up"
	case c[i] < m50 && m50 < m200:
		return "down"
	}
	return "flat"
}

var switchRule = rule{Name: "switch", Action: "switch", Desc: "a holding in a downtrend while a watchlist stock is in an uptrend: sell it, buy the other"}

// switches pairs each downtrending holding with the strongest uptrending watchlist stock (best 3-month gain).
func switches(rows []Row) []Signal {
	var best *Row
	for i := range rows {
		r := &rows[i]
		if !r.Held && r.Error == "" && r.Trend == "up" && (best == nil || r.Chg3m > best.Chg3m) {
			best = r
		}
	}
	var out []Signal
	for _, r := range rows {
		if best != nil && r.Held && r.Error == "" && r.Trend == "down" {
			out = append(out, Signal{r.Symbol, "switch", "switch", best.Symbol})
		}
	}
	return out
}

// backtestSwitch replays the switch rule over history: on days a held stock was in a downtrend and a watchlist
// stock in an uptrend, was the watchlist stock's return over the next `horizon` days higher? Base is how often
// the watchlist stock simply beat the held one on any day.
func backtestSwitch(held, watch []Series) Stat {
	st := Stat{Rule: switchRule.Name, Action: switchRule.Action, Desc: switchRule.Desc}
	var days, wins int
	for _, w := range watch {
		at := make(map[int64]int, len(w.T))
		for j, t := range w.T {
			at[t] = j
		}
		for _, h := range held {
			for i := 200; i+horizon < len(h.C); i += 5 {
				j, ok := at[h.T[i]]
				if !ok || j < 200 || j+horizon >= len(w.C) {
					continue
				}
				won := pct(w.C[j+horizon], w.C[j]) > pct(h.C[i+horizon], h.C[i])
				days++
				if won {
					wins++
				}
				if trend(h.C, i) == "down" && trend(w.C, j) == "up" {
					st.N++
					if won {
						st.Hits++
					}
				}
			}
		}
	}
	if st.N > 0 {
		st.Rate = float64(st.Hits) / float64(st.N) * 100
	}
	if days > 0 {
		st.Base = float64(wins) / float64(days) * 100
	}
	return st
}
