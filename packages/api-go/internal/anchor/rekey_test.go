package anchor_test

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/Mavzz/readpanda/api-go/internal/anchor"
	"github.com/Mavzz/readpanda/api-go/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

func must(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// Every column of every comment except the key, to show nothing else moved.
func fingerprint(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out string
	if err := db.QueryRow(`SELECT string_agg((to_jsonb(c) - 'anchor_key')::text, E'\n' ORDER BY id) FROM book_comments c`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRekey(t *testing.T) {
	db := testdb.Require(t)
	user := uuid.New().String()
	must(t, db, `INSERT INTO users (uuid, username, email, login_type, role) VALUES ($1, 'alice', 'alice@example.com', 'email', 'user')`, user)
	must(t, db, `INSERT INTO books (book_id, title, status) VALUES ('b', 'Cranford', 1)`)
	for _, room := range []string{"r1", "r2"} {
		must(t, db, `INSERT INTO rooms (id, name, admin_id) VALUES ($1, $1, $2)`, room, user)
	}

	add := func(id, room string, page int, text any, key string, parent any) {
		t.Helper()
		must(t, db, `INSERT INTO book_comments (id, room_id, book_id, user_id, page, anchor_text, anchor_key, body, parent_id)
		             VALUES ($1, $2, 'b', $3, $4, $5, $6, 'hello', $7)`, id, room, user, page, text, key, parent)
	}
	add("1-iphone", "r1", 4, "see him.\n”", "old-a", nil)
	add("2-reply", "r1", 4, "see him.\n”", "old-a", "1-iphone")
	add("3-android", "r1", 4, "see him.”", "old-b", nil)
	add("4-other-room", "r2", 4, "see him.”", "old-b", nil)
	add("5-other-page", "r1", 5, "see him.”", "old-c", nil)
	add("6-page-level", "r1", 4, nil, "page:4", nil)
	must(t, db, `UPDATE book_comments SET deleted_at = now(), deleted_by = 'author', body = '' WHERE id = '1-iphone'`)
	before := fingerprint(t, db)

	keys := func() map[string]string {
		t.Helper()
		rows, err := db.Query(`SELECT id, anchor_key FROM book_comments`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]string{}
		for rows.Next() {
			var id, key string
			if err := rows.Scan(&id, &key); err != nil {
				t.Fatal(err)
			}
			got[id] = key
		}
		return got
	}

	check := func(apply bool) {
		t.Helper()
		plan, err := anchor.Rekey(db, apply)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Comments != 6 || plan.Changed != 5 {
			t.Errorf("plan = %d comments, %d changed; want 6 and 5", plan.Comments, plan.Changed)
		}
		if len(plan.Merges) != 1 || len(plan.Merges[0].Texts) != 2 || plan.Merges[0].RoomID != "r1" || plan.Merges[0].Page != 4 {
			t.Errorf("merges = %+v, want the two r1 threads on page 4", plan.Merges)
		}
	}

	// Listing changes nothing.
	check(false)
	if got := keys(); got["1-iphone"] != "old-a" || got["3-android"] != "old-b" {
		t.Fatalf("a dry run saved keys: %v", got)
	}

	check(true)
	got := keys()
	if got["1-iphone"] != got["3-android"] || got["2-reply"] != got["1-iphone"] {
		t.Errorf("the thread, its reply and its twin should share a key: %v", got)
	}
	if got["5-other-page"] == got["1-iphone"] || got["6-page-level"] != "page:4" {
		t.Errorf("another page's or the page's own thread was pulled in: %v", got)
	}
	if after := fingerprint(t, db); after != before {
		t.Errorf("something other than the key changed:\n%s\n---\n%s", before, after)
	}

	// And it's safe to repeat.
	plan, err := anchor.Rekey(db, true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Changed != 0 || len(plan.Merges) != 0 {
		t.Errorf("second run still had work: %+v", plan)
	}
}
