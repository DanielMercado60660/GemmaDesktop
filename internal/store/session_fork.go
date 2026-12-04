package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	forkMessageLimit = 4096
	forkHistoryLimit = 32 << 20
)

// ForkSession stores the visible conversation ancestry and the new session in
// one transaction. Run and tool identities are intentionally absent from the
// copied transcript, so a branch can never resume a parent checkpoint.
func (s *Store) ForkSession(ctx context.Context, session Doc) error {
	parentID := String(session, "parentSessionId")
	messageID := String(session, "parentMessageId")
	id := String(session, "id")
	if parentID == "" || messageID == "" || id == "" || parentID == id {
		return errors.New("A conversation branch requires a parent and a completed turn")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var boundary string
	err = tx.QueryRowContext(ctx, `SELECT updated FROM entities WHERE kind='message' AND id=? AND json_extract(body,'$.sessionId')=?`, messageID, parentID).Scan(&boundary)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("The branch point is no longer in this conversation")
	}
	if err != nil {
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.body,m.updated
		FROM entities m LEFT JOIN entities r ON r.kind='run' AND r.id=json_extract(m.body,'$.runId')
		WHERE m.kind='message' AND json_extract(m.body,'$.sessionId')=? AND (m.updated,m.id)<=(?,?)
		AND (json_extract(m.body,'$.role')='user' OR (
			json_extract(m.body,'$.role')='assistant' AND COALESCE(json_extract(m.body,'$.incomplete'),0)=0
			AND (COALESCE(json_extract(m.body,'$.runId'),'')='' OR (
				json_extract(r.body,'$.sessionId')=? AND json_extract(r.body,'$.status')='completed'
				AND COALESCE(json_extract(r.body,'$.incomplete'),0)=0))))
		ORDER BY m.updated,m.id LIMIT ?`, parentID, boundary, messageID, parentID, forkMessageLimit+1)
	if err != nil {
		return err
	}
	type entry struct{ id, body, updated string }
	var ancestors []entry
	size := 0
	for rows.Next() {
		var row entry
		if err = rows.Scan(&row.id, &row.body, &row.updated); err != nil {
			rows.Close()
			return err
		}
		size += len(row.body)
		if len(ancestors) >= forkMessageLimit || size > forkHistoryLimit {
			rows.Close()
			return errors.New("Conversation ancestry is too large to fork at this turn")
		}
		ancestors = append(ancestors, row)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(ancestors) == 0 || ancestors[len(ancestors)-1].id != messageID {
		return errors.New("Choose a completed assistant reply as the branch point")
	}
	insert := func(kind string, d Doc, updated string) error {
		body, err := json.Marshal(d)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO entities(kind,id,body,updated) VALUES(?,?,?,?)`, kind, String(d, "id"), string(body), updated)
		return err
	}
	if err := insert("session", session, Now()); err != nil {
		return err
	}
	for index, row := range ancestors {
		var original Doc
		if err := json.Unmarshal([]byte(row.body), &original); err != nil {
			return err
		}
		copy := Doc{
			"id": fmt.Sprintf("%s-%06d", id, index+1), "sessionId": id,
			"role": original["role"], "content": original["content"], "createdAt": original["createdAt"],
			"sourceMessageId": row.id, "inherited": true,
		}
		if err := insert("message", copy, row.updated); err != nil {
			return err
		}
	}
	return tx.Commit()
}
