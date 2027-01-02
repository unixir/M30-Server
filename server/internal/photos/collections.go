package photos

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"m30cloud/internal/auth"
	"m30cloud/internal/httpx"
)

const maxIDs = 1000

func (s *Service) collectionRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/collections", req(http.HandlerFunc(s.collections)))
	mux.Handle("POST /api/collections", req(http.HandlerFunc(s.newCollection)))
	own := func(pattern string, h func(w http.ResponseWriter, r *http.Request, uid, cid int64)) {
		mux.Handle(pattern, req(s.ownCollection(h)))
	}
	own("PUT /api/collections/{id}", s.editCollection)
	own("DELETE /api/collections/{id}", s.dropCollection)
	mux.Handle("GET /api/collections/{id}/photos", req(http.HandlerFunc(s.collectionPhotos)))
	mux.Handle("POST /api/collections/{id}/photos", req(http.HandlerFunc(s.addToCollection)))
	mux.Handle("POST /api/collections/{id}/remove", req(http.HandlerFunc(s.removeFromCollection)))
}

// ownCollection lets only the owner through; for anybody else the collection doesn't exist.
func (s *Service) ownCollection(h func(w http.ResponseWriter, r *http.Request, uid, cid int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := auth.FromContext(r.Context()).ID
		cid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		err := s.DB.QueryRow(`SELECT id FROM collections WHERE id=? AND user_id=?`, cid, uid).Scan(&cid)
		if err == sql.ErrNoRows {
			httpx.Error(w, 404, "collection not found")
		} else if !failed(w, err) {
			h(w, r, uid, cid)
		}
	}
}

// role is what the user may do in a collection: "owner", "add" or "view". Without a role it doesn't exist for them (404).
func (s *Service) role(w http.ResponseWriter, r *http.Request) (uid, cid int64, role string) {
	uid = auth.FromContext(r.Context()).ID
	cid, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.DB.QueryRow(`SELECT CASE WHEN c.user_id=? THEN 'owner' ELSE m.role END FROM collections c
		LEFT JOIN collection_members m ON m.collection_id=c.id AND m.user_id=? WHERE c.id=? AND (c.user_id=? OR m.role IS NOT NULL)`,
		uid, uid, cid, uid).Scan(&role)
	if err == sql.ErrNoRows {
		httpx.Error(w, 404, "collection not found")
	} else {
		failed(w, err)
	}
	return uid, cid, role
}

func failed(w http.ResponseWriter, err error) bool {
	if err != nil {
		httpx.Error(w, 500, err.Error())
	}
	return err != nil
}

func goodName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 120 {
		httpx.Error(w, 400, "the name must have 1 to 120 characters")
		return "", false
	}
	return name, true
}

// idList turns ids into the JSON that SQLite's json_each reads.
func idList(w http.ResponseWriter, ids []int64) (string, bool) {
	if len(ids) > maxIDs {
		httpx.Error(w, 400, "at most 1000 photos at a time")
		return "", false
	}
	b, _ := json.Marshal(ids)
	return string(b), true
}

func readIDs(w http.ResponseWriter, r *http.Request) (string, bool) {
	var b struct{ IDs []int64 }
	if !httpx.Read(w, r, &b) {
		return "", false
	}
	return idList(w, b.IDs)
}

func (s *Service) collections(w http.ResponseWriter, r *http.Request) {
	uid := auth.FromContext(r.Context()).ID
	rows, err := s.DB.Query(`SELECT c.id, c.name, COUNT(DISTINCT p.user_id||p.sha),
		COALESCE((SELECT q.id FROM collection_photos cq JOIN photos q ON q.user_id=cq.owner_id AND q.sha=cq.sha
			WHERE cq.collection_id=c.id ORDER BY q.sha=c.cover_sha DESC, q.taken DESC, q.id DESC LIMIT 1), 0),
		(SELECT name FROM users WHERE id=c.user_id), (SELECT COUNT(*) FROM collection_members m WHERE m.collection_id=c.id),
		CASE WHEN c.user_id=? THEN 'owner' ELSE (SELECT role FROM collection_members m WHERE m.collection_id=c.id AND m.user_id=?) END,
		c.show_location
		FROM collections c
		LEFT JOIN collection_photos cp ON cp.collection_id=c.id
		LEFT JOIN photos p ON p.user_id=cp.owner_id AND p.sha=cp.sha
		WHERE `+canSee+` GROUP BY c.id ORDER BY c.created DESC, c.id DESC`, uid, uid, uid, uid)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	type item struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Count int    `json:"count"`
		Cover int64  `json:"cover"`
		Owner string `json:"owner"`
		With  int    `json:"with"` // how many people it is shared with
		Role  string `json:"role"`
		Place bool   `json:"place"`
	}
	out := []item{}
	for rows.Next() {
		var c item
		if failed(w, rows.Scan(&c.ID, &c.Name, &c.Count, &c.Cover, &c.Owner, &c.With, &c.Role, &c.Place)) {
			return
		}
		out = append(out, c)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, out)
	}
}

// addPhotos adds the user's own photos among ids; others don't match and are left out.
const addPhotos = `INSERT OR IGNORE INTO collection_photos(collection_id,owner_id,sha,added_by,at)
	SELECT DISTINCT ?,user_id,sha,user_id,? FROM photos WHERE user_id=? AND id IN (SELECT value FROM json_each(?))`

// Photo grids made in the gallery are saved under this name and go into a collection of their own.
const (
	gridPrefix     = "Layouts/Grid_"
	gridCollection = "Grid Maker"
)

// collectGrid puts a new photo grid into the user's collection for them, and makes that when it isn't there.
func (s *Service) collectGrid(uid int64, sha string) error {
	now := time.Now().Unix()
	if _, err := s.DB.Exec(`INSERT INTO collections(user_id,name,created) SELECT ?,?,?
		WHERE NOT EXISTS(SELECT 1 FROM collections WHERE user_id=? AND name=?)`, uid, gridCollection, now, uid, gridCollection); err != nil {
		return err
	}
	_, err := s.DB.Exec(`INSERT OR IGNORE INTO collection_photos(collection_id,owner_id,sha,added_by,at)
		SELECT MIN(id),user_id,?,user_id,? FROM collections WHERE user_id=? AND name=? GROUP BY user_id`, sha, now, uid, gridCollection)
	return err
}

func (s *Service) newCollection(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string
		IDs  []int64
	}
	if !httpx.Read(w, r, &b) {
		return
	}
	name, ok := goodName(w, b.Name)
	if !ok {
		return
	}
	ids, ok := idList(w, b.IDs)
	if !ok {
		return
	}
	uid, now := auth.FromContext(r.Context()).ID, time.Now().Unix()
	tx, err := s.DB.Begin()
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO collections(user_id,name,created) VALUES(?,?,?)`, uid, name, now)
	if failed(w, err) {
		return
	}
	cid, _ := res.LastInsertId()
	if _, err := tx.Exec(addPhotos, cid, now, uid, ids); failed(w, err) {
		return
	}
	if !failed(w, tx.Commit()) {
		httpx.JSON(w, 200, map[string]int64{"id": cid})
	}
}

func (s *Service) editCollection(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	var b struct {
		Name  *string
		Cover int64
		Place *bool // members may see where the owner's photos were taken
	}
	if !httpx.Read(w, r, &b) {
		return
	}
	var sha *string
	if b.Cover != 0 {
		err := s.DB.QueryRow(`SELECT p.sha FROM photos p JOIN collection_photos cp ON cp.owner_id=p.user_id AND cp.sha=p.sha
			WHERE p.id=? AND cp.collection_id=?`, b.Cover, cid).Scan(&sha)
		if err == sql.ErrNoRows {
			httpx.Error(w, 400, "the cover must be a photo of this collection")
			return
		} else if failed(w, err) {
			return
		}
	}
	if b.Name != nil {
		name, ok := goodName(w, *b.Name)
		if !ok {
			return
		}
		b.Name = &name
	}
	_, err := s.DB.Exec(`UPDATE collections SET name=COALESCE(?,name), cover_sha=COALESCE(?,cover_sha),
		show_location=COALESCE(?,show_location) WHERE id=?`, b.Name, sha, b.Place, cid)
	if !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) dropCollection(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	if _, err := s.DB.Exec(`DELETE FROM collections WHERE id=?`, cid); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) collectionPhotos(w http.ResponseWriter, r *http.Request) {
	uid, cid, role := s.role(w, r)
	if role == "" {
		return
	}
	var name string
	if failed(w, s.DB.QueryRow(`SELECT name FROM collections WHERE id=?`, cid).Scan(&name)) {
		return
	}
	rows, err := s.DB.Query(`SELECT p.id,p.taken,p.kind,p.user_id=?,u.name,CASE WHEN p.user_id=? THEN p.path ELSE '' END,substr(p.sha,1,8)
		FROM photos p JOIN users u ON u.id=p.user_id WHERE p.id IN
		(SELECT MIN(p.id) FROM collection_photos cp JOIN photos p ON p.user_id=cp.owner_id AND p.sha=cp.sha
			WHERE cp.collection_id=? GROUP BY p.user_id, p.sha)
		ORDER BY p.taken DESC, p.id DESC`, uid, uid, cid)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	type item struct {
		ID    int64  `json:"id"`
		Taken int64  `json:"taken"`
		Kind  string `json:"kind"`
		Mine  bool   `json:"mine"`
		By    string `json:"by"`
		Path  string `json:"path,omitempty"` // only of my own
		V     string `json:"v"`
	}
	out := []item{}
	for rows.Next() {
		var p item
		if failed(w, rows.Scan(&p.ID, &p.Taken, &p.Kind, &p.Mine, &p.By, &p.Path, &p.V)) {
			return
		}
		out = append(out, p)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, map[string]any{"name": name, "role": role, "photos": out})
	}
}

// addToCollection adds the caller's own photos.
func (s *Service) addToCollection(w http.ResponseWriter, r *http.Request) {
	uid, cid, role := s.role(w, r)
	if role == "" {
		return
	}
	if role == "view" {
		httpx.Error(w, 403, "you can only look at this collection")
		return
	}
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	if _, err := s.DB.Exec(addPhotos, cid, time.Now().Unix(), uid, ids); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// removeFromCollection: the owner takes out any photo, members only their own.
func (s *Service) removeFromCollection(w http.ResponseWriter, r *http.Request) {
	uid, cid, role := s.role(w, r)
	if role == "" {
		return
	}
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	if _, err := s.DB.Exec(`DELETE FROM collection_photos WHERE collection_id=? AND (owner_id=? OR ?='owner') AND (owner_id,sha) IN
		(SELECT user_id,sha FROM photos WHERE id IN (SELECT value FROM json_each(?)))`, cid, uid, role, ids); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
