package handlers

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/Mavzz/readpanda/api-go/internal/config"
	"github.com/Mavzz/readpanda/api-go/internal/database"
	"github.com/Mavzz/readpanda/api-go/internal/utils"
)

// Analytics for writers and admins (portal-analytics). Counts only: nothing
// here identifies a reader (R5.6).

type AnalyticsHandler struct {
	Config *config.Config
}

func NewAnalyticsHandler(cfg *config.Config) *AnalyticsHandler {
	return &AnalyticsHandler{Config: cfg}
}

type myBook struct {
	BookID        string  `json:"book_id"`
	Title         string  `json:"title"`
	CoverImageURL *string `json:"cover_image_url"`
	Readers       int     `json:"readers"`
	NewReaders    int     `json:"new_readers"`
	// Null under minReaders (R5.5).
	Finished *int `json:"finished"`
	Comments int  `json:"comments"`
	RoomsNow int  `json:"rooms_now"`
}

type myBooksTotals struct {
	Readers    int `json:"readers"`
	NewReaders int `json:"new_readers"`
	Comments   int `json:"comments"`
	RoomsNow   int `json:"rooms_now"`
}

// MyBooksAnalytics — GET /analytics/me/books?weeks=4|12|52
// The caller's own uploads, most new readers first, with totals across them
// (R4.1, R4.2). New readers and comments are those in the range.
func (h *AnalyticsHandler) MyBooksAnalytics(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	weeks, ok := parseWeeks(w, r)
	if !ok {
		return
	}
	start, err := rangeStart(weeks)
	if err != nil {
		adminDBError(w, err)
		return
	}

	rows, err := database.DB.Query(
		`SELECT b.book_id, COALESCE(b.title, ''), b.cover_image_url,
		        rd.readers, rd.new_readers, rd.finished, cm.n, rn.n
		   FROM books b
		   LEFT JOIN LATERAL (
		       SELECT count(*) AS readers,
		              count(*) FILTER (WHERE p.started_at >= $2) AS new_readers,
		              count(*) FILTER (WHERE `+isFinished+`) AS finished
		         FROM reading_progress p
		        WHERE p.book_id = b.book_id AND `+isReader+`
		   ) rd ON true
		   LEFT JOIN LATERAL (
		       SELECT count(*) AS n FROM book_comments c
		        WHERE c.book_id = b.book_id AND c.created_at >= $2 AND c.deleted_at IS NULL
		   ) cm ON true
		   LEFT JOIN LATERAL (
		       SELECT count(*) AS n FROM rooms rm WHERE rm.current_book_id = b.book_id
		   ) rn ON true
		  WHERE b.user_id = $1
		  ORDER BY rd.new_readers DESC, rd.readers DESC, b.title, b.book_id`,
		userID, start,
	)
	if err != nil {
		adminDBError(w, err)
		return
	}
	defer rows.Close()

	books := []myBook{}
	var totals myBooksTotals
	for rows.Next() {
		var b myBook
		var finished int
		if err := rows.Scan(&b.BookID, &b.Title, &b.CoverImageURL, &b.Readers, &b.NewReaders, &finished, &b.Comments, &b.RoomsNow); err != nil {
			adminDBError(w, err)
			return
		}
		if b.Readers >= minReaders {
			b.Finished = &finished
		}
		totals.Readers += b.Readers
		totals.NewReaders += b.NewReaders
		totals.Comments += b.Comments
		totals.RoomsNow += b.RoomsNow
		books = append(books, b)
	}
	if err := rows.Err(); err != nil {
		adminDBError(w, err)
		return
	}
	adminJSON(w, http.StatusOK, map[string]interface{}{
		"range_start": start.Format(dateOnly),
		"totals":      totals,
		"books":       books,
	})
}

const dateOnly = "2006-01-02"

// isAdminCaller says whether the request's token carries the admin role, as
// utils.RequireAdmin decides, without answering 403 when it doesn't. The
// token has already been checked by ExtractUserID.
func isAdminCaller(r *http.Request, secret string) bool {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	claims, err := utils.DecodeToken(token, secret)
	return err == nil && claims.Role == "admin"
}

type bookUploader struct {
	Username string `json:"username"`
}

type bookInfo struct {
	BookID        string        `json:"book_id"`
	Title         string        `json:"title"`
	CoverImageURL *string       `json:"cover_image_url"`
	Genre         string        `json:"genre"`
	Subgenre      string        `json:"subgenre"`
	Uploader      *bookUploader `json:"uploader"` // null for a seeded book (R5.1)
}

// bookProgress is how far readers have got (R5.4): the share of the book
// up to their furthest page, in quarters.
type bookProgress struct {
	Under25       int `json:"under_25"`
	To50          int `json:"to_50"`
	To75          int `json:"to_75"`
	To100         int `json:"to_100"`
	Finished      int `json:"finished"`
	LengthUnknown int `json:"length_unknown"`
}

type bookWeek struct {
	WeekStart string `json:"week_start"`
	Comments  int    `json:"comments"`
	// Left out under minReaders (R5.5).
	NewReaders *int `json:"new_readers,omitempty"`
}

type bookAnalytics struct {
	RangeStart            string     `json:"range_start"`
	Book                  bookInfo   `json:"book"`
	Readers               int        `json:"readers"`
	NewReaders            int        `json:"new_readers"`
	StartedBeforeTracking int        `json:"started_before_tracking"`
	Active7d              int        `json:"active_7d"`
	Active30d             int        `json:"active_30d"`
	RoomsNow              int        `json:"rooms_now"`
	RoomMembersNow        int        `json:"room_members_now"`
	SavedToBuckets        int        `json:"saved_to_buckets"`
	Comments              int        `json:"comments"`
	Highlights            int        `json:"highlights"`
	Weeks                 []bookWeek `json:"weeks"`
	// Under minReaders these are left out of the response, not just the
	// page, so a single reader can't be picked out (R5.5).
	BreakdownHidden bool          `json:"breakdown_hidden"`
	Finished        *int          `json:"finished,omitempty"`
	Progress        *bookProgress `json:"progress,omitempty"`
}

// BookAnalytics — GET /analytics/books/{bookId}?weeks=4|12|52
// One book, for its uploader or an admin (R5.7); anyone else is told it
// doesn't exist. Counts only: no reader's name, id or words (R5.6).
func (h *AnalyticsHandler) BookAnalytics(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	weeks, ok := parseWeeks(w, r)
	if !ok {
		return
	}
	bookID := mux.Vars(r)["bookId"]

	var out bookAnalytics
	var uploaderID, uploaderName sql.NullString
	err := database.DB.QueryRow(
		`SELECT b.book_id, COALESCE(b.title, ''), b.cover_image_url, COALESCE(b.genre, ''), COALESCE(b.subgenre, ''),
		        b.user_id::text, u.username
		   FROM books b LEFT JOIN users u ON u.uuid = b.user_id
		  WHERE b.book_id = $1`, bookID,
	).Scan(&out.Book.BookID, &out.Book.Title, &out.Book.CoverImageURL, &out.Book.Genre, &out.Book.Subgenre, &uploaderID, &uploaderName)
	if err == sql.ErrNoRows || (err == nil && uploaderID.String != userID && !isAdminCaller(r, h.Config.JWTSecret)) {
		adminError(w, http.StatusNotFound, "Book not found")
		return
	}
	if err != nil {
		adminDBError(w, err)
		return
	}
	if uploaderName.Valid {
		out.Book.Uploader = &bookUploader{Username: uploaderName.String}
	}

	start, err := rangeStart(weeks)
	if err != nil {
		adminDBError(w, err)
		return
	}
	out.RangeStart = start.Format(dateOnly)

	// Readers and how far they've got, in one pass over their positions.
	var p bookProgress
	if err := database.DB.QueryRow(
		`SELECT count(*),
		        count(*) FILTER (WHERE p.started_at >= $2),
		        count(*) FILTER (WHERE p.started_at IS NULL),
		        count(*) FILTER (WHERE p.last_read_at >= now() - interval '7 days'),
		        count(*) FILTER (WHERE p.last_read_at >= now() - interval '30 days'),
		        count(*) FILTER (WHERE p.total_pages = 0),
		        count(*) FILTER (WHERE `+isFinished+`),
		        count(*) FILTER (WHERE p.total_pages > 0 AND NOT (`+isFinished+`) AND (p.furthest_page + 1)::float / p.total_pages < 0.25),
		        count(*) FILTER (WHERE p.total_pages > 0 AND NOT (`+isFinished+`) AND (p.furthest_page + 1)::float / p.total_pages >= 0.25 AND (p.furthest_page + 1)::float / p.total_pages < 0.5),
		        count(*) FILTER (WHERE p.total_pages > 0 AND NOT (`+isFinished+`) AND (p.furthest_page + 1)::float / p.total_pages >= 0.5 AND (p.furthest_page + 1)::float / p.total_pages < 0.75),
		        count(*) FILTER (WHERE p.total_pages > 0 AND NOT (`+isFinished+`) AND (p.furthest_page + 1)::float / p.total_pages >= 0.75)
		   FROM reading_progress p JOIN books b ON b.book_id = p.book_id
		  WHERE p.book_id = $1 AND `+isReader,
		bookID, start,
	).Scan(&out.Readers, &out.NewReaders, &out.StartedBeforeTracking, &out.Active7d, &out.Active30d,
		&p.LengthUnknown, &p.Finished, &p.Under25, &p.To50, &p.To75, &p.To100); err != nil {
		adminDBError(w, err)
		return
	}

	// Rooms reading it now, buckets it's in (not the writer's own), and what
	// was said and marked in the range.
	if err := database.DB.QueryRow(
		`SELECT (SELECT count(*) FROM rooms WHERE current_book_id = $1),
		        (SELECT count(*) FROM room_members m JOIN rooms rm ON rm.id = m.room_id WHERE rm.current_book_id = $1),
		        (SELECT count(*) FROM user_bucket_books ubb JOIN user_buckets ub ON ub.id = ubb.bucket_id
		          WHERE ubb.book_id = $1 AND ub.user_id IS DISTINCT FROM $3::uuid),
		        (SELECT count(*) FROM book_comments WHERE book_id = $1 AND created_at >= $2 AND deleted_at IS NULL),
		        (SELECT count(*) FROM book_highlights WHERE book_id = $1 AND created_at >= $2 AND user_id IS DISTINCT FROM $3::uuid)`,
		bookID, start, uploaderID,
	).Scan(&out.RoomsNow, &out.RoomMembersNow, &out.SavedToBuckets, &out.Comments, &out.Highlights); err != nil {
		adminDBError(w, err)
		return
	}

	hidden := out.Readers < minReaders
	rows, err := database.DB.Query(
		`SELECT ws,
		        (SELECT count(*) FROM book_comments c
		          WHERE c.book_id = $3 AND c.deleted_at IS NULL AND c.created_at >= ws AND c.created_at < ws + interval '1 week'),
		        (SELECT count(*) FROM reading_progress p JOIN books b ON b.book_id = p.book_id
		          WHERE p.book_id = $3 AND `+isReader+` AND p.started_at >= ws AND p.started_at < ws + interval '1 week')
		   FROM `+weekSeries+`
		  ORDER BY ws`,
		start, weeks, bookID,
	)
	if err != nil {
		adminDBError(w, err)
		return
	}
	defer rows.Close()
	out.Weeks = []bookWeek{}
	for rows.Next() {
		var ws time.Time
		var wk bookWeek
		var newReaders int
		if err := rows.Scan(&ws, &wk.Comments, &newReaders); err != nil {
			adminDBError(w, err)
			return
		}
		wk.WeekStart = ws.Format(dateOnly)
		if !hidden {
			n := newReaders
			wk.NewReaders = &n
		}
		out.Weeks = append(out.Weeks, wk)
	}
	if err := rows.Err(); err != nil {
		adminDBError(w, err)
		return
	}

	out.BreakdownHidden = hidden
	if !hidden {
		finished := p.Finished
		out.Finished = &finished
		out.Progress = &p
	}
	adminJSON(w, http.StatusOK, out)
}

type platformTotals struct {
	Accounts     int `json:"accounts"`
	Signups      int `json:"signups"`
	Comments     int `json:"comments"`
	RoomsCreated int `json:"rooms_created"`
}

type platformWeek struct {
	WeekStart string `json:"week_start"`
	Signups   int    `json:"signups"`
	// Null for a week that ended before activity was first recorded (R6.4).
	Active       *int `json:"active"`
	Comments     int  `json:"comments"`
	RoomsCreated int  `json:"rooms_created"`
}

type topBook struct {
	BookID     string  `json:"book_id"`
	Title      string  `json:"title"`
	Writer     *string `json:"writer"` // null for a seeded book
	NewReaders int     `json:"new_readers"`
	Readers    int     `json:"readers"`
	Comments   int     `json:"comments"`
}

// PlatformAnalytics — GET /admin/analytics/platform?weeks=4|12|52 (admins)
// Signups, active readers, comments and rooms per week, headline numbers,
// and the top books (R6). The Deleted reader is never counted (R6.6).
func (h *AnalyticsHandler) PlatformAnalytics(w http.ResponseWriter, r *http.Request) {
	if _, ok := utils.RequireAdmin(w, r, h.Config.JWTSecret); !ok {
		return
	}
	weeks, ok := parseWeeks(w, r)
	if !ok {
		return
	}
	start, err := rangeStart(weeks)
	if err != nil {
		adminDBError(w, err)
		return
	}

	// Activity has only been recorded since this feature shipped. A week that
	// ended before the first day on record wasn't tracked, which isn't the
	// same as nobody reading (R6.4).
	var trackingSince sql.NullTime
	if err := database.DB.QueryRow(`SELECT min(day)::timestamp FROM reader_activity`).Scan(&trackingSince); err != nil {
		adminDBError(w, err)
		return
	}
	tracked := func(weekStart time.Time) bool {
		return trackingSince.Valid && weekStart.AddDate(0, 0, 7).After(trackingSince.Time)
	}

	rows, err := database.DB.Query(
		`SELECT ws,
		        (SELECT count(*) FROM users WHERE uuid <> $3 AND created_at >= ws AND created_at < ws + interval '1 week'),
		        (SELECT count(DISTINCT user_id) FROM reader_activity WHERE day >= ws::date AND day < (ws + interval '1 week')::date),
		        (SELECT count(*) FROM book_comments WHERE deleted_at IS NULL AND created_at >= ws AND created_at < ws + interval '1 week'),
		        (SELECT count(*) FROM rooms WHERE created_at >= ws AND created_at < ws + interval '1 week')
		   FROM `+weekSeries+`
		  ORDER BY ws`,
		start, weeks, deletedReaderUUID,
	)
	if err != nil {
		adminDBError(w, err)
		return
	}
	defer rows.Close()
	series := []platformWeek{}
	var totals platformTotals
	for rows.Next() {
		var ws time.Time
		var wk platformWeek
		var active int
		if err := rows.Scan(&ws, &wk.Signups, &active, &wk.Comments, &wk.RoomsCreated); err != nil {
			adminDBError(w, err)
			return
		}
		wk.WeekStart = ws.Format(dateOnly)
		if tracked(ws) {
			n := active
			wk.Active = &n
		}
		totals.Signups += wk.Signups
		totals.Comments += wk.Comments
		totals.RoomsCreated += wk.RoomsCreated
		series = append(series, wk)
	}
	if err := rows.Err(); err != nil {
		adminDBError(w, err)
		return
	}

	// Last full week, and the week before it, whatever the range (R6.2).
	var lastWeek time.Time
	var activeLast, activeBefore int
	if err := database.DB.QueryRow(
		`WITH lw AS (SELECT date_trunc('week', localtimestamp) - interval '1 week' AS s)
		 SELECT lw.s,
		        (SELECT count(DISTINCT user_id) FROM reader_activity WHERE day >= lw.s::date AND day < (lw.s + interval '1 week')::date),
		        (SELECT count(DISTINCT user_id) FROM reader_activity WHERE day >= (lw.s - interval '1 week')::date AND day < lw.s::date)
		   FROM lw`,
	).Scan(&lastWeek, &activeLast, &activeBefore); err != nil {
		adminDBError(w, err)
		return
	}
	var activeLastPtr, activeBeforePtr *int
	if tracked(lastWeek) {
		activeLastPtr = &activeLast
	}
	if tracked(lastWeek.AddDate(0, 0, -7)) {
		activeBeforePtr = &activeBefore
	}

	if err := database.DB.QueryRow(`SELECT count(*) FROM users WHERE uuid <> $1`, deletedReaderUUID).Scan(&totals.Accounts); err != nil {
		adminDBError(w, err)
		return
	}

	top, topBy, err := topBooks(start)
	if err != nil {
		adminDBError(w, err)
		return
	}

	var since *string
	if trackingSince.Valid {
		s := trackingSince.Time.Format(dateOnly)
		since = &s
	}
	adminJSON(w, http.StatusOK, map[string]interface{}{
		"range_start":        start.Format(dateOnly),
		"totals":             totals,
		"active_last_week":   activeLastPtr,
		"active_week_before": activeBeforePtr,
		"tracking_since":     since,
		"weeks":              series,
		"top_books":          top,
		"top_by":             topBy,
	})
}

// topBooks is the ten books that gained the most readers since start. With
// no new reader anywhere in the range (start dates only exist from launch),
// it falls back to the most read books overall and says so (R6.5).
func topBooks(start time.Time) ([]topBook, string, error) {
	query := func(order, keep string) ([]topBook, error) {
		rows, err := database.DB.Query(
			`SELECT b.book_id, COALESCE(b.title, ''), u.username, rd.new_readers, rd.readers, cm.n
			   FROM books b
			   LEFT JOIN users u ON u.uuid = b.user_id
			   JOIN LATERAL (
			       SELECT count(*) AS readers, count(*) FILTER (WHERE p.started_at >= $1) AS new_readers
			         FROM reading_progress p WHERE p.book_id = b.book_id AND `+isReader+`
			   ) rd ON true
			   LEFT JOIN LATERAL (
			       SELECT count(*) AS n FROM book_comments c
			        WHERE c.book_id = b.book_id AND c.deleted_at IS NULL AND c.created_at >= $1
			   ) cm ON true
			  WHERE `+keep+` > 0
			  ORDER BY `+order+`, b.title, b.book_id
			  LIMIT 10`, start)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []topBook{}
		for rows.Next() {
			var t topBook
			var writer sql.NullString
			if err := rows.Scan(&t.BookID, &t.Title, &writer, &t.NewReaders, &t.Readers, &t.Comments); err != nil {
				return nil, err
			}
			if writer.Valid {
				t.Writer = &writer.String
			}
			out = append(out, t)
		}
		return out, rows.Err()
	}
	top, err := query(`rd.new_readers DESC, rd.readers DESC`, `rd.new_readers`)
	if err != nil || len(top) > 0 {
		return top, "new_readers", err
	}
	top, err = query(`rd.readers DESC`, `rd.readers`)
	return top, "readers", err
}
