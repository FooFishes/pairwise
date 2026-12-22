package store

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

// ---------- 意见 ----------
//
// 意见 ID 为 n-<自增序号>. place 列以 JSON 存 NotePlace. 只有队列中的意见能修改与删除.

var (
	noteStates = map[pairv1.NoteState]string{
		pairv1.NoteState_NOTE_STATE_QUEUED:    "queued",
		pairv1.NoteState_NOTE_STATE_DELIVERED: "delivered",
	}
	noteMethods = map[pairv1.NoteMethod]string{
		pairv1.NoteMethod_NOTE_METHOD_COPY:   "copy",
		pairv1.NoteMethod_NOTE_METHOD_REVIEW: "review",
	}
)

const selectNote = `SELECT seq, state, place, text, method, created_at, updated_at, delivered_at FROM notes `

func scanNote(sc scanner) (*pairv1.Note, error) {
	var (
		seq           int64
		state, method string
		place         []byte
		n             = &pairv1.Note{Place: &pairv1.NotePlace{}}
	)
	if err := sc.Scan(&seq, &state, &place, &n.Text, &method, &n.CreatedAt, &n.UpdatedAt, &n.DeliveredAt); err != nil {
		return nil, err
	}
	n.Id = "n-" + strconv.FormatInt(seq, 10)
	n.State, n.Method = keyOf(noteStates, state), keyOf(noteMethods, method)
	return n, decode.Unmarshal(place, n.Place)
}

// noteSeq 解析意见 ID, 格式不对时返回 ErrNotFound.
func noteSeq(id string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(id, "n-"), 10, 64)
	if err != nil || !strings.HasPrefix(id, "n-") {
		return 0, ErrNotFound
	}
	return n, nil
}

// AddNote 把意见放进队列, 返回带 ID 与时间的意见.
func (s *Store) AddNote(place *pairv1.NotePlace, text string) (*pairv1.Note, error) {
	data, err := protojson.Marshal(place)
	if err != nil {
		return nil, err
	}
	t := now()
	res, err := s.db.Exec(`INSERT INTO notes (state, place, text, created_at, updated_at) VALUES ('queued', ?, ?, ?, ?)`, data, text, t, t)
	if err != nil {
		return nil, err
	}
	seq, _ := res.LastInsertId()
	return one(s.db, scanNote, selectNote+`WHERE seq = ?`, seq)
}

// Notes 按写下的顺序列出全部意见.
func (s *Store) Notes() ([]*pairv1.Note, error) {
	return list(s.db, scanNote, selectNote+`ORDER BY seq`)
}

// EditNote 改写队列中意见的文字. 意见不存在时返回 ErrNotFound, 已送出时返回 ErrClosed.
func (s *Store) EditNote(id, text string) (*pairv1.Note, error) {
	var n *pairv1.Note
	err := s.queued(id, func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`UPDATE notes SET text = ?, updated_at = ? WHERE seq = ?`, text, now(), seq)
		if err == nil {
			n, err = one(tx, scanNote, selectNote+`WHERE seq = ?`, seq)
		}
		return err
	})
	return n, err
}

// DeleteNote 删除队列中的意见. 意见不存在时返回 ErrNotFound, 已送出时返回 ErrClosed.
func (s *Store) DeleteNote(id string) error {
	return s.queued(id, func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`DELETE FROM notes WHERE seq = ?`, seq)
		return err
	})
}

// queued 在事务中确认意见仍在队列中, 再执行 fn.
func (s *Store) queued(id string, fn func(*sql.Tx, int64) error) error {
	seq, err := noteSeq(id)
	if err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		var state string
		if err := tx.QueryRow(`SELECT state FROM notes WHERE seq = ?`, seq).Scan(&state); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if state != "queued" {
			return ErrClosed
		}
		return fn(tx, seq)
	})
}

// DeliverNotes 把队列中的意见标为已送达并记下送出方式, 返回被标记的意见. 已送出或不存在的 ID 跳过.
func (s *Store) DeliverNotes(ids []string, method pairv1.NoteMethod) ([]*pairv1.Note, error) {
	var out []*pairv1.Note
	err := s.tx(func(tx *sql.Tx) (err error) {
		out, err = deliverNotes(tx, ids, method)
		return err
	})
	return out, err
}

func deliverNotes(tx *sql.Tx, ids []string, method pairv1.NoteMethod) ([]*pairv1.Note, error) {
	var out []*pairv1.Note
	t := now()
	for _, id := range ids {
		seq, err := noteSeq(id)
		if err != nil {
			continue
		}
		res, err := tx.Exec(`UPDATE notes SET state = 'delivered', method = ?, delivered_at = ? WHERE seq = ? AND state = 'queued'`,
			noteMethods[method], t, seq)
		if err != nil {
			return nil, err
		}
		if k, _ := res.RowsAffected(); k == 0 {
			continue
		}
		n, err := one(tx, scanNote, selectNote+`WHERE seq = ?`, seq)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// ---------- 改动 ----------
//
// 改动 ID 为 c-<自增序号>. data 列以 JSON 存 Change, 只保留最近 1000 条.

const changeKeep = 1000

// AddChange 记录一次改动, 返回带 ID 与时间的副本.
func (s *Store) AddChange(c *pairv1.Change) (*pairv1.Change, error) {
	c = proto.CloneOf(c)
	c.Id, c.At = "", now()
	data, err := protojson.Marshal(c)
	if err != nil {
		return nil, err
	}
	err = s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO changes (session_id, data, created_at) VALUES (?, ?, ?)`, c.GetSession().GetId(), data, c.At)
		if err != nil {
			return err
		}
		seq, _ := res.LastInsertId()
		c.Id = "c-" + strconv.FormatInt(seq, 10)
		_, err = tx.Exec(`DELETE FROM changes WHERE seq <= ?`, seq-changeKeep)
		return err
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Changes 返回最近的改动, 新的在前, 最多 limit 条; since 大于 0 时只返回此后的改动.
func (s *Store) Changes(limit int, since int64) ([]*pairv1.Change, error) {
	return list(s.db, scanChange, `SELECT seq, data FROM changes WHERE created_at >= ? ORDER BY seq DESC LIMIT ?`, since, limit)
}

func scanChange(sc scanner) (*pairv1.Change, error) {
	var seq int64
	var data []byte
	if err := sc.Scan(&seq, &data); err != nil {
		return nil, err
	}
	c := &pairv1.Change{}
	if err := decode.Unmarshal(data, c); err != nil {
		return nil, err
	}
	c.Id = "c-" + strconv.FormatInt(seq, 10)
	return c, nil
}
