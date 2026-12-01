package main

import (
	"database/sql"
	"encoding/json"
	"time"

	_ "modernc.org/sqlite" // pure Go SQLite, no cgo
)

// Store keeps the latest check-in per host plus a short numeric history.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS hosts (
  name       TEXT PRIMARY KEY,
  first_seen INTEGER NOT NULL,
  last_seen  INTEGER NOT NULL,
  latest     TEXT NOT NULL            -- JSON of the last Checkin
);
CREATE TABLE IF NOT EXISTS history (
  host     TEXT NOT NULL,
  ts       INTEGER NOT NULL,
  cpu      REAL,
  mem      REAL,
  disk     REAL,
  gpu_util REAL,
  gpu_temp REAL,
  load1    REAL,
  warnings INTEGER
);
CREATE INDEX IF NOT EXISTS history_host_ts ON history(host, ts);
`

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; the load here is tiny
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Save(c Checkin) error {
	js, err := json.Marshal(c)
	if err != nil {
		return err
	}
	ts := c.Received.Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO hosts(name, first_seen, last_seen, latest) VALUES(?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET last_seen = excluded.last_seen, latest = excluded.latest`,
		c.Host, ts, ts, string(js)); err != nil {
		return err
	}
	disk := -1.0
	if d, ok := c.DiskMax(); ok {
		disk = float64(d.Pct)
	}
	gu, gt := c.GPUMax()
	if _, err := tx.Exec(`INSERT INTO history(host, ts, cpu, mem, disk, gpu_util, gpu_temp, load1, warnings)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Host, ts, c.CPUPct(), c.MemPct(), disk, gu, gt, c.Num("load1"), len(c.Warnings)); err != nil {
		return err
	}
	return tx.Commit()
}

// HostRow is a host's latest state as the UI needs it.
type HostRow struct {
	Name      string
	FirstSeen time.Time
	LastSeen  time.Time
	Latest    Checkin
}

func (s *Store) Hosts() ([]HostRow, error) {
	rows, err := s.db.Query(`SELECT name, first_seen, last_seen, latest FROM hosts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostRow
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) Host(name string) (HostRow, bool, error) {
	row := s.db.QueryRow(`SELECT name, first_seen, last_seen, latest FROM hosts WHERE name = ?`, name)
	h, err := scanHost(row)
	if err == sql.ErrNoRows {
		return h, false, nil
	}
	return h, err == nil, err
}

type scanner interface{ Scan(...any) error }

func scanHost(r scanner) (HostRow, error) {
	var h HostRow
	var first, last int64
	var js string
	if err := r.Scan(&h.Name, &first, &last, &js); err != nil {
		return h, err
	}
	h.FirstSeen, h.LastSeen = time.Unix(first, 0), time.Unix(last, 0)
	err := json.Unmarshal([]byte(js), &h.Latest)
	return h, err
}

// Point is one history sample.
type Point struct {
	TS                                   time.Time
	CPU, Mem, Disk, GPUUtil, GPUTemp, L1 float64
	Warnings                             int
}

func (s *Store) History(name string, since time.Time) ([]Point, error) {
	rows, err := s.db.Query(`SELECT ts, cpu, mem, disk, gpu_util, gpu_temp, load1, warnings
		FROM history WHERE host = ? AND ts >= ? ORDER BY ts`, name, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		var ts int64
		if err := rows.Scan(&ts, &p.CPU, &p.Mem, &p.Disk, &p.GPUUtil, &p.GPUTemp, &p.L1, &p.Warnings); err != nil {
			return nil, err
		}
		p.TS = time.Unix(ts, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Forget(name string) error {
	if _, err := s.db.Exec(`DELETE FROM history WHERE host = ?`, name); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM hosts WHERE name = ?`, name)
	return err
}

// Prune drops history older than keep.
func (s *Store) Prune(keep time.Duration) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM history WHERE ts < ?`, time.Now().Add(-keep).Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
