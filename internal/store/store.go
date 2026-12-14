// Package store keeps all persistent state in one SQLite file.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS nodes (
	id      TEXT PRIMARY KEY,
	name    TEXT NOT NULL,
	sort    INTEGER NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	port    INTEGER NOT NULL,
	sni     TEXT NOT NULL DEFAULT '',
	extra   TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS keys (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	name        TEXT NOT NULL,
	token       TEXT NOT NULL UNIQUE,
	uuid        TEXT NOT NULL,
	password    TEXT NOT NULL,
	limit_bytes INTEGER NOT NULL DEFAULT 0,
	expire_at   INTEGER NOT NULL DEFAULT 0,
	enabled     INTEGER NOT NULL DEFAULT 1,
	blocked     TEXT NOT NULL DEFAULT '',
	up          INTEGER NOT NULL DEFAULT 0,
	down        INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL,
	last_seen   INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS node_credentials (
 key_id INTEGER PRIMARY KEY REFERENCES keys(id) ON DELETE CASCADE,
 overrides TEXT NOT NULL
);
CREATE TRIGGER IF NOT EXISTS clear_credentials AFTER UPDATE OF token ON keys
 WHEN NEW.token != OLD.token BEGIN
 DELETE FROM node_credentials WHERE key_id=OLD.id;
END;
CREATE TABLE IF NOT EXISTS pool_exempt (key_id INTEGER PRIMARY KEY REFERENCES keys(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS traffic_daily (
	day    TEXT NOT NULL,
	key_id INTEGER NOT NULL,
	up     INTEGER NOT NULL DEFAULT 0,
	down   INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, key_id)
);
CREATE TABLE IF NOT EXISTS sessions (token TEXT PRIMARY KEY, expires INTEGER NOT NULL, ip TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS audit (
	id     INTEGER PRIMARY KEY AUTOINCREMENT,
	ts     INTEGER NOT NULL,
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	ip     TEXT NOT NULL DEFAULT ''
);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---------- settings ----------

func (s *Store) Get(k string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) GetInt(k string, def int64) int64 {
	v, err := s.Get(k)
	if err != nil || v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func (s *Store) Set(k, v string) error {
	_, err := s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

func (s *Store) SetInt(k string, v int64) error { return s.Set(k, strconv.FormatInt(v, 10)) }

// ---------- nodes ----------

type Node struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Sort    int    `json:"sort"`
	Enabled bool   `json:"enabled"`
	Port    int    `json:"port"`
	SNI     string `json:"sni"`
	Extra   string `json:"-"` // JSON blob with protocol-specific secrets
}

func (s *Store) Nodes() ([]Node, error) {
	rows, err := s.db.Query(`SELECT id,name,sort,enabled,port,sni,extra FROM nodes ORDER BY sort`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.Sort, &n.Enabled, &n.Port, &n.SNI, &n.Extra); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) UpsertNode(n Node) error {
	_, err := s.db.Exec(`INSERT INTO nodes(id,name,sort,enabled,port,sni,extra) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, sort=excluded.sort, enabled=excluded.enabled,
		port=excluded.port, sni=excluded.sni, extra=excluded.extra`,
		n.ID, n.Name, n.Sort, n.Enabled, n.Port, n.SNI, n.Extra)
	return err
}

// ---------- keys ----------

type Credential struct {
	UUID     string `json:"uuid"`
	Password string `json:"password"`
}

type Key struct {
	Overrides  map[string]Credential `json:"-"`
	PoolExempt bool                  `json:"pool_exempt,omitempty"`
	ID         int64                 `json:"id"`
	Name       string                `json:"name"`
	Token      string                `json:"token"`
	UUID       string                `json:"-"`
	Password   string                `json:"-"`
	LimitBytes int64                 `json:"limit_bytes"`
	ExpireAt   int64                 `json:"expire_at"`
	Enabled    bool                  `json:"enabled"`
	Blocked    string                `json:"blocked"` // "", "limit", "expired", "pool"
	Up         int64                 `json:"up"`
	Down       int64                 `json:"down"`
	CreatedAt  int64                 `json:"created_at"`
	LastSeen   int64                 `json:"last_seen"`
}

// ForNode selects imported per-protocol credentials when present.
func (k Key) ForNode(node string) Key {
	if c, ok := k.Overrides[node]; ok {
		k.UUID, k.Password = c.UUID, c.Password
	}
	return k
}

// Active reports whether the key's users should be present in the proxy config.
func (k Key) Active() bool { return k.Enabled && k.Blocked == "" }

// User is the sing-box user name for this key.
func (k Key) User() string { return "k" + strconv.FormatInt(k.ID, 10) }

const keyCols = `id,name,token,uuid,password,limit_bytes,expire_at,enabled,blocked,up,down,created_at,last_seen,
 COALESCE((SELECT overrides FROM node_credentials WHERE key_id=keys.id),'{}'),
 EXISTS(SELECT 1 FROM pool_exempt WHERE key_id=keys.id)`

func scanKey(sc interface{ Scan(...any) error }) (Key, error) {
	var k Key
	var overrides string
	err := sc.Scan(&k.ID, &k.Name, &k.Token, &k.UUID, &k.Password, &k.LimitBytes, &k.ExpireAt,
		&k.Enabled, &k.Blocked, &k.Up, &k.Down, &k.CreatedAt, &k.LastSeen, &overrides, &k.PoolExempt)
	if err == nil && overrides != "{}" {
		err = json.Unmarshal([]byte(overrides), &k.Overrides)
	}
	return k, err
}

func (s *Store) Keys() ([]Key, error) {
	rows, err := s.db.Query(`SELECT ` + keyCols + ` FROM keys ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Key
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) Key(id int64) (Key, error) {
	k, err := scanKey(s.db.QueryRow(`SELECT `+keyCols+` FROM keys WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

func (s *Store) KeyByToken(token string) (Key, error) {
	k, err := scanKey(s.db.QueryRow(`SELECT `+keyCols+` FROM keys WHERE token=?`, token))
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

func (s *Store) CreateKey(k Key) (Key, error) {
	if k.CreatedAt == 0 {
		k.CreatedAt = time.Now().Unix()
	}
	res, err := s.db.Exec(`INSERT INTO keys(name,token,uuid,password,limit_bytes,expire_at,enabled,blocked,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, k.Name, k.Token, k.UUID, k.Password, k.LimitBytes, k.ExpireAt, k.Enabled, k.Blocked, k.CreatedAt)
	if err != nil {
		return k, err
	}
	k.ID, _ = res.LastInsertId()
	return k, nil
}

// UpdateKey writes the editable fields (not counters).
func (s *Store) UpdateKey(k Key) error {
	res, err := s.db.Exec(`UPDATE keys SET name=?,token=?,uuid=?,password=?,limit_bytes=?,expire_at=?,enabled=?,blocked=? WHERE id=?`,
		k.Name, k.Token, k.UUID, k.Password, k.LimitBytes, k.ExpireAt, k.Enabled, k.Blocked, k.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetBlocked(id int64, blocked string) error {
	_, err := s.db.Exec(`UPDATE keys SET blocked=? WHERE id=?`, blocked, id)
	return err
}

func (s *Store) DeleteKey(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Archive exempt history separately so deletion does not charge the pool.
	var archive int64
	if err := tx.QueryRow(`SELECT CASE WHEN EXISTS(SELECT 1 FROM pool_exempt WHERE key_id=?) THEN -1 ELSE 0 END`, id).Scan(&archive); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM keys WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Daily history of deleted keys is kept under key_id 0 so the server total stays right.
	if _, err := tx.Exec(`INSERT INTO traffic_daily(day,key_id,up,down)
		SELECT day,?,up,down FROM traffic_daily WHERE key_id=?
		ON CONFLICT(day,key_id) DO UPDATE SET up=up+excluded.up, down=down+excluded.down`, archive, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM traffic_daily WHERE key_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Delta is traffic accumulated in memory for one key since the last flush.
type Delta struct {
	KeyID    int64
	Up, Down int64
	Seen     bool
}

// AddTraffic adds deltas to the monthly counters and to the given day's history.
func (s *Store) AddTraffic(day string, deltas []Delta, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, d := range deltas {
		if d.Up != 0 || d.Down != 0 {
			if _, err := tx.Exec(`UPDATE keys SET up=up+?, down=down+? WHERE id=?`, d.Up, d.Down, d.KeyID); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO traffic_daily(day,key_id,up,down) VALUES(?,?,?,?)
				ON CONFLICT(day,key_id) DO UPDATE SET up=up+excluded.up, down=down+excluded.down`,
				day, d.KeyID, d.Up, d.Down); err != nil {
				return err
			}
		}
		if d.Seen {
			if _, err := tx.Exec(`UPDATE keys SET last_seen=? WHERE id=?`, now, d.KeyID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ResetMonthly zeroes all monthly counters.
func (s *Store) ResetMonthly() error {
	_, err := s.db.Exec(`UPDATE keys SET up=0, down=0`)
	return err
}

type DayTraffic struct {
	Day  string `json:"day"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}

// Daily returns per-day totals since the given day (inclusive), optionally for one key (keyID>0).
func (s *Store) Daily(since string, keyID int64) ([]DayTraffic, error) {
	q := `SELECT day, SUM(up), SUM(down) FROM traffic_daily WHERE day>=?`
	args := []any{since}
	if keyID > 0 {
		q += ` AND key_id=?`
		args = append(args, keyID)
	}
	q += ` GROUP BY day ORDER BY day`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DayTraffic
	for rows.Next() {
		var d DayTraffic
		if err := rows.Scan(&d.Day, &d.Up, &d.Down); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) PoolUsage(since string) (int64, error) {
	var total int64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(up+down),0) FROM traffic_daily WHERE day>=? AND key_id>=0 AND key_id NOT IN (SELECT key_id FROM pool_exempt)`, since).Scan(&total)
	return total, err
}

func (s *Store) PruneDaily(before string) error {
	_, err := s.db.Exec(`DELETE FROM traffic_daily WHERE day<?`, before)
	return err
}

// ---------- sessions ----------

func (s *Store) CreateSession(token string, expires int64, ip string) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token,expires,ip) VALUES(?,?,?)`, token, expires, ip)
	return err
}

func (s *Store) SessionValid(token string, now int64) bool {
	var exp int64
	if err := s.db.QueryRow(`SELECT expires FROM sessions WHERE token=?`, token).Scan(&exp); err != nil {
		return false
	}
	return exp > now
}

func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token=?`, token)
	return err
}

func (s *Store) DeleteAllSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions`)
	return err
}

func (s *Store) PruneSessions(now int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires<=?`, now)
	return err
}

// ---------- audit ----------

type AuditEntry struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	Action string `json:"action"`
	Detail string `json:"detail"`
	IP     string `json:"ip"`
}

func (s *Store) Audit(action, detail, ip string) {
	_, _ = s.db.Exec(`INSERT INTO audit(ts,action,detail,ip) VALUES(?,?,?,?)`, time.Now().Unix(), action, detail, ip)
	_, _ = s.db.Exec(`DELETE FROM audit WHERE id <= (SELECT MAX(id) FROM audit) - 1000`)
}

func (s *Store) AuditLog(limit int) ([]AuditEntry, error) {
	rows, err := s.db.Query(`SELECT id,ts,action,detail,ip FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(&a.ID, &a.TS, &a.Action, &a.Detail, &a.IP); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
