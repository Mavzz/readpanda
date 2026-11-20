package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// activeToday is whether the reader has an activity row for today.
func (a *api) activeToday(u user) bool {
	a.t.Helper()
	return a.count(`SELECT count(*) FROM reader_activity WHERE user_id = $1 AND day = localtimestamp::date`, u.ID) == 1
}

// portal-analytics R1.1, R1.3, R2.1: reading, commenting, highlighting and
// joining a room each mark the reader active today, once; reading for the
// first time records when they started.
func TestActivityRecorded(t *testing.T) {
	a := newAPI(t)
	reader, commenter, highlighter, joiner, opener := a.user("reader"), a.user("commenter"), a.user("highlighter"), a.user("joiner"), a.user("opener")
	owner := a.user("owner")
	book := a.book("Dune")
	club := a.newRoom(owner, "Club")
	a.joinRoom(commenter, club)
	open := a.newRoom(owner, "Open")
	a.setOpen(owner, open, true)
	a.exec(`DELETE FROM reader_activity`) // the room setup above counts too

	// Looking isn't reading.
	a.must(http.StatusOK, "GET", "/progress", &reader, nil, nil)
	if a.activeToday(reader) {
		t.Error("reading the progress list shouldn't count as activity")
	}

	a.putProgress(reader, book, 3, 300)
	a.putProgress(reader, book, 4, 300)
	if !a.activeToday(reader) || a.count(`SELECT count(*) FROM reader_activity WHERE user_id = $1`, reader.ID) != 1 {
		t.Error("saving progress twice should mark the reader active today, once")
	}
	if a.count(`SELECT count(*) FROM reading_progress WHERE user_id = $1 AND started_at IS NOT NULL`, reader.ID) != 1 {
		t.Error("a first progress save should record when the reader started (R2.1)")
	}
	a.exec(`UPDATE reading_progress SET started_at = '2026-01-01' WHERE user_id = $1`, reader.ID)
	a.putProgress(reader, book, 5, 300)
	if a.count(`SELECT count(*) FROM reading_progress WHERE user_id = $1 AND started_at = '2026-01-01'`, reader.ID) != 1 {
		t.Error("later saves shouldn't move the start date")
	}

	a.comment(commenter, club, book, map[string]any{"page": 1, "body": "Great opening"})
	a.must(http.StatusCreated, "POST", "/books/"+book+"/highlights", &highlighter,
		map[string]any{"page": 2, "anchor_text": "Fear is the mind-killer"}, nil)
	a.joinRoom(joiner, club)
	a.must(http.StatusOK, "POST", "/room/"+open.ID+"/join", &opener, nil, nil)
	for _, u := range []user{commenter, highlighter, joiner, opener} {
		if !a.activeToday(u) {
			t.Errorf("%s should be active today", u.Name)
		}
	}
	if n := a.count(`SELECT count(*) FROM reader_activity`); n != 5 {
		t.Errorf("%d activity rows, want 5: one per reader", n)
	}
}

// portal-analytics R1.2: if the activity can't be recorded, what the reader
// did still goes through.
func TestActivityFailureDoesNotFailTheAction(t *testing.T) {
	a := newAPI(t)
	reader := a.user("reader")
	book := a.book("Dune")
	a.exec(`ALTER TABLE reader_activity RENAME TO reader_activity_away`)
	t.Cleanup(func() { a.exec(`ALTER TABLE IF EXISTS reader_activity_away RENAME TO reader_activity`) })

	a.putProgress(reader, book, 3, 300)
	if a.count(`SELECT count(*) FROM reading_progress WHERE user_id = $1`, reader.ID) != 1 {
		t.Error("the progress should be saved even though the activity wasn't")
	}
}

// portal-analytics R1.4: only the account and the day, gone with the account.
func TestActivityGoesWithTheAccount(t *testing.T) {
	a := newAPI(t)
	reader := a.user("reader")
	a.putProgress(reader, a.book("Dune"), 3, 300)
	if !a.activeToday(reader) {
		t.Fatal("expected activity")
	}
	if n := a.count(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'reader_activity'`); n != 2 {
		t.Errorf("reader_activity has %d columns, want just the account and the day", n)
	}
	a.must(http.StatusNoContent, "DELETE", "/users/me", &reader, nil, nil)
	if n := a.count(`SELECT count(*) FROM reader_activity WHERE user_id = $1`, reader.ID); n != 0 {
		t.Errorf("%d activity rows left after deleting the account", n)
	}
}

// portal-analytics R3.1: /users/me says whether the account is an admin.
func TestMeHasRole(t *testing.T) {
	a := newAPI(t)
	reader, admin := a.user("reader"), a.userWithRole("mod", "admin")
	for _, c := range []struct {
		u    user
		want string
	}{{reader, "user"}, {admin, "admin"}} {
		var me struct {
			Role string `json:"role"`
		}
		a.must(http.StatusOK, "GET", "/users/me", &c.u, nil, &me)
		if me.Role != c.want {
			t.Errorf("%s: role %q, want %q", c.u.Name, me.Role, c.want)
		}
	}
}

type bookListing struct {
	Books []struct {
		ID      string `json:"id"`
		Readers *int   `json:"readers"`
	} `json:"books"`
}

func readersOf(l bookListing, id string) int {
	for _, b := range l.Books {
		if b.ID == id && b.Readers != nil {
			return *b.Readers
		}
	}
	return -1
}

// portal-analytics R8.1, R4.4: the book lists say how many read each book,
// not counting its writer or the Deleted reader.
func TestBookListsHaveReaders(t *testing.T) {
	a := newAPI(t)
	writer, ada, bob := a.user("writer"), a.user("ada"), a.user("bob")
	mine := a.book("Mine")
	quiet := a.book("Quiet")
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id = $2`, writer.ID, mine)
	a.putProgress(ada, mine, 3, 100)
	a.putProgress(bob, mine, 9, 100)
	a.putProgress(writer, mine, 50, 100) // their own book
	a.exec(`INSERT INTO reading_progress (user_id, book_id) VALUES ('00000000-0000-0000-0000-000000000000', $1)`, mine)

	var own, all bookListing
	a.must(http.StatusOK, "GET", "/books", &writer, nil, &own)
	a.must(http.StatusOK, "GET", "/books/all", &ada, nil, &all)
	if got := readersOf(own, mine); got != 2 {
		t.Errorf("/books readers %d, want 2", got)
	}
	if got := readersOf(all, mine); got != 2 {
		t.Errorf("/books/all readers %d, want 2", got)
	}
	if got := readersOf(all, quiet); got != 0 {
		t.Errorf("/books/all readers of an unread book %d, want 0", got)
	}
}

// portal-analytics R8.4: when Discover's Popular row ranks books equally, the
// one more people have read comes first, whatever the never-counted views.
func TestDiscoverBreaksTiesByReaders(t *testing.T) {
	a := newAPI(t)
	me := a.user("me")
	read := a.book("Well read")
	newer := a.book("Newer, many views")
	a.exec(`UPDATE books SET created_at = now() - interval '30 days', views = 0 WHERE book_id = $1`, read)
	a.exec(`UPDATE books SET created_at = now(), views = 9999 WHERE book_id = $1`, newer)
	for _, name := range []string{"r1", "r2", "r3"} {
		a.putProgress(a.user(name), read, 5, 100)
	}
	// Not this week: equal on readers this week, so it comes down to the tie-break.
	a.exec(`UPDATE reading_progress SET last_read_at = now() - interval '20 days'`)

	var got struct {
		Popular []struct {
			BookID string `json:"book_id"`
		} `json:"popular"`
	}
	a.must(http.StatusOK, "GET", "/discover", &me, nil, &got)
	order := []string{}
	for _, b := range got.Popular {
		if b.BookID == read || b.BookID == newer {
			order = append(order, b.BookID)
		}
	}
	if len(order) != 2 || order[0] != read {
		t.Errorf("popular order %v, want the well-read book (%s) first", order, read)
	}
}

type myBooksResponse struct {
	RangeStart string `json:"range_start"`
	Totals     struct {
		Readers    int `json:"readers"`
		NewReaders int `json:"new_readers"`
		Comments   int `json:"comments"`
		RoomsNow   int `json:"rooms_now"`
	} `json:"totals"`
	Books []struct {
		BookID     string `json:"book_id"`
		Title      string `json:"title"`
		Readers    int    `json:"readers"`
		NewReaders int    `json:"new_readers"`
		Finished   *int   `json:"finished"`
		Comments   int    `json:"comments"`
		RoomsNow   int    `json:"rooms_now"`
	} `json:"books"`
}

// portal-analytics R4.1, R4.2, R4.4, R5.5, R7.1, R9.1: a writer's own books,
// most new readers first, their own reading left out, finishes hidden
// under 5 readers.
func TestMyBooksAnalytics(t *testing.T) {
	a := newAPI(t)
	writer, other := a.user("writer"), a.user("other")
	busy, quiet, notMine := a.book("Busy"), a.book("Quiet"), a.book("Someone else's")
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id IN ($2, $3)`, writer.ID, busy, quiet)
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id = $2`, other.ID, notMine)

	a.must(http.StatusUnauthorized, "GET", "/analytics/me/books", nil, nil, nil)
	a.must(http.StatusBadRequest, "GET", "/analytics/me/books?weeks=7", &writer, nil, nil)

	// Busy: six readers, two finished, one from before start dates were kept.
	for i, name := range []string{"r1", "r2", "r3", "r4", "r5", "r6"} {
		page := 10
		if i < 2 {
			page = 99
		}
		a.putProgress(a.user(name), busy, page, 100)
	}
	a.exec(`UPDATE reading_progress p SET started_at = NULL FROM users u WHERE u.uuid = p.user_id AND u.username = 'r6'`)
	a.putProgress(writer, busy, 99, 100) // their own: not a reader, not a finish
	a.exec(`INSERT INTO reading_progress (user_id, book_id) VALUES ('00000000-0000-0000-0000-000000000000', $1)`, busy)
	// Quiet: two readers.
	a.putProgress(a.user("q1"), quiet, 99, 100)
	a.putProgress(a.user("q2"), quiet, 5, 100)

	// Comments on Busy: two in range, one deleted, one long ago.
	club := a.newRoom(other, "Club")
	a.exec(`UPDATE rooms SET current_book_id = $1 WHERE id = $2`, busy, club.ID)
	for _, id := range []string{"c1", "c2", "c3", "c4"} {
		a.commentRow(id, club.ID, busy, other, nil)
	}
	a.exec(`UPDATE book_comments SET deleted_at = now(), body = '' WHERE id = 'c3'`)
	a.exec(`UPDATE book_comments SET created_at = now() - interval '2 years' WHERE id = 'c4'`)

	var got myBooksResponse
	a.must(http.StatusOK, "GET", "/analytics/me/books", &writer, nil, &got)
	if len(got.Books) != 2 || got.Books[0].BookID != busy || got.Books[1].BookID != quiet {
		t.Fatalf("books %+v, want Busy then Quiet, and not someone else's", got.Books)
	}
	b := got.Books[0]
	if b.Readers != 6 || b.NewReaders != 5 || b.Finished == nil || *b.Finished != 2 || b.Comments != 2 || b.RoomsNow != 1 {
		t.Errorf("Busy %+v (finished %v), want 6 readers, 5 new, 2 finished, 2 comments, 1 room", b, b.Finished)
	}
	q := got.Books[1]
	if q.Readers != 2 || q.NewReaders != 2 || q.Finished != nil {
		t.Errorf("Quiet %+v, want 2 readers and finishes hidden under 5", q)
	}
	if got.Totals.Readers != 8 || got.Totals.NewReaders != 7 || got.Totals.Comments != 2 || got.Totals.RoomsNow != 1 {
		t.Errorf("totals %+v", got.Totals)
	}
	if got.RangeStart == "" {
		t.Error("want range_start")
	}

	var none myBooksResponse
	reader := a.user("just.a.reader")
	a.must(http.StatusOK, "GET", "/analytics/me/books?weeks=4", &reader, nil, &none)
	if none.Books == nil || len(none.Books) != 0 || none.Totals.Readers != 0 {
		t.Errorf("no books: %+v, want an empty list and zero totals", none)
	}
}

type bookAnalyticsResponse struct {
	Book struct {
		BookID   string `json:"book_id"`
		Title    string `json:"title"`
		Uploader *struct {
			Username string `json:"username"`
		} `json:"uploader"`
	} `json:"book"`
	Readers               int `json:"readers"`
	NewReaders            int `json:"new_readers"`
	StartedBeforeTracking int `json:"started_before_tracking"`
	Active7d              int `json:"active_7d"`
	Active30d             int `json:"active_30d"`
	RoomsNow              int `json:"rooms_now"`
	RoomMembersNow        int `json:"room_members_now"`
	SavedToBuckets        int `json:"saved_to_buckets"`
	Comments              int `json:"comments"`
	Highlights            int `json:"highlights"`
	Weeks                 []struct {
		WeekStart  string `json:"week_start"`
		Comments   int    `json:"comments"`
		NewReaders *int   `json:"new_readers"`
	} `json:"weeks"`
	BreakdownHidden bool `json:"breakdown_hidden"`
	Finished        *int `json:"finished"`
	Progress        *struct {
		Under25, To50, To75, To100, Finished, LengthUnknown int
	} `json:"progress"`
}

// The progress bands use snake_case keys.
type progressBands struct {
	Under25       int `json:"under_25"`
	To50          int `json:"to_50"`
	To75          int `json:"to_75"`
	To100         int `json:"to_100"`
	Finished      int `json:"finished"`
	LengthUnknown int `json:"length_unknown"`
}

// portal-analytics R5.7, R9.1: the uploader and admins only; anyone else,
// and any unknown book, is "Book not found".
func TestBookAnalyticsAccess(t *testing.T) {
	a := newAPI(t)
	writer, other, admin := a.user("writer"), a.user("other"), a.userWithRole("mod", "admin")
	mine, seeded := a.book("Mine"), a.book("Seeded")
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id = $2`, writer.ID, mine)

	a.must(http.StatusUnauthorized, "GET", "/analytics/books/"+mine, nil, nil, nil)
	a.must(http.StatusBadRequest, "GET", "/analytics/books/"+mine+"?weeks=5", &writer, nil, nil)
	a.must(http.StatusOK, "GET", "/analytics/books/"+mine, &writer, nil, nil)
	a.must(http.StatusOK, "GET", "/analytics/books/"+mine, &admin, nil, nil)
	for _, path := range []string{"/analytics/books/" + mine, "/analytics/books/bk_nope", "/analytics/books/" + seeded} {
		var e struct {
			Error string `json:"error"`
		}
		a.must(http.StatusNotFound, "GET", path, &other, nil, &e)
		if e.Error != "Book not found" {
			t.Errorf("%s: %q, want the same answer as a book that doesn't exist", path, e.Error)
		}
	}
	var s bookAnalyticsResponse
	a.must(http.StatusOK, "GET", "/analytics/books/"+seeded, &admin, nil, &s)
	if s.Book.Uploader != nil || s.Book.Title != "Seeded" {
		t.Errorf("seeded book %+v, want no uploader (shown as ReadPanda)", s.Book)
	}
}

// portal-analytics R5.1–R5.6: counts, how far readers got, weekly series,
// and nothing that identifies a reader.
func TestBookAnalytics(t *testing.T) {
	a := newAPI(t)
	writer, admin := a.user("writer"), a.userWithRole("mod", "admin")
	book := a.book("Dune")
	a.exec(`UPDATE books SET user_id = $1, genre = 'Fiction', subgenre = 'Sci-fi' WHERE book_id = $2`, writer.ID, book)

	// One reader in each band of a 100-page book, and one with no length yet.
	readers := map[string]int{"under": 0, "quarter": 30, "half": 60, "most": 80, "done": 99}
	ids := []string{}
	names := []string{}
	for name, page := range readers {
		u := a.user(name)
		a.putProgress(u, book, page, 100)
		ids, names = append(ids, u.ID), append(names, name)
	}
	unknown := a.user("unknown.length")
	a.exec(`INSERT INTO reading_progress (user_id, book_id, current_page, total_pages) VALUES ($1, $2, 4, 0)`, unknown.ID, book)
	ids, names = append(ids, unknown.ID), append(names, unknown.Name)
	a.exec(`UPDATE reading_progress p SET started_at = NULL, last_read_at = now() - interval '10 days' FROM users u WHERE u.uuid = p.user_id AND u.username = 'under'`)
	a.exec(`UPDATE reading_progress p SET last_read_at = now() - interval '40 days' FROM users u WHERE u.uuid = p.user_id AND u.username = 'quarter'`)
	a.putProgress(writer, book, 99, 100) // their own: not counted

	club := a.newRoom(writer, "Club")
	a.joinRoom(a.user("member"), club)
	a.exec(`UPDATE rooms SET current_book_id = $1 WHERE id = $2`, book, club.ID)
	a.exec(`INSERT INTO user_buckets (id, user_id, name) VALUES ('ub_r', $1, 'Mine'), ('ub_w', $2, 'Own')`, ids[0], writer.ID)
	a.exec(`INSERT INTO user_bucket_books (bucket_id, book_id) VALUES ('ub_r', $1), ('ub_w', $1)`, book)
	a.exec(`INSERT INTO book_highlights (id, user_id, book_id, anchor_text) VALUES ('h1', $1, $3, 'x'), ('h2', $2, $3, 'y')`, ids[1], writer.ID, book)
	a.commentRow("c1", club.ID, book, writer, nil)

	var raw json.RawMessage
	a.must(http.StatusOK, "GET", "/analytics/books/"+book, &admin, nil, &raw)
	var got bookAnalyticsResponse
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Book.Uploader == nil || got.Book.Uploader.Username != "writer" {
		t.Errorf("uploader %+v, want writer", got.Book.Uploader)
	}
	want := bookAnalyticsResponse{Readers: 6, NewReaders: 5, StartedBeforeTracking: 1, Active7d: 4, Active30d: 5,
		RoomsNow: 1, RoomMembersNow: 2, SavedToBuckets: 1, Comments: 1, Highlights: 1}
	if got.Readers != want.Readers || got.NewReaders != want.NewReaders || got.StartedBeforeTracking != want.StartedBeforeTracking ||
		got.Active7d != want.Active7d || got.Active30d != want.Active30d || got.RoomsNow != want.RoomsNow ||
		got.RoomMembersNow != want.RoomMembersNow || got.SavedToBuckets != want.SavedToBuckets ||
		got.Comments != want.Comments || got.Highlights != want.Highlights {
		t.Errorf("counts %+v", got)
	}
	var bands struct {
		Progress progressBands `json:"progress"`
	}
	_ = json.Unmarshal(raw, &bands)
	if bands.Progress != (progressBands{Under25: 1, To50: 1, To75: 1, To100: 1, Finished: 1, LengthUnknown: 1}) {
		t.Errorf("progress %+v, want one in each band", bands.Progress)
	}
	if got.BreakdownHidden || got.Finished == nil || *got.Finished != 1 {
		t.Errorf("hidden %v finished %v, want shown with 1 finished", got.BreakdownHidden, got.Finished)
	}
	if len(got.Weeks) != 12 {
		t.Fatalf("%d weeks, want 12", len(got.Weeks))
	}
	last := got.Weeks[11]
	if last.NewReaders == nil || *last.NewReaders != 5 || last.Comments != 1 {
		t.Errorf("this week %+v, want 5 new readers and 1 comment", last)
	}

	// R5.6: no reader's id or username anywhere.
	body := string(raw)
	for i := range ids {
		if strings.Contains(body, ids[i]) || strings.Contains(body, `"`+names[i]+`"`) {
			t.Errorf("the response mentions reader %s", names[i])
		}
	}
}

// portal-analytics R5.5: under 5 readers the breakdowns aren't sent at all.
func TestBookAnalyticsHidesBreakdownsUnderFive(t *testing.T) {
	a := newAPI(t)
	writer := a.user("writer")
	book := a.book("Small")
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id = $2`, writer.ID, book)
	for _, name := range []string{"a1", "a2", "a3", "a4"} {
		a.putProgress(a.user(name), book, 99, 100)
	}
	var raw json.RawMessage
	a.must(http.StatusOK, "GET", "/analytics/books/"+book, &writer, nil, &raw)
	body := string(raw)
	for _, key := range []string{`"progress"`, `"finished"`, `"new_readers":`} {
		if key == `"new_readers":` {
			// The headline count stays; only the weekly series loses it.
			if strings.Count(body, key) != 1 {
				t.Errorf("new_readers appears %d times, want only the headline", strings.Count(body, key))
			}
			continue
		}
		if strings.Contains(body, key) {
			t.Errorf("under 5 readers the response shouldn't have %s", key)
		}
	}
	var got bookAnalyticsResponse
	_ = json.Unmarshal(raw, &got)
	if !got.BreakdownHidden || got.Readers != 4 {
		t.Errorf("hidden %v readers %d, want hidden with 4 readers", got.BreakdownHidden, got.Readers)
	}

	a.putProgress(a.user("a5"), book, 1, 100)
	a.must(http.StatusOK, "GET", "/analytics/books/"+book, &writer, nil, &got)
	if got.BreakdownHidden || got.Progress == nil || got.Finished == nil || *got.Finished != 4 {
		t.Errorf("at 5 readers: hidden %v finished %v, want shown", got.BreakdownHidden, got.Finished)
	}
}

type platformResponse struct {
	RangeStart string `json:"range_start"`
	Totals     struct {
		Accounts     int `json:"accounts"`
		Signups      int `json:"signups"`
		Comments     int `json:"comments"`
		RoomsCreated int `json:"rooms_created"`
	} `json:"totals"`
	ActiveLastWeek   *int    `json:"active_last_week"`
	ActiveWeekBefore *int    `json:"active_week_before"`
	TrackingSince    *string `json:"tracking_since"`
	Weeks            []struct {
		WeekStart    string `json:"week_start"`
		Signups      int    `json:"signups"`
		Active       *int   `json:"active"`
		Comments     int    `json:"comments"`
		RoomsCreated int    `json:"rooms_created"`
	} `json:"weeks"`
	TopBooks []struct {
		BookID     string  `json:"book_id"`
		Title      string  `json:"title"`
		Writer     *string `json:"writer"`
		NewReaders int     `json:"new_readers"`
		Readers    int     `json:"readers"`
		Comments   int     `json:"comments"`
	} `json:"top_books"`
	TopBy string `json:"top_by"`
}

// activeOn records a reader active on a day, days after this week's Monday.
func (a *api) activeOn(u user, days int) {
	a.t.Helper()
	a.exec(`INSERT INTO reader_activity (user_id, day) VALUES ($1, (date_trunc('week', localtimestamp) + $2 * interval '1 day')::date) ON CONFLICT DO NOTHING`, u.ID, days)
}

// portal-analytics R6.1, R9.1: admins only.
func TestPlatformAnalyticsAccess(t *testing.T) {
	a := newAPI(t)
	reader, admin := a.user("reader"), a.userWithRole("mod", "admin")
	a.must(http.StatusUnauthorized, "GET", "/admin/analytics/platform", nil, nil, nil)
	a.must(http.StatusForbidden, "GET", "/admin/analytics/platform", &reader, nil, nil)
	a.must(http.StatusBadRequest, "GET", "/admin/analytics/platform?weeks=3", &admin, nil, nil)

	// Nothing recorded yet: every week is "not tracked", not zero (R6.4).
	var got platformResponse
	a.must(http.StatusOK, "GET", "/admin/analytics/platform", &admin, nil, &got)
	if got.TrackingSince != nil || got.ActiveLastWeek != nil || len(got.Weeks) != 12 {
		t.Fatalf("with no activity: %+v", got)
	}
	for _, wk := range got.Weeks {
		if wk.Active != nil {
			t.Errorf("week %s active %d, want not tracked", wk.WeekStart, *wk.Active)
		}
	}
}

// portal-analytics R6.2, R6.3, R6.4, R6.6: weekly series and headlines.
func TestPlatformAnalytics(t *testing.T) {
	a := newAPI(t)
	admin := a.userWithRole("mod", "admin")
	r1, r2, r3, r4 := a.user("r1"), a.user("r2"), a.user("r3"), a.user("r4")
	old := a.user("old.timer")
	a.exec(`UPDATE users SET created_at = date_trunc('week', localtimestamp) - interval '3 weeks' WHERE uuid = $1`, old.ID)

	// Tracking began on a Wednesday two weeks ago.
	a.activeOn(r1, -12)
	a.activeOn(r2, -10)
	a.activeOn(r1, -11) // same reader, same week: once
	// Last week: two readers. This week: one.
	a.activeOn(r1, -5)
	a.activeOn(r3, -3)
	a.activeOn(r4, 0)

	club := a.newRoom(r1, "Club")
	book := a.book("Dune")
	a.commentRow("c1", club.ID, book, r1, nil)
	a.commentRow("c2", club.ID, book, r2, nil)
	a.commentRow("c3", club.ID, book, r2, nil)
	a.exec(`UPDATE book_comments SET created_at = now() - interval '2 years' WHERE id = 'c3'`)

	var got platformResponse
	a.must(http.StatusOK, "GET", "/admin/analytics/platform", &admin, nil, &got)
	w := got.Weeks
	// Weeks 0–8 ended before tracking began; 9 is the partial first week
	// (r1 twice, r2), 10 is last week, 11 this week.
	for i := 0; i < 9; i++ {
		if w[i].Active != nil {
			t.Errorf("week %d (%s) active %d, want not tracked", i, w[i].WeekStart, *w[i].Active)
		}
	}
	if w[9].Active == nil || *w[9].Active != 2 {
		t.Errorf("first tracked week %v, want 2 readers", w[9].Active)
	}
	if w[10].Active == nil || *w[10].Active != 2 {
		t.Errorf("last week %v, want 2 readers", w[10].Active)
	}
	if w[11].Active == nil || *w[11].Active != 1 {
		t.Errorf("this week %v, want 1", w[11].Active)
	}
	if got.TrackingSince == nil || got.ActiveLastWeek == nil || *got.ActiveLastWeek != 2 || got.ActiveWeekBefore == nil || *got.ActiveWeekBefore != 2 {
		t.Errorf("headline active %v / %v since %v, want 2 last week, 2 the week before", got.ActiveLastWeek, got.ActiveWeekBefore, got.TrackingSince)
	}
	// Accounts: everyone but the Deleted reader. Signups: this week's six,
	// plus the old-timer three weeks back.
	if got.Totals.Accounts != 6 || got.Totals.Signups != 6 || w[8].Signups != 1 || w[11].Signups != 5 {
		t.Errorf("accounts %d signups %d (week 8: %d, this week: %d)", got.Totals.Accounts, got.Totals.Signups, w[8].Signups, w[11].Signups)
	}
	if got.Totals.Comments != 2 || w[11].Comments != 2 || got.Totals.RoomsCreated != 1 || w[11].RoomsCreated != 1 {
		t.Errorf("comments %d rooms %d", got.Totals.Comments, got.Totals.RoomsCreated)
	}
}

// portal-analytics R6.5: top books by new readers, or by all readers when
// nothing has a start date in the range.
func TestPlatformTopBooks(t *testing.T) {
	a := newAPI(t)
	admin, writer := a.userWithRole("mod", "admin"), a.user("writer")
	hot, steady := a.book("Hot"), a.book("Steady")
	a.book("Unread") // no readers: never listed
	a.exec(`UPDATE books SET user_id = $1 WHERE book_id = $2`, writer.ID, hot)
	for _, n := range []string{"h1", "h2", "h3"} {
		a.putProgress(a.user(n), hot, 5, 100)
	}
	for _, n := range []string{"s1", "s2", "s3", "s4"} {
		a.putProgress(a.user(n), steady, 5, 100)
	}
	a.exec(`UPDATE reading_progress SET started_at = NULL WHERE book_id = $1 AND user_id IN (SELECT uuid FROM users WHERE username IN ('s2','s3','s4'))`, steady)

	var got platformResponse
	a.must(http.StatusOK, "GET", "/admin/analytics/platform", &admin, nil, &got)
	if got.TopBy != "new_readers" || len(got.TopBooks) != 2 || got.TopBooks[0].BookID != hot || got.TopBooks[1].BookID != steady {
		t.Fatalf("top %+v by %s, want Hot (3 new) then Steady (1 new), not the unread one", got.TopBooks, got.TopBy)
	}
	if h := got.TopBooks[0]; h.Writer == nil || *h.Writer != "writer" || h.Readers != 3 || h.NewReaders != 3 {
		t.Errorf("Hot %+v", h)
	}
	if s := got.TopBooks[1]; s.Writer != nil || s.Readers != 4 || s.NewReaders != 1 {
		t.Errorf("Steady %+v, want a seeded book (no writer), 4 readers, 1 new", s)
	}

	a.exec(`UPDATE reading_progress SET started_at = NULL`)
	a.must(http.StatusOK, "GET", "/admin/analytics/platform", &admin, nil, &got)
	if got.TopBy != "readers" || len(got.TopBooks) != 2 || got.TopBooks[0].BookID != steady {
		t.Errorf("with no new readers: top %+v by %s, want Steady first by total readers", got.TopBooks, got.TopBy)
	}
}
