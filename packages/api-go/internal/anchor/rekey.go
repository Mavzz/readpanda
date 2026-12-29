package anchor

import (
	"database/sql"
	"fmt"

	"github.com/lib/pq"
)

// Merge is two or more threads that become one under the current rule.
type Merge struct {
	RoomID, BookID string
	Page           int
	// Texts is each thread's passage, oldest first.
	Texts []string
}

// Plan is what bringing the stored keys up to date changes.
type Plan struct {
	Comments int // every stored comment, replies and deleted ones included
	Changed  int // those whose key is out of date
	Merges   []Merge
}

// Rekey works out every stored comment's key again with Key, and saves the
// ones that differ when apply is set. Only anchor_key changes. Safe to repeat:
// a second run finds nothing to do.
//
// A thread can join another but never come apart: texts that matched under
// the rule before this one (case and runs of spaces) still match.
func Rekey(db *sql.DB, apply bool) (Plan, error) {
	var plan Plan
	tx, err := db.Begin()
	if err != nil {
		return plan, err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id, room_id, book_id, page, COALESCE(anchor_text, ''), anchor_key, parent_id IS NULL
	                         FROM book_comments ORDER BY created_at, id FOR UPDATE`)
	if err != nil {
		return plan, fmt.Errorf("reading comments: %w", err)
	}
	defer rows.Close()

	type thread struct{ roomID, bookID, key string }
	merges := map[thread]*Merge{}
	oldKeys := map[thread]map[string]bool{}
	var order []thread
	var ids, keys []string
	for rows.Next() {
		var id, roomID, bookID, text, stored string
		var page int
		var isRoot bool
		if err := rows.Scan(&id, &roomID, &bookID, &page, &text, &stored, &isRoot); err != nil {
			return plan, fmt.Errorf("reading comments: %w", err)
		}
		plan.Comments++
		key := Key(page, text)
		if key != stored {
			ids = append(ids, id)
			keys = append(keys, key)
		}
		// Replies follow their first comment, so they don't make a thread.
		if !isRoot {
			continue
		}
		t := thread{roomID, bookID, key}
		if merges[t] == nil {
			merges[t] = &Merge{RoomID: roomID, BookID: bookID, Page: page}
			oldKeys[t] = map[string]bool{}
			order = append(order, t)
		}
		if !oldKeys[t][stored] {
			oldKeys[t][stored] = true
			merges[t].Texts = append(merges[t].Texts, text)
		}
	}
	if err := rows.Err(); err != nil {
		return plan, fmt.Errorf("reading comments: %w", err)
	}
	rows.Close()

	plan.Changed = len(ids)
	for _, t := range order {
		if len(merges[t].Texts) > 1 {
			plan.Merges = append(plan.Merges, *merges[t])
		}
	}
	if !apply || len(ids) == 0 {
		return plan, nil
	}

	if _, err := tx.Exec(`UPDATE book_comments c SET anchor_key = k.key
	                        FROM unnest($1::text[], $2::text[]) AS k(id, key)
	                       WHERE c.id = k.id`, pq.Array(ids), pq.Array(keys)); err != nil {
		return plan, fmt.Errorf("saving keys: %w", err)
	}
	return plan, tx.Commit()
}
