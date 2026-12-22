package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// migrations 按顺序执行, PRAGMA user_version 记录已执行的条数.
var migrations = []string{`
CREATE TABLE feedback (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	id TEXT NOT NULL,
	kind INTEGER NOT NULL,
	state INTEGER NOT NULL,
	branch TEXT NOT NULL,
	pick TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	target TEXT NOT NULL DEFAULT '',
	assumption_id TEXT NOT NULL DEFAULT '',
	assumption_text TEXT NOT NULL DEFAULT '',
	targets TEXT NOT NULL DEFAULT 'null',
	progress TEXT NOT NULL DEFAULT 'null',
	steer INTEGER NOT NULL DEFAULT 0,
	drained_by TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	triggered_at INTEGER NOT NULL DEFAULT 0,
	drained_at INTEGER NOT NULL DEFAULT 0,
	resolved_at INTEGER NOT NULL DEFAULT 0
);
-- 同一分支同一 ID 同时只有一条未闭环 (state <> RESOLVED) 条目, 已闭环的历史条目保留.
CREATE UNIQUE INDEX feedback_open ON feedback (branch, id) WHERE state <> 4;

CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	code TEXT NOT NULL UNIQUE,
	state TEXT NOT NULL,
	capabilities TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE bindings (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	branch TEXT NOT NULL,
	doc_id TEXT NOT NULL,
	sections TEXT NOT NULL,
	base TEXT NOT NULL,
	preserve TEXT NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE TABLE turns (
	session_id TEXT PRIMARY KEY,
	data TEXT NOT NULL
);

CREATE TABLE skips (
	reason TEXT PRIMARY KEY,
	session_id TEXT NOT NULL
);

CREATE TABLE events (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	data BLOB NOT NULL
);
`, `
ALTER TABLE sessions ADD COLUMN env_file INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN unverified TEXT NOT NULL DEFAULT '';
-- 一次 bind 涉及的各文档共用 bind_id; 此前每行单独编号为 'b-' || seq.
ALTER TABLE bindings ADD COLUMN bind_id TEXT NOT NULL DEFAULT '';
UPDATE bindings SET bind_id = 'b-' || seq;
`, `
DROP TABLE feedback;
DROP TABLE bindings;
DROP TABLE turns;
DROP TABLE skips;
DROP TABLE sessions;
-- 旧事件类型已不存在; AUTOINCREMENT 保证序号继续递增, Last-Event-ID 补发不会回退.
DELETE FROM events;
CREATE TABLE requests (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL,          -- ask | review
	state TEXT NOT NULL,         -- pending | answered | skipped | cancelled
	session_id TEXT NOT NULL,
	client TEXT NOT NULL,
	cwd TEXT NOT NULL,
	branch TEXT NOT NULL,
	title TEXT NOT NULL,
	spec TEXT NOT NULL,          -- JSON: AskCard 或 ReviewSpec
	answer TEXT NOT NULL DEFAULT 'null',
	created_at INTEGER NOT NULL,
	closed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX requests_open ON requests (state) WHERE state = 'pending';
`, `
CREATE TABLE notes (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	state TEXT NOT NULL,         -- queued | delivered
	place TEXT NOT NULL,         -- JSON: NotePlace
	text TEXT NOT NULL,
	method TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	delivered_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE changes (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	data TEXT NOT NULL,          -- JSON: Change
	created_at INTEGER NOT NULL
);
CREATE INDEX changes_time ON changes (created_at);
`, `
-- 决策可以选多个方案: pick 与 pickTitle 改为 picks 列表.
UPDATE requests SET answer = json_set(json_remove(answer, '$.pick', '$.pickTitle'), '$.picks',
	json_array(json_object('id', json_extract(answer, '$.pick'), 'title', json_extract(answer, '$.pickTitle'))))
WHERE json_extract(answer, '$.pick') IS NOT NULL;
`}

func migrate(tx *sql.Tx) error {
	var v int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for ; v < len(migrations); v++ {
		if _, err := tx.Exec(migrations[v]); err != nil {
			return fmt.Errorf("迁移至版本 %d：%w", v+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			return err
		}
	}
	return nil
}

// tx 在一个 IMMEDIATE 事务中执行 fn, fn 返回错误时回滚.
func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// querier 是 *sql.DB 与 *sql.Tx 的公共查询能力.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// scanner 是 *sql.Row 与 *sql.Rows 的公共读取能力.
type scanner interface {
	Scan(dest ...any) error
}

// list 执行查询并用 scan 读取每一行.
func list[T any](q querier, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// one 执行查询并读取首行, 无结果时返回 ErrNotFound.
func one[T any](q querier, scan func(scanner) (T, error), query string, args ...any) (T, error) {
	v, err := scan(q.QueryRow(query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		var zero T
		return zero, ErrNotFound
	}
	return v, err
}

func now() int64 { return time.Now().UnixMilli() }
