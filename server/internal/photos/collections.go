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
	own("GET /api/collections/{id}/photos", s.collectionPhotos)
	own("POST /api/collections/{id}/photos", s.addToCollection)
	own("POST /api/collections/{id}/remove", s.removeFromCollection)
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
	rows, err := s.DB.Query(`SELECT c.id, c.name, COUNT(DISTINCT p.sha),
		COALESCE((SELECT q.id FROM collection_photos cq JOIN photos q ON q.user_id=cq.owner_id AND q.sha=cq.sha
			WHERE cq.collection_id=c.id ORDER BY q.sha=c.cover_sha DESC, q.taken DESC, q.id DESC LIMIT 1), 0)
		FROM collections c
		LEFT JOIN collection_photos cp ON cp.collection_id=c.id
		LEFT JOIN photos p ON p.user_id=cp.owner_id AND p.sha=cp.sha
		WHERE c.user_id=? GROUP BY c.id ORDER BY c.created DESC, c.id DESC`, auth.FromContext(r.Context()).ID)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	type item struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Count int    `json:"count"`
		Cover int64  `json:"cover"`
	}
	out := []item{}
	for rows.Next() {
		var c item
		if failed(w, rows.Scan(&c.ID, &c.Name, &c.Count, &c.Cover)) {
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
	_, err := s.DB.Exec(`UPDATE collections SET name=COALESCE(?,name), cover_sha=COALESCE(?,cover_sha) WHERE id=?`, b.Name, sha, cid)
	if !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) dropCollection(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	if _, err := s.DB.Exec(`DELETE FROM collections WHERE id=?`, cid); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) collectionPhotos(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	var name string
	if failed(w, s.DB.QueryRow(`SELECT name FROM collections WHERE id=?`, cid).Scan(&name)) {
		return
	}
	rows, err := s.DB.Query(`SELECT id,path,taken,kind FROM photos WHERE id IN
		(SELECT MIN(p.id) FROM collection_photos cp JOIN photos p ON p.user_id=cp.owner_id AND p.sha=cp.sha
			WHERE cp.collection_id=? GROUP BY p.user_id, p.sha)
		ORDER BY taken DESC, id DESC`, cid)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		if failed(w, rows.Scan(&p.ID, &p.Path, &p.Taken, &p.Kind)) {
			return
		}
		out = append(out, p)
	}
	if !failed(w, rows.Err()) {
		httpx.JSON(w, 200, map[string]any{"name": name, "photos": out})
	}
}

func (s *Service) addToCollection(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	if _, err := s.DB.Exec(addPhotos, cid, time.Now().Unix(), uid, ids); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) removeFromCollection(w http.ResponseWriter, r *http.Request, uid, cid int64) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	if _, err := s.DB.Exec(`DELETE FROM collection_photos WHERE collection_id=? AND owner_id=? AND sha IN
		(SELECT sha FROM photos WHERE user_id=? AND id IN (SELECT value FROM json_each(?)))`, cid, uid, uid, ids); !failed(w, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
