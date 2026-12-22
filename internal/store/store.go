// Package store 持久化当前工作树的本地运行态, 位于 $GIT_DIR/pair/, 不污染 git status.
//
// 结构化状态存入 pair.db (SQLite, WAL); 整文件基准快照存为 bases/<hash>,
// 区块确认原文存为 confirmed/<hash>. 时间统一为 Unix 毫秒.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

// ErrNotFound 表示条目不存在.
var ErrNotFound = errors.New("not found")

const (
	baseKeepAge   = 7 * 24 * time.Hour
	baseKeepCount = 100
	eventKeep     = 10000
)

// Store 是打开的运行态存储, 可被多个 goroutine 并发使用.
type Store struct {
	db  *sql.DB
	dir string
	// mu 串行化 bases/ 的写入、访问时间刷新与淘汰.
	mu sync.Mutex
}

// Open 打开或创建 stateDir 下的运行态存储并执行表结构迁移.
// decode 读取库中的请求与事件: 记录可能由旧版本写入, 其中已移除的字段直接忽略.
var decode = protojson.UnmarshalOptions{DiscardUnknown: true}

func Open(stateDir string) (*Store, error) {
	for _, d := range []string{"bases", "confirmed"} {
		if err := os.MkdirAll(filepath.Join(stateDir, d), 0o755); err != nil {
			return nil, err
		}
	}
	// 事务一律以 BEGIN IMMEDIATE 开始, 避免读后写的事务升级写锁时直接返回 SQLITE_BUSY.
	// WAL 下 synchronous=NORMAL 只在 checkpoint 时刷盘: 提交不再逐次刷盘 (Windows 上刷盘很慢,
	// 并发写入者持锁过久会等满 busy_timeout); 代价是断电或系统崩溃时可能丢失最近的提交, 运行态可以接受.
	dsn := filepath.Join(stateDir, "pair.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, dir: stateDir}
	if err := s.tx(migrate); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭数据库.
func (s *Store) Close() error {
	return s.db.Close()
}

// ---------- 快照 ----------

// PutBase 把整文件内容存入 bases/<FileHash>, 返回哈希; 已存在时只刷新访问时间.
// 写入后按最近 7 天或最近 100 份淘汰旧快照.
func (s *Store) PutBase(raw []byte) (string, error) {
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:6])
	path := filepath.Join(s.dir, "bases", hash)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	err := os.Chtimes(path, now, now)
	if errors.Is(err, fs.ErrNotExist) {
		err = s.writeFile(path, raw)
	}
	if err != nil {
		return "", err
	}
	if err := s.evictBases(); err != nil {
		return "", err
	}
	return hash, nil
}

// GetBase 读取基准快照并刷新其访问时间, 不存在时返回 ErrNotFound.
func (s *Store) GetBase(hash string) ([]byte, error) {
	path, err := s.snapshot("bases", hash)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		return nil, notFound(err)
	}
	raw, err := os.ReadFile(path)
	return raw, notFound(err)
}

// PutConfirmed 把区块归一化原文存入 confirmed/<hash>.
func (s *Store) PutConfirmed(hash string, normalized []byte) error {
	return s.writeFile(filepath.Join(s.dir, "confirmed", hash), normalized)
}

// GetConfirmed 读取区块确认原文, 不存在时返回 ErrNotFound.
func (s *Store) GetConfirmed(hash string) ([]byte, error) {
	path, err := s.snapshot("confirmed", hash)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	return raw, notFound(err)
}

// snapshot 返回快照文件路径; hash 来自外部输入, 不是 12 位十六进制时视为不存在, 防止路径穿越.
func (s *Store) snapshot(kind, hash string) (string, error) {
	if _, err := hex.DecodeString(hash); err != nil || len(hash) != 12 {
		return "", ErrNotFound
	}
	return filepath.Join(s.dir, kind, hash), nil
}

// writeFile 在 stateDir 写临时文件后重命名到 path, 保证快照要么完整要么不存在,
// 且淘汰扫描 bases/ 时看不到临时文件.
func (s *Store) writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(s.dir, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// 快照目录只是缓存, 运行期间可能被手动清理.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// evictBases 删除既不在最近访问的 100 份之内、也超过 7 天未访问的基准快照.
func (s *Store) evictBases() error {
	dir := filepath.Join(s.dir, "bases")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= baseKeepCount {
		return err
	}
	infos := make([]fs.FileInfo, len(entries))
	for i, e := range entries {
		if infos[i], err = e.Info(); err != nil {
			return err
		}
	}
	slices.SortFunc(infos, func(a, b fs.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	cutoff := time.Now().Add(-baseKeepAge)
	for _, info := range infos[baseKeepCount:] {
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(dir, info.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// ---------- 阻塞请求 ----------
//
// 请求 ID 为 r-<自增序号>. spec 列以 JSON 存 AskCard 或 ReviewSpec, answer 列存 Answer.

// ErrClosed 表示请求已结束, 不能再回应或取消.
var ErrClosed = errors.New("请求已结束")

var (
	kindNames = map[pairv1.InteractionKind]string{
		pairv1.InteractionKind_INTERACTION_KIND_ASK:    "ask",
		pairv1.InteractionKind_INTERACTION_KIND_REVIEW: "review",
	}
	stateNames = map[pairv1.InteractionState]string{
		pairv1.InteractionState_INTERACTION_STATE_PENDING:   "pending",
		pairv1.InteractionState_INTERACTION_STATE_ANSWERED:  "answered",
		pairv1.InteractionState_INTERACTION_STATE_SKIPPED:   "skipped",
		pairv1.InteractionState_INTERACTION_STATE_CANCELLED: "cancelled",
	}
)

const selectRequest = `SELECT seq, kind, state, session_id, client, cwd, branch, title, spec, answer, created_at, closed_at FROM requests `

func scanRequest(sc scanner) (*pairv1.Interaction, error) {
	var (
		seq          int64
		kind, state  string
		spec, answer []byte
		r            = &pairv1.Interaction{Session: &pairv1.SessionRef{}}
	)
	if err := sc.Scan(&seq, &kind, &state, &r.Session.Id, &r.Session.Client, &r.Session.Cwd, &r.Branch, &r.Title,
		&spec, &answer, &r.CreatedAt, &r.ClosedAt); err != nil {
		return nil, err
	}
	r.Id = "r-" + strconv.FormatInt(seq, 10)
	r.Kind, r.State = keyOf(kindNames, kind), keyOf(stateNames, state)
	switch r.Kind {
	case pairv1.InteractionKind_INTERACTION_KIND_ASK:
		r.Ask = &pairv1.AskCard{}
		if err := decode.Unmarshal(spec, r.Ask); err != nil {
			return nil, err
		}
	case pairv1.InteractionKind_INTERACTION_KIND_REVIEW:
		r.Review = &pairv1.ReviewSpec{}
		if err := decode.Unmarshal(spec, r.Review); err != nil {
			return nil, err
		}
	}
	if string(answer) != "null" {
		r.Answer = &pairv1.Answer{}
		if err := decode.Unmarshal(answer, r.Answer); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func keyOf[K comparable](m map[K]string, v string) K {
	for k, s := range m {
		if s == v {
			return k
		}
	}
	var zero K
	return zero
}

// requestSeq 解析请求 ID, 格式不对时返回 ErrNotFound.
func requestSeq(id string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(id, "r-"), 10, 64)
	if err != nil || !strings.HasPrefix(id, "r-") {
		return 0, ErrNotFound
	}
	return n, nil
}

// CreateRequest 以 pending 状态保存新请求, 返回带 ID 与创建时间的副本. r 的 Ask 或 Review 按 Kind 取其一.
func (s *Store) CreateRequest(r *pairv1.Interaction) (*pairv1.Interaction, error) {
	var spec proto.Message = r.Review
	if r.Kind == pairv1.InteractionKind_INTERACTION_KIND_ASK {
		spec = r.Ask
	}
	data, err := protojson.Marshal(spec)
	if err != nil {
		return nil, err
	}
	sess := r.GetSession()
	res, err := s.db.Exec(`INSERT INTO requests (kind, state, session_id, client, cwd, branch, title, spec, created_at)
		VALUES (?, 'pending', ?, ?, ?, ?, ?, ?, ?)`,
		kindNames[r.Kind], sess.GetId(), sess.GetClient(), sess.GetCwd(), r.Branch, r.Title, data, now())
	if err != nil {
		return nil, err
	}
	seq, _ := res.LastInsertId()
	return one(s.db, scanRequest, selectRequest+`WHERE seq = ?`, seq)
}

// Request 按 ID 查找请求.
func (s *Store) Request(id string) (*pairv1.Interaction, error) {
	seq, err := requestSeq(id)
	if err != nil {
		return nil, err
	}
	return one(s.db, scanRequest, selectRequest+`WHERE seq = ?`, seq)
}

// Requests 按创建顺序列出请求, includeClosed 为假时只列出 pending 请求.
func (s *Store) Requests(includeClosed bool) ([]*pairv1.Interaction, error) {
	if includeClosed {
		return list(s.db, scanRequest, selectRequest+`ORDER BY seq`)
	}
	return list(s.db, scanRequest, selectRequest+`WHERE state = 'pending' ORDER BY seq`)
}

// CloseRequest 把 pending 请求置为终态 state 并记录回应, 返回更新后的请求. answer 带有意见时, 在同一事务中把它们标为已送达.
// 请求不存在时返回 ErrNotFound, 已结束时返回当前请求与 ErrClosed.
func (s *Store) CloseRequest(id string, state pairv1.InteractionState, answer *pairv1.Answer) (*pairv1.Interaction, error) {
	seq, err := requestSeq(id)
	if err != nil {
		return nil, err
	}
	data := []byte("null")
	if answer != nil {
		if data, err = protojson.Marshal(answer); err != nil {
			return nil, err
		}
	}
	var r *pairv1.Interaction
	err = s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE requests SET state = ?, answer = ?, closed_at = ? WHERE seq = ? AND state = 'pending'`,
			stateNames[state], data, now(), seq)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if r, err = one(tx, scanRequest, selectRequest+`WHERE seq = ?`, seq); err == nil && n == 0 {
			err = ErrClosed
		}
		if err != nil {
			return err
		}
		var ids []string
		for _, n := range answer.GetNotes() {
			ids = append(ids, n.Id)
		}
		_, err = deliverNotes(tx, ids, pairv1.NoteMethod_NOTE_METHOD_REVIEW)
		return err
	})
	return r, err
}

// ---------- 事件 ----------

// AppendEvent 分配递增序号与时间后持久化事件, 并只保留最近 10000 条. 返回带序号与时间的副本.
func (s *Store) AppendEvent(e *pairv1.Event) (*pairv1.Event, error) {
	e = proto.CloneOf(e)
	e.Seq, e.At = 0, now()
	data, err := protojson.Marshal(e)
	if err != nil {
		return nil, err
	}
	err = s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO events (data) VALUES (?)`, data)
		if err != nil {
			return err
		}
		e.Seq, _ = res.LastInsertId()
		_, err = tx.Exec(`DELETE FROM events WHERE seq <= ?`, e.Seq-eventKeep)
		return err
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

// LastSeq 返回最新的事件序号, 没有事件时为 0.
func (s *Store) LastSeq() (int64, error) {
	var seq int64
	err := s.db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM events`).Scan(&seq)
	return seq, err
}

// EventsSince 返回序号大于 seq 的事件, 按序号升序, 最多 limit 条; limit <= 0 时不限条数.
func (s *Store) EventsSince(seq int64, limit int) ([]*pairv1.Event, error) {
	if limit <= 0 {
		limit = -1
	}
	return list(s.db, scanEvent, `SELECT seq, data FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, seq, limit)
}

// scanEvent 读取事件; 序号以列为准, payload 写入时尚未分配序号.
func scanEvent(sc scanner) (*pairv1.Event, error) {
	var seq int64
	var data []byte
	if err := sc.Scan(&seq, &data); err != nil {
		return nil, err
	}
	e := &pairv1.Event{}
	if err := decode.Unmarshal(data, e); err != nil {
		return nil, err
	}
	e.Seq = seq
	return e, nil
}
