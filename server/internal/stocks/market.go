package stocks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Series is a stock's daily closing prices, oldest first (days with no close are dropped).
type Series struct {
	T []int64
	C []float64
}

// ticker turns what the user types into a Yahoo symbol: "reliance" -> "RELIANCE.NS"; ".BO" (BSE) is kept.
func ticker(sym string) string {
	sym = strings.ToUpper(strings.TrimSpace(sym))
	if strings.HasSuffix(sym, ".NS") || strings.HasSuffix(sym, ".BO") {
		return sym
	}
	return sym + ".NS"
}

// fetchSeries reads two years of daily closes from Yahoo's public chart endpoint.
// shortcut: unofficial endpoint, no key; if Yahoo blocks it, swap in another daily-close source here.
func fetchSeries(ctx context.Context, c *http.Client, sym string) (Series, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", yahoo+"/v8/finance/chart/"+url.PathEscape(ticker(sym))+"?range=2y&interval=1d", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.Do(req)
	if err != nil {
		return Series{}, err
	}
	defer res.Body.Close()
	var d struct {
		Chart struct {
			Result []struct {
				Timestamp  []int64
				Indicators struct{ Quote []struct{ Close []*float64 } }
			}
		}
	}
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil {
		return Series{}, fmt.Errorf("%s: unreadable price data", sym)
	}
	if len(d.Chart.Result) == 0 || len(d.Chart.Result[0].Indicators.Quote) == 0 {
		return Series{}, fmt.Errorf("%s: no price data (is the NSE symbol right?)", sym)
	}
	r := d.Chart.Result[0]
	var s Series
	for i, p := range r.Indicators.Quote[0].Close {
		if p != nil && i < len(r.Timestamp) {
			s.T, s.C = append(s.T, r.Timestamp[i]), append(s.C, *p)
		}
	}
	if len(s.C) < 30 {
		return Series{}, fmt.Errorf("%s: too little price history", sym)
	}
	return s, nil
}

// sma is the average of the n closes ending at i (0 when there are fewer than n).
func sma(c []float64, n, i int) float64 {
	if i+1 < n {
		return 0
	}
	sum := 0.0
	for _, v := range c[i-n+1 : i+1] {
		sum += v
	}
	return sum / float64(n)
}

// rsi is the 14-day relative strength index ending at i (simple averages; 50 when there is too little data).
func rsi(c []float64, i int) float64 {
	if i < 14 {
		return 50
	}
	var up, down float64
	for k := i - 13; k <= i; k++ {
		if d := c[k] - c[k-1]; d > 0 {
			up += d
		} else {
			down -= d
		}
	}
	if down == 0 {
		return 100
	}
	return 100 - 100/(1+up/down)
}

func pct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return (a/b - 1) * 100
}

// Metrics is one stock's numbers at the last close.
type Metrics struct {
	Price, Chg1d, Chg1w, Chg1m, Chg3m, RSI, SMA50, SMA200, High52, Drawdown float64
	AsOf                                                                    time.Time
	Trend                                                                   string // up | down | flat
}

func metrics(s Series) Metrics {
	c, i := s.C, len(s.C)-1
	back := func(n int) float64 { return c[max(0, i-n)] }
	hi := 0.0
	for _, v := range c[max(0, i-250):] {
		hi = math.Max(hi, v)
	}
	return Metrics{Price: c[i], Chg1d: pct(c[i], back(1)), Chg1w: pct(c[i], back(5)), Chg1m: pct(c[i], back(21)), Chg3m: pct(c[i], back(63)), Trend: trend(c, i),
		RSI: rsi(c, i), SMA50: sma(c, 50, i), SMA200: sma(c, 200, i), High52: hi, Drawdown: pct(c[i], hi), AsOf: time.Unix(s.T[i], 0)}
}

// closeAfter is the first close on or after t (ok=false when the series does not reach t yet).
func closeAfter(s Series, t int64) (float64, bool) {
	for i, ts := range s.T {
		if ts >= t {
			return s.C[i], true
		}
	}
	return 0, false
}

var yahoo = "https://query1.finance.yahoo.com" // a var so tests can point it at a fake server

// searchSymbol finds the exchange symbol for a company name ("tata motors" -> "TMPV"), preferring NSE, then BSE.
func searchSymbol(ctx context.Context, c *http.Client, name string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", yahoo+"/v1/finance/search?quotesCount=8&newsCount=0&q="+url.QueryEscape(strings.TrimSpace(name)), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var d struct {
		Quotes []struct{ Symbol, Exchange, QuoteType string }
	}
	if err := json.NewDecoder(res.Body).Decode(&d); err != nil {
		return "", err
	}
	bse := ""
	for _, q := range d.Quotes {
		if q.QuoteType != "EQUITY" {
			continue
		}
		if q.Exchange == "NSI" {
			return strings.TrimSuffix(q.Symbol, ".NS"), nil
		}
		if q.Exchange == "BSE" && bse == "" {
			bse = q.Symbol
		}
	}
	return bse, nil
}
