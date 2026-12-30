package photos

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

// canSee is true for the owner and the members of collection c; it takes the user's id twice.
const canSee = `(c.user_id=? OR EXISTS(SELECT 1 FROM collection_members m WHERE m.collection_id=c.id AND m.user_id=?))`

func (s *Service) sharingRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/photos/people", req(http.HandlerFunc(s.people)))
	mux.Handle("GET /api/collections/{id}/members", req(s.ownCollection(s.members)))
	mux.Handle("PUT /api/collections/{id}/members/{uid}", req(s.ownCollection(s.setMember)))
	mux.Handle("DELETE /api/collections/{id}/members/{uid}", req(http.HandlerFunc(s.dropMember)))
	mux.Handle("GET /api/collections/{id}/photos/{pid}/{variant}", req(http.HandlerFunc(s.sharedPicture)))
}

type person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

func (s *Service) sendPeople(w http.ResponseWriter, query string, args ...any) {
	rows, err := s.DB.Query(query, args...)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	out := []person{}
	for rows.Next() {
		var p person
		if failed(w, rows.Scan(&p.ID, &p.Name, &p.Role)) {
			return
		}
		out = append(out, p)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, out)
	}
}

func (s *Service) people(w http.ResponseWriter, r *http.Request) {
	s.sendPeople(w, `SELECT id,name,'' FROM users WHERE guest=0 AND id<>? ORDER BY name`, auth.FromContext(r.Context()).ID)
}

func (s *Service) members(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	s.sendPeople(w, `SELECT u.id,u.name,m.role FROM collection_members m JOIN users u ON u.id=m.user_id WHERE m.collection_id=? ORDER BY u.name`, cid)
}

func (s *Service) setMember(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	var b struct{ Role string }
	if !httpx.Read(w, r, &b) {
		return
	}
	if b.Role != "view" && b.Role != "add" {
		httpx.Error(w, 400, "role must be view or add")
		return
	}
	member, _ := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	res, err := s.DB.Exec(`INSERT INTO collection_members(collection_id,user_id,role,at) SELECT ?,id,?,? FROM users WHERE id=? AND guest=0 AND id<>?
		ON CONFLICT(collection_id,user_id) DO UPDATE SET role=excluded.role`, cid, b.Role, time.Now().Unix(), member, uid)
	if failed(w, err) {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Error(w, 400, "you can't share with this person")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropMember is for the owner, and for members who leave. Their photos leave with them.
func (s *Service) dropMember(w http.ResponseWriter, r *http.Request) {
	me := auth.FromContext(r.Context()).ID
	cid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	member, _ := strconv.ParseInt(r.PathValue("uid"), 10, 64)
	tx, err := s.DB.Begin()
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM collection_members WHERE collection_id=? AND user_id=?
		AND (user_id=? OR EXISTS(SELECT 1 FROM collections c WHERE c.id=collection_id AND c.user_id=?))`, cid, member, me, me)
	if failed(w, err) {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Error(w, 404, "not found")
		return
	}
	if _, err := tx.Exec(`DELETE FROM collection_photos WHERE collection_id=? AND owner_id=?`, cid, member); failed(w, err) {
		return
	}
	if !failed(w, tx.Commit()) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// sharedPicture serves a photo of a collection to everybody who may see that collection. Pictures of somebody else
// are converted, because the original holds the place where it was taken; only the collection's owner can allow
// that, and only for their own photos.
func (s *Service) sharedPicture(w http.ResponseWriter, r *http.Request) {
	me := auth.FromContext(r.Context()).ID
	cid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	pid, _ := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	variant, size := r.PathValue("variant"), map[string]int{"thumb": 400, "view": 2048}[r.PathValue("variant")]
	var rel, kind, owner string
	var original bool
	err := s.DB.QueryRow(`SELECT p.path,p.kind,u.name,p.user_id=? OR (c.show_location=1 AND p.user_id=c.user_id)
		FROM collections c JOIN collection_photos cp ON cp.collection_id=c.id
		JOIN photos p ON p.user_id=cp.owner_id AND p.sha=cp.sha JOIN users u ON u.id=p.user_id
		WHERE c.id=? AND p.id=? AND `+canSee, me, cid, pid, me, me).Scan(&rel, &kind, &owner, &original)
	if err == sql.ErrNoRows || err == nil && size == 0 {
		httpx.Error(w, 404, "photo not found")
		return
	} else if failed(w, err) {
		return
	}
	file, err := drive.SafeJoin(s.home(owner), rel)
	if failed(w, err) {
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	if variant == "view" && (kind == "video" || original && !needsPreview[strings.ToLower(filepath.Ext(rel))]) {
		drive.ServeFile(w, r, file, true)
		return
	}
	out := s.cachePath(pid, variant)
	if err := s.render(file, out, kind, size); err != nil {
		httpx.Error(w, 500, "preview failed")
		return
	}
	http.ServeFile(w, r, out)
}
