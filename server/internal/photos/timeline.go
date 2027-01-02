package photos

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

const recentPhotos = 200

type Photo struct {
	ID    int64  `json:"id"`
	Path  string `json:"path"`
	Taken int64  `json:"taken"`
	Kind  string `json:"kind"`
	Fav   bool   `json:"fav"`
	V     string `json:"v"` // the start of its sha: another picture, another address (ids are used again)
}

// tabFilter returns the condition for a tab of the timeline.
func tabFilter(tab string, now time.Time) (where string, args []any, ok bool) {
	switch tab {
	case "", "recent":
		return "1=1", nil, true
	case "favorites":
		return "EXISTS(SELECT 1 FROM photo_favorites f WHERE f.user_id=p.user_id AND f.sha=p.sha)", nil, true
	case "videos":
		return "kind='video'", nil, true
	case "images":
		return "kind='image'", nil, true
	case "layouts": // photo grids that were made in the gallery
		return "path LIKE 'Layouts/%'", nil, true
	case "screenshots":
		return "path LIKE '%screenshot%'", nil, true // LIKE ignores upper and lower case
	case "onthisday":
		days := []string{"1=0"}
		for y := 1990; y < now.Year(); y++ {
			d := time.Date(y, now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			if d.Day() != now.Day() {
				continue // 29 February
			}
			days, args = append(days, "taken>=? AND taken<?"), append(args, d.Unix(), d.AddDate(0, 0, 1).Unix())
		}
		return "(" + strings.Join(days, " OR ") + ")", args, true
	}
	return "", nil, false
}

// list returns the timeline or one of its tabs, newest first, one entry per unique file content.
// Paging: ?before=<taken unix>&beforeId=<id>&limit=N. The recent tab has the last uploads and no paging.
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	u, q := auth.FromContext(r.Context()), r.URL.Query()
	where, args, ok := tabFilter(q.Get("tab"), time.Now())
	if !ok {
		httpx.Error(w, 400, "unknown tab")
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	number := func(k string) int64 {
		if n, err := strconv.ParseInt(q.Get(k), 10, 64); err == nil {
			return n
		}
		return 1 << 62
	}
	before, beforeID, order := number("before"), number("beforeId"), "taken DESC, id DESC"
	if q.Get("tab") == "recent" {
		before, beforeID, order, limit = 1<<62, 1<<62, "id DESC", recentPhotos
	}
	where = `FROM photos p WHERE user_id=? AND id IN (SELECT MIN(id) FROM photos WHERE user_id=? GROUP BY sha) AND ` + where
	args = append([]any{u.ID, u.ID}, args...)
	var total int
	if failed(w, s.DB.QueryRow(`SELECT COUNT(*) `+where, args...).Scan(&total)) {
		return
	}
	if q.Get("tab") == "recent" {
		total = min(total, recentPhotos)
	}
	rows, err := s.DB.Query(`SELECT id,path,taken,kind,substr(sha,1,8),EXISTS(SELECT 1 FROM photo_favorites f WHERE f.user_id=p.user_id AND f.sha=p.sha) `+
		where+` AND (taken<? OR (taken=? AND id<?)) ORDER BY `+order+` LIMIT ?`, append(args, before, before, beforeID, limit)...)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		if failed(w, rows.Scan(&p.ID, &p.Path, &p.Taken, &p.Kind, &p.V, &p.Fav)) {
			return
		}
		out = append(out, p)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, map[string]any{"photos": out, "total": total})
	}
}

// favorite marks photos, or takes the mark away: {ids, on}.
func (s *Service) favorite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []int64
		On  bool
	}
	if !httpx.Read(w, r, &b) {
		return
	}
	ids, ok := idList(w, b.IDs)
	if !ok {
		return
	}
	uid := auth.FromContext(r.Context()).ID
	query, args := `DELETE FROM photo_favorites WHERE user_id=? AND sha IN
		(SELECT sha FROM photos WHERE user_id=? AND id IN (SELECT value FROM json_each(?)))`, []any{uid, uid, ids}
	if b.On {
		query, args = `INSERT OR IGNORE INTO photo_favorites(user_id,sha,at) SELECT DISTINCT user_id,sha,? FROM photos
			WHERE user_id=? AND id IN (SELECT value FROM json_each(?))`, []any{time.Now().Unix(), uid, ids}
	}
	if _, err := s.DB.Exec(query, args...); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// months lists the months that have photos, newest first, each with its newest photo.
func (s *Service) months(w http.ResponseWriter, r *http.Request) {
	uid := auth.FromContext(r.Context()).ID
	rows, err := s.DB.Query(`SELECT MIN(id),taken,substr(sha,1,8) FROM photos WHERE user_id=? GROUP BY sha ORDER BY taken DESC`, uid)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	type month struct {
		Year  int    `json:"year"`
		Month int    `json:"month"`
		Count int    `json:"count"`
		Cover int64  `json:"cover"`
		V     string `json:"v"`    // of the cover
		Last  int64  `json:"last"` // when the newest one was taken
	}
	out := []month{}
	for rows.Next() {
		var id, taken int64
		var v string
		if failed(w, rows.Scan(&id, &taken, &v)) {
			return
		}
		t := time.Unix(taken, 0)
		if n := len(out); n == 0 || out[n-1].Year != t.Year() || out[n-1].Month != int(t.Month()) {
			out = append(out, month{t.Year(), int(t.Month()), 0, id, v, taken})
		}
		out[len(out)-1].Count++
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, out)
	}
}
