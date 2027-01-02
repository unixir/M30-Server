// Package activity tells the page which background tasks are running, so it can notify the owner when one finishes
// while they are on another page. It holds no state of its own: each service says whether it is busy right now.
package activity

import (
	"net/http"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

type task struct {
	id, label, done, to string
	admin               bool
	busy                func(uid int64) bool
}

type Registry struct{ tasks []task }

// Add registers a task. done is the notification text, to the page it opens. Admin-only tasks are hidden from members.
func (r *Registry) Add(id, label, done, to string, admin bool, busy func() bool) {
	r.AddOwn(id, label, done, to, admin, func(int64) bool { return busy() })
}

// AddOwn is Add for a task that each user has of their own.
func (r *Registry) AddOwn(id, label, done, to string, admin bool, busy func(uid int64) bool) {
	r.tasks = append(r.tasks, task{id, label, done, to, admin, busy})
}

type view struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Done    string `json:"done"`
	To      string `json:"to"`
	Running bool   `json:"running"`
}

func (r *Registry) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/activity", req(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		u := auth.FromContext(q.Context())
		out := []view{}
		if !u.Guest {
			for _, t := range r.tasks {
				if t.admin && !u.Admin {
					continue
				}
				out = append(out, view{t.id, t.label, t.done, t.to, t.busy(u.ID)})
			}
		}
		httpx.JSON(w, http.StatusOK, out)
	})))
}
