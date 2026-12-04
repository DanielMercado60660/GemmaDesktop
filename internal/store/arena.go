package store

import (
	"database/sql"
	"encoding/json"
)

// ArenaSummaries keeps potentially large winning patches out of the history list.
func (s *Store) ArenaSummaries(workspaceID string) ([]Doc, error) {
	rows, err := s.db.Query(`SELECT json_remove(body,'$.results[0].patch','$.results[1].patch') FROM entities
		WHERE kind='arena' AND json_extract(body,'$.workspaceId')=? ORDER BY updated DESC,id DESC LIMIT 20`, workspaceID)
	return readArenaRecords(rows, err)
}

func (s *Store) PendingArenaRecovery() ([]Doc, error) {
	rows, err := s.db.Query(`SELECT body FROM entities WHERE kind='arena' AND
		(json_extract(body,'$.status') IN ('preparing','running') OR
		json_extract(body,'$.publication.status') IN ('applying','recovery_required'))`)
	return readArenaRecords(rows, err)
}

func readArenaRecords(rows *sql.Rows, err error) ([]Doc, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Doc{}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var doc Doc
		if err = json.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, err
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}
