package photos

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/auth"
	"m30cloud/internal/drive"
	"m30cloud/internal/httpx"
)

// The vault holds hidden and recently deleted photos in <data>/photos-vault/<user id>/<box>/, outside the user's
// home, so that Drive, WebDAV and share links can't reach them. A row in photo_vault says what a move is doing
// ('in', 'out') before the file is renamed; whatever a crash left unfinished is completed at the next start.

const (
	hidden   = "hidden"
	deleted  = "deleted"
	keepDays = 30
)

type vaulted struct {
	id, uid, size, mtime, taken             int64
	user, sha, box, path, file, kind, state string
}

const vaultCols = `SELECT v.id,v.user_id,v.size,v.mtime,v.taken,u.name,v.sha,v.box,v.path,v.file,v.kind,v.state
	FROM photo_vault v JOIN users u ON u.id=v.user_id `

func (s *Service) vaultRows(where string, args ...any) ([]vaulted, error) {
	rows, err := s.DB.Query(vaultCols+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []vaulted
	for rows.Next() {
		var v vaulted
		if err := rows.Scan(&v.id, &v.uid, &v.size, &v.mtime, &v.taken, &v.user, &v.sha, &v.box, &v.path, &v.file, &v.kind, &v.state); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) home(user string) string { return filepath.Join(drive.Home(s.Data, user), "photos") }

func (s *Service) vaultPath(v vaulted) string {
	return filepath.Join(s.Data, "photos-vault", strconv.FormatInt(v.uid, 10), v.box, v.file)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// same reports whether the file at p is still the one the row was made for.
func (v vaulted) same(p string) bool {
	i, err := os.Stat(p)
	return err == nil && i.Size() == v.size && i.ModTime().Unix() == v.mtime
}

// putAway moves one file into the vault. The caller holds moveMu.
func (s *Service) putAway(v vaulted) error {
	src := filepath.Join(s.home(v.user), filepath.FromSlash(v.path))
	if !v.same(src) {
		return fmt.Errorf("%s has changed, rescan first", v.path)
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	v.file = hex.EncodeToString(b) + strings.ToLower(filepath.Ext(v.path))
	res, err := s.DB.Exec(`INSERT INTO photo_vault(user_id,sha,box,path,file,size,mtime,taken,kind,at,state) VALUES(?,?,?,?,?,?,?,?,?,?,'in')`,
		v.uid, v.sha, v.box, v.path, v.file, v.size, v.mtime, v.taken, v.kind, time.Now().Unix())
	if err != nil {
		return err
	}
	v.id, _ = res.LastInsertId()
	if err := s.finishIn(v, src); err != nil {
		if exists(src) { // nothing was moved: forget the plan
			_, _ = s.DB.Exec(`DELETE FROM photo_vault WHERE id=?`, v.id)
		}
		return err
	}
	return nil
}

func (s *Service) finishIn(v vaulted, src string) error {
	dst := s.vaultPath(v)
	if !exists(dst) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	if _, err := s.DB.Exec(`UPDATE photo_vault SET state='done' WHERE id=?`, v.id); err != nil {
		return err
	}
	var id int64
	if s.DB.QueryRow(`SELECT id FROM photos WHERE user_id=? AND path=? AND sha=?`, v.uid, v.path, v.sha).Scan(&id) == nil {
		s.dropIndex(id, v.path)
	}
	return nil
}

// dropIndex forgets a photo's row and its small pictures. Ids are used again, so the path must match too.
func (s *Service) dropIndex(id int64, path string) {
	_, _ = s.DB.Exec(`DELETE FROM photos WHERE id=? AND path=?`, id, path)
	_ = os.Remove(s.cachePath(id, "thumb"))
	_ = os.Remove(s.cachePath(id, "view"))
}

// bringBack returns a file that is marked 'out' to its place, never over another file. The caller holds moveMu.
func (s *Service) bringBack(v vaulted) error {
	src := s.vaultPath(v)
	if exists(src) { // the vault file alone decides: another file may have the old name by now
		dst := filepath.Join(s.home(v.user), filepath.FromSlash(v.path))
		ext := filepath.Ext(dst)
		for i, base := 2, strings.TrimSuffix(dst, ext); exists(dst); i++ {
			dst = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
		rel, _ := filepath.Rel(s.home(v.user), dst)
		// Shows it at once; if this fails, the next scan finds the file anyway.
		_, _ = s.DB.Exec(`INSERT OR REPLACE INTO photos(user_id,path,size,mtime,taken,kind,sha) VALUES(?,?,?,?,?,?,?)`,
			v.uid, filepath.ToSlash(rel), v.size, v.mtime, v.taken, v.kind, v.sha)
	}
	s.dropVaultRow(v)
	return nil
}

func (s *Service) dropVaultRow(v vaulted) {
	_, _ = s.DB.Exec(`DELETE FROM photo_vault WHERE id=?`, v.id)
	_ = os.Remove(s.vaultPath(v) + ".thumb.jpg")
	_ = os.Remove(s.vaultPath(v) + ".view.jpg")
}

// recoverVault finishes the moves that a crash or a power cut interrupted. It never deletes a file.
func (s *Service) recoverVault() {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	rows, err := s.vaultRows(`WHERE v.state<>'done'`)
	if err != nil {
		log.Printf("photos: vault: %v", err)
	}
	for _, v := range rows {
		err := error(nil)
		src := filepath.Join(s.home(v.user), filepath.FromSlash(v.path))
		if v.state == "out" {
			err = s.bringBack(v)
		} else if exists(s.vaultPath(v)) || v.same(src) {
			err = s.finishIn(v, src)
		} else {
			err = errors.New("neither file is there")
		}
		if err != nil {
			log.Printf("photos: vault row %d (%s): %v", v.id, v.state, err)
		}
	}
}

func (s *Service) isHidden(uid int64, sha string) bool {
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM photo_vault WHERE user_id=? AND sha=? AND box='hidden' AND state<>'out'`, uid, sha).Scan(&n)
	return n > 0
}

// emptyOld deletes for good what has been in "recently deleted" for 30 days. Not in the first hour after a start:
// the phone's clock can be wrong after a boot.
func (s *Service) emptyOld(now time.Time) {
	if now.Sub(s.started) < time.Hour || now.Sub(s.emptied) < time.Hour {
		return
	}
	s.emptied = now
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	rows, err := s.vaultRows(`WHERE v.box='deleted' AND v.state='done' AND v.at<?`, now.Add(-keepDays*24*time.Hour).Unix())
	if err != nil {
		log.Printf("photos: empty old: %v", err)
	}
	for _, v := range rows {
		if err := s.destroy(v); err != nil {
			log.Printf("photos: empty old: %v", err)
		}
	}
}

func (s *Service) destroy(v vaulted) error {
	if err := os.Remove(s.vaultPath(v)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	s.dropVaultRow(v)
	return nil
}

func (s *Service) vaultRoutes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("POST /api/photos/delete", req(s.putAwayIDs(deleted)))
	mux.Handle("POST /api/photos/hide", req(s.putAwayIDs(hidden)))
	for _, box := range []string{deleted, hidden} {
		guard := func(h http.HandlerFunc) http.Handler { return req(noStore(h)) }
		if box == hidden {
			guard = func(h http.HandlerFunc) http.Handler { return req(noStore(s.needUnlock(h))) }
		}
		mux.Handle("GET /api/photos/"+box, guard(s.vaultList(box)))
		mux.Handle("POST /api/photos/"+box+"/restore", guard(s.vaultRestore(box)))
		mux.Handle("GET /api/photos/"+box+"/{id}/thumb", guard(s.vaultPicture(box, "thumb", 400)))
		mux.Handle("GET /api/photos/"+box+"/{id}/view", guard(s.vaultPicture(box, "view", 2048)))
	}
	mux.Handle("POST /api/photos/deleted/purge", req(http.HandlerFunc(s.purge)))
}

func noStore(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

// putAwayIDs hides or deletes photos: every copy of each picture.
func (s *Service) putAwayIDs(box string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.FromContext(r.Context())
		ids, ok := readIDs(w, r)
		if !ok {
			return
		}
		if box == hidden && s.hiddenHash(u.ID) == "" {
			httpx.Error(w, 409, "set a password for the hidden folder first")
			return
		}
		s.moveMu.Lock()
		defer s.moveMu.Unlock()
		rows, err := s.DB.Query(`SELECT path,size,mtime,taken,kind,sha FROM photos WHERE user_id=? AND sha IN
			(SELECT sha FROM photos WHERE user_id=? AND id IN (SELECT value FROM json_each(?)))`, u.ID, u.ID, ids)
		if failed(w, err) {
			return
		}
		var list []vaulted
		for rows.Next() {
			v := vaulted{uid: u.ID, user: u.Name, box: box}
			if err = rows.Scan(&v.path, &v.size, &v.mtime, &v.taken, &v.kind, &v.sha); err != nil {
				break
			}
			list = append(list, v)
		}
		rows.Close()
		if failed(w, errors.Join(err, rows.Err())) {
			return
		}
		var errs []error
		for _, v := range list {
			errs = append(errs, s.putAway(v))
		}
		if err := errors.Join(errs...); err != nil {
			s.Trigger()
			httpx.Error(w, 500, "not everything could be moved: "+err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Service) vaultList(box string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.DB.Query(`SELECT MIN(id),taken,kind,MAX(at) FROM photo_vault WHERE user_id=? AND box=? AND state='done'
			GROUP BY sha ORDER BY MAX(at) DESC, taken DESC`, auth.FromContext(r.Context()).ID, box)
		if failed(w, err) {
			return
		}
		defer rows.Close()
		type item struct {
			ID    int64  `json:"id"`
			Taken int64  `json:"taken"`
			Kind  string `json:"kind"`
			Days  int    `json:"days"` // left until it is deleted for good
		}
		out := []item{}
		for rows.Next() {
			var p item
			var at int64
			if failed(w, rows.Scan(&p.ID, &p.Taken, &p.Kind, &at)) {
				return
			}
			p.Days = max(0, keepDays-int(time.Since(time.Unix(at, 0)).Hours()/24))
			out = append(out, p)
		}
		if !failed(w, rows.Err()) {
			httpx.JSON(w, 200, map[string]any{"photos": out})
		}
	}
}

// picked returns the caller's vault rows for ids, with every copy of each picture.
func (s *Service) picked(uid int64, box, ids string) ([]vaulted, error) {
	return s.vaultRows(`WHERE v.user_id=? AND v.box=? AND v.state='done' AND v.sha IN (SELECT sha FROM photo_vault
		WHERE user_id=? AND box=? AND id IN (SELECT value FROM json_each(?)))`, uid, box, uid, box, ids)
}

func (s *Service) vaultRestore(box string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := auth.FromContext(r.Context()).ID
		ids, ok := readIDs(w, r)
		if !ok {
			return
		}
		s.moveMu.Lock()
		defer s.moveMu.Unlock()
		list, err := s.picked(uid, box, ids)
		if failed(w, err) {
			return
		}
		for _, v := range list { // all marked before the first one moves, or a scan would hide the copies again
			if _, err := s.DB.Exec(`UPDATE photo_vault SET state='out' WHERE id=?`, v.id); failed(w, err) {
				return
			}
		}
		var errs []error
		for _, v := range list {
			if err := s.bringBack(v); err != nil {
				_, _ = s.DB.Exec(`UPDATE photo_vault SET state='done' WHERE id=?`, v.id)
				errs = append(errs, err)
			}
		}
		if !failed(w, errors.Join(errs...)) {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func (s *Service) purge(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	list, err := s.picked(auth.FromContext(r.Context()).ID, deleted, ids)
	if failed(w, err) {
		return
	}
	for _, v := range list {
		if failed(w, s.destroy(v)) {
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) vaultPicture(box, variant string, size int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		rows, err := s.vaultRows(`WHERE v.id=? AND v.user_id=? AND v.box=? AND v.state='done'`, id, auth.FromContext(r.Context()).ID, box)
		if failed(w, err) {
			return
		}
		if len(rows) == 0 {
			httpx.Error(w, 404, "photo not found")
			return
		}
		file := s.vaultPath(rows[0])
		if variant == "view" && !needsPreview[filepath.Ext(file)] {
			drive.ServeFile(w, r, file, true)
			return
		}
		out := file + "." + variant + ".jpg"
		if err := s.render(file, out, rows[0].kind, size); err != nil {
			httpx.Error(w, 500, "preview failed")
			return
		}
		http.ServeFile(w, r, out)
	}
}

// hiddenHash is "" while the user has no password for the hidden folder.
func (s *Service) hiddenHash(uid int64) (hash string) {
	if err := s.DB.QueryRow(`SELECT hash FROM hidden_auth WHERE user_id=?`, uid).Scan(&hash); err != nil && err != sql.ErrNoRows {
		log.Printf("photos: hidden password: %v", err)
	}
	return hash
}
