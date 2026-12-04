package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
)

type MemoryFact struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Text        string `json:"text"`
	Source      string `json:"source"`
	SourceID    string `json:"sourceId,omitempty"`
	Status      string `json:"status"`
	Revision    int    `json:"revision"`
	UpdatedAt   string `json:"updatedAt"`
}

func (s *Store) initializeMemory() error {
	// This additive index does not alter the existing entity or event schema.
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS workspace_facts (id TEXT UNIQUE NOT NULL,workspace_id TEXT NOT NULL,text TEXT NOT NULL,source TEXT NOT NULL,source_id TEXT NOT NULL,status TEXT NOT NULL CHECK(status IN ('active','candidate')),revision INTEGER NOT NULL,updated_at TEXT NOT NULL,UNIQUE(workspace_id,text))`,
		`CREATE TABLE IF NOT EXISTS workspace_fact_dismissals (workspace_id TEXT NOT NULL,source_id TEXT NOT NULL,PRIMARY KEY(workspace_id,source_id))`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS workspace_facts_search USING fts5(text, content='workspace_facts', content_rowid='rowid')`,
		`CREATE TRIGGER IF NOT EXISTS workspace_facts_search_insert AFTER INSERT ON workspace_facts BEGIN INSERT INTO workspace_facts_search(rowid,text) VALUES(new.rowid,new.text); END`,
		`CREATE TRIGGER IF NOT EXISTS workspace_facts_search_delete AFTER DELETE ON workspace_facts BEGIN INSERT INTO workspace_facts_search(workspace_facts_search,rowid,text) VALUES('delete',old.rowid,old.text); END`,
		`CREATE TRIGGER IF NOT EXISTS workspace_facts_search_update AFTER UPDATE OF text ON workspace_facts WHEN old.text<>new.text BEGIN INSERT INTO workspace_facts_search(workspace_facts_search,rowid,text) VALUES('delete',old.rowid,old.text); INSERT INTO workspace_facts_search(rowid,text) VALUES(new.rowid,new.text); END`,
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func memoryQuery(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	terms := make([]string, 0, 8)
	seen := map[string]bool{}
	for _, word := range words {
		if len(terms) == 8 {
			break
		}
		if len([]rune(word)) < 3 || seen[word] {
			continue
		}
		switch word {
		case "the", "and", "for", "with", "this", "that", "you", "from", "can", "how", "what", "tell", "would", "please":
			continue
		}
		seen[word] = true
		terms = append(terms, `"`+word+`"`)
	}
	return strings.Join(terms, " OR ")
}

func (s *Store) MemoryFacts(ctx context.Context, workspaceID, search string, includeCandidates bool, limit int) ([]MemoryFact, error) {
	columns := `SELECT f.id,f.workspace_id,f.text,f.source,f.source_id,f.status,f.revision,f.updated_at FROM workspace_facts f`
	query := columns + ` WHERE f.workspace_id IN ('',?)`
	args := []any{workspaceID}
	order := ` ORDER BY f.updated_at DESC,f.id`
	if strings.TrimSpace(search) != "" {
		match := memoryQuery(search)
		if match == "" {
			return []MemoryFact{}, nil
		}
		query = columns + ` JOIN workspace_facts_search ON f.rowid=workspace_facts_search.rowid WHERE f.workspace_id IN ('',?) AND workspace_facts_search MATCH ?`
		args = append(args, match)
		order = ` ORDER BY workspace_facts_search.rank,f.id`
	}
	if !includeCandidates {
		query += ` AND f.status='active'`
	}
	query += order + ` LIMIT ?`
	args = append(args, min(max(limit, 1), 256))
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []MemoryFact{}
	for rows.Next() {
		var fact MemoryFact
		if err := rows.Scan(&fact.ID, &fact.WorkspaceID, &fact.Text, &fact.Source, &fact.SourceID, &fact.Status, &fact.Revision, &fact.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, fact)
	}
	return result, rows.Err()
}

func (s *Store) AddMemoryFact(ctx context.Context, fact MemoryFact) (bool, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO workspace_facts(id,workspace_id,text,source,source_id,status,revision,updated_at)
		SELECT ?,?,?,?,?,?,1,? WHERE (SELECT COUNT(*) FROM workspace_facts WHERE workspace_id=?)<128
		AND (?<>'candidate' OR NOT EXISTS(SELECT 1 FROM workspace_fact_dismissals WHERE workspace_id=? AND source_id=?))
		ON CONFLICT(workspace_id,text) DO NOTHING`, fact.ID, fact.WorkspaceID, fact.Text, fact.Source, fact.SourceID, fact.Status, Now(), fact.WorkspaceID, fact.Status, fact.WorkspaceID, fact.SourceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) UpdateMemoryFact(ctx context.Context, scope, id, text string, revision int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE workspace_facts SET text=?,status='active',revision=revision+1,updated_at=? WHERE workspace_id=? AND id=? AND revision=?`, text, Now(), scope, id, revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if n == 0 && err == nil {
		return errors.New("This fact changed or was removed. Refresh memory and try again")
	}
	return err
}

func (s *Store) DeleteMemoryFact(ctx context.Context, scope, id string, revision int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var sourceID string
	err = tx.QueryRowContext(ctx, `SELECT source_id FROM workspace_facts WHERE workspace_id=? AND id=? AND revision=?`, scope, id, revision).Scan(&sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("This fact changed or was removed. Refresh memory and try again")
	}
	if err != nil {
		return err
	}
	if sourceID != "" {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO workspace_fact_dismissals(workspace_id,source_id) VALUES(?,?)`, scope, sourceID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_facts WHERE workspace_id=? AND id=?`, scope, id); err != nil {
		return err
	}
	return tx.Commit()
}
