// Package store opens the SQLite database and applies the schema.
package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, hash TEXT NOT NULL,
  admin INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS photos (
  id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  path TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, taken INTEGER NOT NULL,
  kind TEXT NOT NULL, sha TEXT NOT NULL, UNIQUE(user_id, path));
CREATE INDEX IF NOT EXISTS photos_taken ON photos(user_id, taken DESC);
CREATE INDEX IF NOT EXISTS photos_sha ON photos(user_id, sha);
CREATE TABLE IF NOT EXISTS photo_favorites (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, sha TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(user_id, sha));
CREATE TABLE IF NOT EXISTS collections (
  id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, cover_sha TEXT NOT NULL DEFAULT '', show_location INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS collection_photos (
  collection_id INTEGER NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, sha TEXT NOT NULL,
  added_by INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, at INTEGER NOT NULL,
  PRIMARY KEY(collection_id, owner_id, sha));
CREATE TABLE IF NOT EXISTS collection_members (
  collection_id INTEGER NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role TEXT NOT NULL CHECK(role IN ('view','add')), at INTEGER NOT NULL, PRIMARY KEY(collection_id, user_id));
CREATE TABLE IF NOT EXISTS photo_vault (
  id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  sha TEXT NOT NULL, box TEXT NOT NULL CHECK(box IN ('hidden','deleted')), path TEXT NOT NULL, file TEXT NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL, taken INTEGER NOT NULL, kind TEXT NOT NULL, at INTEGER NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('in','done','out')));
CREATE INDEX IF NOT EXISTS photo_vault_sha ON photo_vault(user_id, sha);
CREATE TABLE IF NOT EXISTS hidden_auth (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, hash TEXT NOT NULL DEFAULT '',
  tries INTEGER NOT NULL DEFAULT 0, until INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS torrents (
  id INTEGER PRIMARY KEY, infohash TEXT NOT NULL UNIQUE, name TEXT NOT NULL, source BLOB NOT NULL,
  status TEXT NOT NULL, added INTEGER NOT NULL, completed INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS grants (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  path TEXT NOT NULL, write INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(user_id, path));
CREATE TABLE IF NOT EXISTS progress (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  path TEXT NOT NULL, pos REAL NOT NULL, dur REAL NOT NULL, updated INTEGER NOT NULL, PRIMARY KEY(user_id, path));
CREATE TABLE IF NOT EXISTS links (
  code TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  path TEXT NOT NULL, exp INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS stock_holdings (symbol TEXT PRIMARY KEY, qty REAL NOT NULL, avg REAL NOT NULL);
CREATE TABLE IF NOT EXISTS stock_watch (symbol TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS stock_briefs (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, body TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS stock_calls (
  id INTEGER PRIMARY KEY, at INTEGER NOT NULL, symbol TEXT NOT NULL, rule TEXT NOT NULL, action TEXT NOT NULL,
  price REAL NOT NULL, ret1w REAL, ret4w REAL);
`

func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; one connection avoids SQLITE_BUSY entirely
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// Databases made before guest accounts lack the column; the error when it already exists is expected.
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN guest INTEGER NOT NULL DEFAULT 0`)
	_, _ = db.Exec(`ALTER TABLE stock_calls ADD COLUMN into_sym TEXT NOT NULL DEFAULT ''`) // switch calls: the stock bought
	_, _ = db.Exec(`ALTER TABLE stock_calls ADD COLUMN into_price REAL NOT NULL DEFAULT 0`)
	_, _ = db.Exec(`ALTER TABLE photos ADD COLUMN lat REAL`) // where it was taken
	_, _ = db.Exec(`ALTER TABLE photos ADD COLUMN lon REAL`)
	_, _ = db.Exec(`ALTER TABLE photos ADD COLUMN geo INTEGER NOT NULL DEFAULT 0`) // 0 = not looked up yet
	_, _ = db.Exec(`ALTER TABLE photos ADD COLUMN print BLOB`) // for finding similar ones; NULL = not made yet, empty = unreadable
	return db, nil
}

// Secret returns a persistent random value stored under key, creating it on first use.
func Secret(db *sql.DB, key string) ([]byte, error) {
	var v string
	err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		v = hex.EncodeToString(b)
		_, err = db.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, key, v)
	}
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(v)
}
