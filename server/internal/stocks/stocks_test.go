package stocks

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"m30cloud/internal/store"
)

func line(n int, start, step float64) Series {
	var s Series
	for i := 0; i < n; i++ {
		s.T = append(s.T, int64(i)*86400)
		s.C = append(s.C, start+step*float64(i))
	}
	return s
}

func TestIndicators(t *testing.T) {
	c := []float64{1, 2, 3, 4, 5}
	if sma(c, 5, 4) != 3 || sma(c, 6, 4) != 0 {
		t.Fatal("sma")
	}
	up := line(30, 100, 1)
	if r := rsi(up.C, 29); r != 100 {
		t.Fatalf("rsi of a straight rise = %v, want 100", r)
	}
	down := line(30, 100, -1)
	if r := rsi(down.C, 29); r != 0 {
		t.Fatalf("rsi of a straight fall = %v, want 0", r)
	}
	m := metrics(line(260, 100, 1))
	if m.Price != 359 || math.Abs(m.Chg1d-pct(359, 358)) > 1e-9 || m.Drawdown != 0 || m.SMA200 == 0 {
		t.Fatalf("metrics %+v", m)
	}
	if ticker("reliance") != "RELIANCE.NS" || ticker("TCS.BO") != "TCS.BO" {
		t.Fatal("ticker")
	}
}

func TestSignalsAndBacktest(t *testing.T) {
	// Steady rise: overbought fires (RSI 100), and in a rise "trim" is wrong, so its hit rate must be 0.
	up := line(400, 100, 1)
	sig := signals("UP", up, true, 30, 50)
	names := []string{}
	for _, g := range sig {
		names = append(names, g.Rule)
	}
	if got := strings.Join(names, ","); got != "overbought,take-profit,too-concentrated" {
		t.Fatalf("signals = %s", got)
	}
	if w := signals("UP", up, false, 0, 0); len(w) != 0 {
		t.Fatalf("watchlist stock got sell-type signals: %+v", w)
	}
	bt := backtest([]Series{up})
	if st := bt["overbought"]; st.N == 0 || st.Rate != 0 || st.Base != 0 {
		t.Fatalf("overbought on a rise: %+v", st)
	}
	// Steady fall: downtrend "sell" is always right.
	if st := backtest([]Series{line(400, 1000, -1)})["downtrend"]; st.N == 0 || st.Rate != 100 {
		t.Fatalf("downtrend on a fall: %+v", st)
	}
}

func TestParseRecordAndScore(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Service{DB: db}
	rows := []Row{
		{Holding: Holding{Symbol: "AAA", Qty: 10, Avg: 100}, Metrics: Metrics{Price: 150}, Held: true},
		{Holding: Holding{Symbol: "WWW"}, Metrics: Metrics{Price: 50}},
	}
	sigs := []Signal{{Symbol: "AAA", Rule: "overbought", Action: "trim"}, {Symbol: "WWW", Rule: "dip-in-uptrend", Action: "buy"}}
	live := map[string]RuleView{"overbought": {Stat: Stat{N: 40, Rate: 55, Base: 45}}, "dip-in-uptrend": {Stat: Stat{N: 12, Rate: 60, Base: 55}}}
	ans := "Sure:\n```json\n" + `{"summary":"Trim AAA.","verdicts":[{"s":"aaa","a":"sell","q":25,"why":"hot"},{"s":"WWW","a":"sell","q":3,"why":"x"},{"s":"WWW.NS","a":"buy","q":4,"why":"dip"},{"s":"ZZZ","a":"buy","q":1,"why":"?"}]}` + "\n```"
	b := Brief{At: time.Now()}
	if err := s.parse(&b, ans, rows, sigs, live); err != nil {
		t.Fatal(err)
	}
	if len(b.Verdicts) != 2 {
		t.Fatalf("verdicts %+v (selling an unowned stock and unknown symbols must be dropped)", b.Verdicts)
	}
	v := b.Verdicts[0]
	if v.Symbol != "AAA" || v.Qty != 10 || v.Rule != "overbought" || v.Rate != 55 || v.N != 40 {
		t.Fatalf("sell verdict %+v: qty capped at holding, measured rate attached", v)
	}
	if w := b.Verdicts[1]; w.Action != "buy" || w.Qty != 4 || w.Rate != 60 {
		t.Fatalf("buy verdict %+v", w)
	}
	s.record(b)
	s.record(b) // same week: no duplicate
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM stock_calls`).Scan(&n)
	if n != 2 {
		t.Fatalf("calls recorded = %d, want 2", n)
	}
	// A trim that was followed by a fall counts as right on the live scorecard.
	_, _ = db.Exec(`UPDATE stock_calls SET ret4w=-3 WHERE symbol='AAA'`)
	for _, r := range s.ruleStats(nil) {
		if r.Rule == "overbought" && (r.LiveN != 1 || r.LiveHits != 1) {
			t.Fatalf("live stat %+v", r)
		}
	}
	if err := s.parse(&Brief{}, "no json here", rows, sigs, live); err == nil {
		t.Fatal("garbage answer accepted")
	}
}

func TestPromptIsCompact(t *testing.T) {
	db, _ := store.Open(filepath.Join(t.TempDir(), "t.db"))
	defer db.Close()
	s := &Service{DB: db}
	var rows []Row
	var sigs []Signal
	for _, sym := range []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8", "A9", "A10"} {
		rows = append(rows, Row{Holding: Holding{Symbol: sym, Qty: 5, Avg: 100}, Metrics: Metrics{Price: 110, SMA50: 100, SMA200: 90}, Held: true})
		sigs = append(sigs, Signal{Symbol: sym, Rule: "overbought", Action: "trim"})
	}
	p := s.prompt(rows, sigs, map[string]RuleView{}, 115000)
	if len(p) > 3000 { // ~750 tokens for 10 stocks with signals
		t.Fatalf("prompt is %d chars", len(p))
	}
}

func TestCLIArgs(t *testing.T) {
	off := strings.Join(cliArgs("haiku", "off", "sys", ""), " ")
	if !strings.Contains(off, "--model haiku") || !strings.Contains(off, `"alwaysThinkingEnabled":false`) || strings.Contains(off, "--effort") {
		t.Fatalf("off: %s", off)
	}
	hi := strings.Join(cliArgs("opus", "high", "sys", "WebSearch"), " ")
	if !strings.Contains(hi, "--model opus") || !strings.Contains(hi, "--effort high") || strings.Contains(hi, "alwaysThinking") {
		t.Fatalf("high: %s", hi)
	}
	if bad := strings.Join(cliArgs("haiku", "bogus", "sys", ""), " "); strings.Contains(bad, "--effort") {
		t.Fatalf("unknown effort passed through: %s", bad)
	}
}

func TestResolveNames(t *testing.T) {
	closes := strings.TrimSuffix(strings.Repeat("100,", 40), ",")
	ts := strings.TrimSuffix(strings.Repeat("1,", 40), ",")
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v8/finance/chart/TMPV.NS"), strings.HasPrefix(r.URL.Path, "/v8/finance/chart/INFY.NS"):
			fmt.Fprintf(w, `{"chart":{"result":[{"timestamp":[%s],"indicators":{"quote":[{"close":[%s]}]}}]}}`, ts, closes)
		case r.URL.Path == "/v1/finance/search" && r.URL.Query().Get("q") == "tata motors":
			fmt.Fprint(w, `{"quotes":[{"symbol":"TMV","exchange":"NYQ","quoteType":"EQUITY"},{"symbol":"TMPV.NS","exchange":"NSI","quoteType":"EQUITY"}]}`)
		case r.URL.Path == "/v1/finance/search":
			fmt.Fprint(w, `{"quotes":[]}`)
		default:
			fmt.Fprint(w, `{"chart":{"result":null}}`)
		}
	}))
	defer fake.Close()
	old := yahoo
	yahoo = fake.URL
	defer func() { yahoo = old }()
	s := &Service{}
	for typed, want := range map[string]string{"infy": "INFY", " INFY.NS ": "INFY", "tata motors": "TMPV"} {
		if got, err := s.resolve(context.Background(), typed); err != nil || got != want {
			t.Fatalf("resolve(%q) = %q, %v; want %q", typed, got, err, want)
		}
	}
	if _, err := s.resolve(context.Background(), "no such company"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown name: %v", err)
	}
}

func TestSwitch(t *testing.T) {
	down, up, up2 := line(400, 1000, -1), line(400, 100, 1), line(400, 100, 2)
	rows := []Row{
		{Holding: Holding{Symbol: "OLD", Qty: 10}, Metrics: metrics(down), Held: true},
		{Holding: Holding{Symbol: "W1"}, Metrics: metrics(up)},
		{Holding: Holding{Symbol: "W2"}, Metrics: metrics(up2)},
	}
	if rows[0].Trend != "down" || rows[1].Trend != "up" {
		t.Fatalf("trends %s %s", rows[0].Trend, rows[1].Trend)
	}
	sw := switches(rows)
	if len(sw) != 1 || sw[0].Symbol != "OLD" || sw[0].Into != "W2" { // W2 has the better 3-month gain
		t.Fatalf("switches %+v", sw)
	}
	if st := backtestSwitch([]Series{down}, []Series{up}); st.N == 0 || st.Rate != 100 {
		t.Fatalf("switch backtest %+v", st)
	}

	rows[0].Price, rows[2].Price = 150, 50
	live := map[string]RuleView{"switch": {Stat: Stat{N: 30, Rate: 64, Base: 50}}}
	b := Brief{}
	ans := `{"summary":"x","verdicts":[{"s":"OLD","a":"switch","q":25,"into":"W2","why":"down vs up"},{"s":"OLD","a":"switch","q":1,"into":"OLD"},{"s":"W1","a":"switch","q":1,"into":"W2"}]}`
	if err := (&Service{}).parse(&b, ans, rows, sw, live); err != nil {
		t.Fatal(err)
	}
	if len(b.Verdicts) != 1 {
		t.Fatalf("verdicts %+v (switch into a held stock or out of an unowned one must be dropped)", b.Verdicts)
	}
	if v := b.Verdicts[0]; v.Qty != 10 || v.Into != "W2" || v.IntoQty != 30 || v.Rule != "switch" || v.Rate != 64 {
		t.Fatalf("switch verdict %+v", v)
	}
}

func TestDipPattern(t *testing.T) {
	var c []float64
	for i := 0; i < 200; i++ {
		c = append(c, 100+float64(i)*0.25) // rises to ~150
	}
	for i := 0; i < 60; i++ {
		c = append(c, 150-float64(i)*0.5) // falls to ~120
	}
	if drop, ok := dipAt(c, len(c)-1); !ok || drop > -15 {
		t.Fatalf("rise then fall: drop %.1f ok %v", drop, ok)
	}
	if _, ok := dipAt(line(300, 100, 1).C, 299); ok {
		t.Fatal("a steady rise is not a dip")
	}
	if _, ok := dipAt(line(300, 1000, -1).C, 299); ok {
		t.Fatal("a stock that never rose is not a dip")
	}
	// Fell then recovered: every dip case is higher 3 months later.
	for i := 0; i < 100; i++ {
		c = append(c, 120+float64(i))
	}
	if st := backtestDips([]Series{{T: make([]int64, len(c)), C: c}}); st.N == 0 || st.Up3m != 100 {
		t.Fatalf("dip backtest %+v", st)
	}
	if a := strings.Join(cliArgs("sonnet", "off", "sys", "WebSearch"), " "); !strings.Contains(a, "--tools WebSearch --system-prompt sys") || !strings.Contains(a, "--allowedTools WebSearch") {
		t.Fatalf("web search args: %s", a)
	}
}

func TestChatKeepsTen(t *testing.T) {
	db, _ := store.Open(filepath.Join(t.TempDir(), "t.db"))
	defer db.Close()
	s := &Service{DB: db}
	if len(s.chats()) != 0 {
		t.Fatal("chat should start empty")
	}
	var cs []Chat
	for i := 0; i < 12; i++ {
		cs = append(cs, Chat{Q: strconv.Itoa(i)})
	}
	s.saveChats(cs[len(cs)-10:])
	if got := s.chats(); len(got) != 10 || got[0].Q != "2" {
		t.Fatalf("history %+v", got)
	}
	rr := httptest.NewRecorder()
	s.chat(rr, httptest.NewRequest("POST", "/api/stocks/ask", strings.NewReader(`{"q":"  "}`)))
	if rr.Code != 400 {
		t.Fatalf("empty question: %d", rr.Code)
	}
	if f := s.facts(nil, nil, nil, 0); strings.Contains(f, "Return exactly") {
		t.Fatal("facts must not carry the brief's instructions")
	}
}

func TestParseActions(t *testing.T) {
	text, acts := parseActions("Added both.\nACTIONS: [{\"op\":\"watch_add\",\"symbol\":\"TCS\"},{\"op\":\"rm_rf\"},{\"op\":\"holding_set\",\"symbol\":\"INFY\",\"qty\":5,\"avg\":1500}]")
	if text != "Added both." || len(acts) != 2 || acts[1].Qty != 5 {
		t.Fatalf("%q %+v", text, acts)
	}
	if text, acts := parseActions("No change needed."); text != "No change needed." || acts != nil {
		t.Fatalf("%q %+v", text, acts)
	}
	if text, acts := parseActions("Oops ACTIONS: [broken"); acts != nil || !strings.Contains(text, "ACTIONS") {
		t.Fatalf("broken list should leave the answer alone: %q %+v", text, acts)
	}
}

func TestApplyActionsAllOrNothing(t *testing.T) {
	db, _ := store.Open(filepath.Join(t.TempDir(), "t.db"))
	defer db.Close()
	s := &Service{DB: db}
	_ = s.writeHoldings([]Holding{{Symbol: "AAA", Qty: 10, Avg: 100}, {Symbol: "BBB", Qty: 1, Avg: 50}})
	_ = s.writeWatch([]string{"WWW", "XXX"})
	// A bad time must stop every change, not just its own.
	if err := s.applyActions(context.Background(), []Action{{Op: "watch_remove", Symbol: "WWW"}, {Op: "set_times", Value: "25:00"}}); err == nil {
		t.Fatal("bad time accepted")
	}
	if _, ws, _ := s.holdings(); len(ws) != 2 {
		t.Fatalf("watchlist changed by a failed apply: %v", ws)
	}
	err := s.applyActions(context.Background(), []Action{
		{Op: "watch_remove", Symbol: "www"}, {Op: "holding_set", Symbol: "AAA", Qty: 12, Avg: 95}, {Op: "holding_remove", Symbol: "BBB"},
		{Op: "watch_add", Symbol: "BBB"}, {Op: "set_goal", Value: "7000"}, {Op: "set_times", Value: "08:00, 22:00"},
	})
	if err != nil {
		t.Fatal(err)
	}
	hs, ws, _ := s.holdings()
	if len(hs) != 1 || hs[0] != (Holding{Symbol: "AAA", Qty: 12, Avg: 95}) || strings.Join(ws, ",") != "BBB,XXX" {
		t.Fatalf("holdings %+v watch %v", hs, ws)
	}
	if s.setting("stocks_target") != "7000" || s.setting("stocks_times") != "08:00,22:00" {
		t.Fatal("settings not saved")
	}
	if err := s.applyActions(context.Background(), []Action{{Op: "holding_set", Symbol: "AAA", Qty: -1}}); err == nil {
		t.Fatal("negative quantity accepted")
	}
}

func TestApplyChatOnce(t *testing.T) {
	db, _ := store.Open(filepath.Join(t.TempDir(), "t.db"))
	defer db.Close()
	s := &Service{DB: db}
	_ = s.writeWatch([]string{"WWW"})
	at := time.Date(2026, 12, 15, 10, 0, 0, 123, time.UTC)
	s.saveChats([]Chat{{At: at, Q: "drop it", Actions: []Action{{Op: "watch_remove", Symbol: "WWW"}}}})
	body := `{"at":"` + at.Format(time.RFC3339Nano) + `","apply":true}`
	for i, want := range []int{200, 409} { // a second tap must not apply twice
		rr := httptest.NewRecorder()
		s.applyChat(rr, httptest.NewRequest("POST", "/api/stocks/ask/apply", strings.NewReader(body)))
		if rr.Code != want {
			t.Fatalf("tap %d: %d %s", i, rr.Code, rr.Body)
		}
	}
	if _, ws, _ := s.holdings(); len(ws) != 0 || s.chats()[0].Status != "applied" {
		t.Fatalf("watch %v status %q", ws, s.chats()[0].Status)
	}
}

func TestWatchlistSkipsHoldings(t *testing.T) {
	hs := []Holding{{Symbol: "DIVISLAB", Qty: 2, Avg: 5000}, {Symbol: "CIPLA", Qty: 1, Avg: 1}}
	got := notHeld(hs, []string{"CIPLA", "SUNPHARMA", "DIVISLAB", "TORNTPHARM"})
	if strings.Join(got, ",") != "SUNPHARMA,TORNTPHARM" {
		t.Fatalf("watchlist rows %v", got)
	}
}
