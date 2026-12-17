package stocks

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/httpx"
)

type Chat struct {
	At        time.Time `json:"at"`
	Q         string    `json:"q"`
	A         string    `json:"a"`
	TokensIn  int       `json:"tokensIn"`
	TokensOut int       `json:"tokensOut"`
	Images    int       `json:"images,omitempty"` // screenshots sent with the question (not kept)
	Actions   []Action  `json:"actions,omitempty"`
	Status    string    `json:"status,omitempty"` // for Actions: "" waiting, "applied", "dismissed"
	Error     string    `json:"error,omitempty"`  // why there is no answer
	ApplyErr  string    `json:"applyErr,omitempty"`
}

// Action is one change Claude proposes to the page. Nothing happens until the user taps Apply.
type Action struct {
	Op     string  `json:"op"` // watch_add | watch_remove | holding_set | holding_remove | set_goal | set_times | run_brief | find_dips
	Symbol string  `json:"symbol,omitempty"`
	Qty    float64 `json:"qty,omitempty"`
	Avg    float64 `json:"avg,omitempty"`
	Value  string  `json:"value,omitempty"` // set_goal: rupees; set_times: "07:00,23:30"
}

var ops = []string{"watch_add", "watch_remove", "holding_set", "holding_remove", "set_goal", "set_times", "run_brief", "find_dips"}

const chatSystem = `You are a careful stock analyst talking with one Indian retail investor (NSE) about their portfolio, given as tables. Answer in plain English, under 200 words, no JSON or tables in the answer. Use the numbers given; search the web only when the question needs recent news. Never invent probabilities: quote the measured rates given. You cannot place trades. Every trade costs about 0.2% and gains on shares held under a year are taxed at 20%. Screenshots may be attached: read stock names, quantities and prices from them carefully and say if anything is unreadable.
You can also change the user's stocks page, but only when the user asks you to (e.g. "add these to my watchlist", "update my holdings from this screenshot"). Then end your answer with one line: ACTIONS: followed by a JSON array, using only these operations:
{"op":"watch_add","symbol":"TCS"} {"op":"watch_remove","symbol":"TCS"}
{"op":"holding_set","symbol":"TCS","qty":10,"avg":3500.5} (adds or replaces a holding; avg = average buy price per share)
{"op":"holding_remove","symbol":"TCS"}
{"op":"set_goal","value":"5000"} (monthly goal in rupees) {"op":"set_times","value":"07:00,23:30"} (brief run times)
{"op":"run_brief"} {"op":"find_dips"}
Use NSE symbols. The user reviews the list and taps Apply, so say in the answer what you propose. Never add the ACTIONS line if the user did not ask for a change.`

func (s *Service) chats() []Chat {
	var cs []Chat
	_ = json.Unmarshal([]byte(s.setting("stocks_chat")), &cs)
	return cs
}

var imgTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// chat answers one question about the portfolio, with up to 4 screenshots. The last two exchanges go along so
// follow-ups make sense; the newest 10 are kept. The answer is written in the background (with screenshots and deep
// thinking it can take many minutes, longer than a phone keeps a request open) and lands in the history, which the
// page polls; a failure lands there too, with its reason.
func (s *Service) chat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Q      string
		Images []Image
	}
	// Screenshots make the body bigger than httpx.Read allows.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<20)).Decode(&in); err != nil {
		httpx.Error(w, 400, "invalid request (screenshots are limited to 4, about 5 MB each)")
		return
	}
	if in.Q = strings.TrimSpace(in.Q); in.Q == "" || len(in.Q) > 1000 {
		httpx.Error(w, 400, "ask a question (up to 1000 characters)")
		return
	}
	if len(in.Images) > 4 {
		httpx.Error(w, 400, "at most 4 screenshots")
		return
	}
	for _, im := range in.Images {
		b, err := base64.StdEncoding.DecodeString(im.Data)
		if !slices.Contains(imgTypes, im.Type) || err != nil || len(b) < 100 || len(b) > 5<<20 {
			httpx.Error(w, 400, "screenshots must be PNG, JPEG, WebP or GIF images under 5 MB")
			return
		}
		log.Printf("stocks: screenshot %s, %d KB", im.Type, len(b)>>10) // so a "blank screenshot" answer can be checked
	}
	s.mu.Lock()
	busy := s.asking != ""
	if !busy {
		s.asking = in.Q
	}
	s.mu.Unlock()
	if busy {
		httpx.Error(w, 409, "still answering your last question")
		return
	}
	done := func() { s.mu.Lock(); s.asking = ""; s.mu.Unlock() }
	rows, all, total, err := s.table(r.Context())
	if err != nil {
		done()
		httpx.Error(w, 500, err.Error())
		return
	}
	s.mu.Lock()
	bt := s.stats
	s.mu.Unlock()
	if bt == nil {
		bt = backtest(all)
	}
	live := map[string]RuleView{}
	for _, v := range s.ruleStats(bt) {
		live[v.Rule] = v
	}
	var sigs []Signal
	for _, x := range rows {
		sigs = append(sigs, x.Sig...)
	}
	var p strings.Builder
	p.WriteString(s.facts(rows, sigs, live, total))
	fmt.Fprintf(&p, "SETTINGS: monthly goal %s rupees, brief run times %s\n", s.setting("stocks_target"), s.setting("stocks_times"))
	if b, ok := s.lastBrief(); ok {
		fmt.Fprintf(&p, "LAST BRIEF (%s): %s\n", b.At.Format("2 Jan 15:04"), b.Summary)
	}
	hist := s.chats()
	hist = slices.DeleteFunc(hist, func(c Chat) bool { return c.Error != "" })
	for _, c := range hist[max(0, len(hist)-2):] {
		fmt.Fprintf(&p, "EARLIER Q: %s\nEARLIER A: %s\n", c.Q, c.A)
	}
	if len(in.Images) > 0 {
		fmt.Fprintf(&p, "%d screenshot(s) attached.\n", len(in.Images))
	}
	fmt.Fprintf(&p, "QUESTION: %s\n", in.Q)
	go func() {
		defer done()
		answer, tin, tout, err := s.askWith(context.Background(), chatSystem, p.String(), "WebSearch", 15*time.Minute, in.Images)
		c := Chat{At: time.Now(), Q: in.Q, TokensIn: tin, TokensOut: tout, Images: len(in.Images)}
		if err != nil {
			log.Printf("stocks: question failed: %v", err)
			c.Error = err.Error()
		} else {
			c.A, c.Actions = parseActions(answer)
		}
		hist := append(s.chats(), c) // read again: an Apply or Clear may have happened meanwhile
		s.saveChats(hist[max(0, len(hist)-10):])
	}()
	httpx.JSON(w, 202, map[string]string{"asking": in.Q})
}

// parseActions splits a trailing "ACTIONS: [...]" line off the answer. Unknown operations are dropped; an
// unreadable list is dropped too, leaving the answer as written.
func parseActions(answer string) (string, []Action) {
	answer = strings.TrimSpace(answer)
	i := strings.LastIndex(answer, "ACTIONS:")
	if i < 0 {
		return answer, nil
	}
	raw := answer[i+len("ACTIONS:"):]
	a, b := strings.Index(raw, "["), strings.LastIndex(raw, "]")
	var all []Action
	if a < 0 || b < a || json.Unmarshal([]byte(raw[a:b+1]), &all) != nil {
		return answer, nil
	}
	var acts []Action
	for _, x := range all {
		if slices.Contains(ops, x.Op) && len(acts) < 60 {
			x.Symbol = strings.TrimSpace(x.Symbol)
			acts = append(acts, x)
		}
	}
	return strings.TrimSpace(strings.TrimRight(answer[:i], "` \n")), acts
}

// applyChat applies or dismisses the changes proposed in one answer, identified by its time.
func (s *Service) applyChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At    time.Time
		Apply bool
	}
	if !httpx.Read(w, r, &in) {
		return
	}
	hist := s.chats()
	i := slices.IndexFunc(hist, func(c Chat) bool { return c.At.Equal(in.At) })
	if i < 0 || len(hist[i].Actions) == 0 || hist[i].Status != "" {
		httpx.Error(w, 409, "nothing waiting to apply for that answer")
		return
	}
	c := &hist[i]
	c.Status = "dismissed"
	if in.Apply {
		if err := s.applyActions(r.Context(), c.Actions); err != nil {
			c.ApplyErr = err.Error() // nothing was changed; the user can still apply after fixing, or dismiss
			s.saveChats(hist)
			httpx.Error(w, 400, err.Error())
			return
		}
		c.Status, c.ApplyErr = "applied", ""
	}
	s.saveChats(hist)
	httpx.JSON(w, 200, *c)
}

// applyActions checks every change first and writes nothing unless all of them are valid, with the same limits as
// editing the page by hand.
func (s *Service) applyActions(ctx context.Context, acts []Action) error {
	hs, ws, err := s.holdings()
	if err != nil {
		return err
	}
	settings := map[string]string{}
	var brief, dips bool
	// resolve turns a symbol or name into the page's symbol; one on the page before these changes needs no lookup.
	known := slices.Clone(ws)
	for _, h := range hs {
		known = append(known, h.Symbol)
	}
	resolve := func(sym string) (string, error) {
		if c := cleanSym(sym); slices.Contains(known, c) {
			return c, nil
		}
		return s.resolve(ctx, sym)
	}
	for _, a := range acts {
		switch a.Op {
		case "watch_add", "watch_remove", "holding_set", "holding_remove":
			sym, err := resolve(a.Symbol)
			if err != nil {
				return err
			}
			switch a.Op {
			case "watch_add":
				if !slices.Contains(ws, sym) {
					ws = append(ws, sym)
				}
			case "watch_remove":
				ws = slices.DeleteFunc(ws, func(x string) bool { return x == sym })
			case "holding_set":
				if a.Qty <= 0 || a.Qty > 1e7 || a.Avg < 0 || a.Avg > 1e7 || math.IsNaN(a.Qty+a.Avg) {
					return fmt.Errorf("%s: quantity must be above 0 and the buy price 0 or more", sym)
				}
				hs = slices.DeleteFunc(hs, func(h Holding) bool { return h.Symbol == sym })
				hs = append(hs, Holding{Symbol: sym, Qty: a.Qty, Avg: a.Avg})
			case "holding_remove":
				hs = slices.DeleteFunc(hs, func(h Holding) bool { return h.Symbol == sym })
			}
		case "set_goal":
			if !validTarget(a.Value) {
				return errors.New("monthly goal must be a whole number of rupees")
			}
			n, _ := strconv.Atoi(a.Value)
			settings["stocks_target"] = strconv.Itoa(n)
		case "set_times":
			t, err := cleanTimes(a.Value)
			if err != nil {
				return err
			}
			settings["stocks_times"] = t
		case "run_brief":
			brief = true
		case "find_dips":
			dips = true
		}
	}
	if len(hs) > 50 {
		return errors.New("that would make more than 50 holdings")
	}
	if len(ws) > 30 {
		return errors.New("that would make more than 30 watchlist stocks")
	}
	if err := s.writeHoldings(hs); err != nil {
		return err
	}
	if err := s.writeWatch(ws); err != nil {
		return err
	}
	for k, v := range settings {
		if err := s.putSetting(k, v); err != nil {
			return err
		}
	}
	if brief {
		go s.run(context.Background(), "manual")
	}
	if dips {
		_ = s.startDips() // already running is fine
	}
	return nil
}

func (s *Service) clearChat(w http.ResponseWriter, _ *http.Request) {
	s.saveChats([]Chat{})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) saveChats(cs []Chat) {
	b, _ := json.Marshal(cs)
	_, _ = s.DB.Exec(`INSERT INTO settings(key,value) VALUES('stocks_chat',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
}
