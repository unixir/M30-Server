package stocks

import (
	"encoding/json"
	"fmt"
	"net/http"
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
}

const chatSystem = `You are a careful stock analyst talking with one Indian retail investor (NSE) about their portfolio, given as tables. Answer in plain English, under 150 words, no JSON or tables. Use the numbers given; search the web only when the question needs recent news. Never invent probabilities: quote the measured rates given. You cannot place trades. Every trade costs about 0.2% and gains on shares held under a year are taxed at 20%.`

func (s *Service) chats() []Chat {
	var cs []Chat
	_ = json.Unmarshal([]byte(s.setting("stocks_chat")), &cs)
	return cs
}

// chat answers one question about the portfolio. The last two exchanges go along so follow-ups make sense; the
// newest 10 are kept so the answer survives a reload.
func (s *Service) chat(w http.ResponseWriter, r *http.Request) {
	var in struct{ Q string }
	if !httpx.Read(w, r, &in) {
		return
	}
	if in.Q = strings.TrimSpace(in.Q); in.Q == "" || len(in.Q) > 1000 {
		httpx.Error(w, 400, "ask a question (up to 1000 characters)")
		return
	}
	rows, all, total, err := s.table(r.Context())
	if err != nil {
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
	if b, ok := s.lastBrief(); ok {
		fmt.Fprintf(&p, "LAST BRIEF (%s): %s\n", b.At.Format("2 Jan 15:04"), b.Summary)
	}
	hist := s.chats()
	for _, c := range hist[max(0, len(hist)-2):] {
		fmt.Fprintf(&p, "EARLIER Q: %s\nEARLIER A: %s\n", c.Q, c.A)
	}
	fmt.Fprintf(&p, "QUESTION: %s\n", in.Q)
	answer, tin, tout, err := s.ask(r.Context(), chatSystem, p.String(), "WebSearch", 5*time.Minute)
	if err != nil {
		httpx.Error(w, 502, err.Error())
		return
	}
	c := Chat{At: time.Now(), Q: in.Q, A: strings.TrimSpace(answer), TokensIn: tin, TokensOut: tout}
	hist = append(hist, c)
	s.saveChats(hist[max(0, len(hist)-10):])
	httpx.JSON(w, 200, c)
}

func (s *Service) clearChat(w http.ResponseWriter, _ *http.Request) {
	s.saveChats([]Chat{})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) saveChats(cs []Chat) {
	b, _ := json.Marshal(cs)
	_, _ = s.DB.Exec(`INSERT INTO settings(key,value) VALUES('stocks_chat',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(b))
}
