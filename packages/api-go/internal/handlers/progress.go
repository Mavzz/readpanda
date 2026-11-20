package handlers

import (
	"database/sql"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/lib/pq"

	"github.com/Mavzz/readpanda/api-go/internal/config"
	"github.com/Mavzz/readpanda/api-go/internal/database"
	"github.com/Mavzz/readpanda/api-go/internal/models"
	"github.com/Mavzz/readpanda/api-go/internal/utils"
)

// isForeignKeyViolation reports whether err is a Postgres FK violation — here,
// progress published for a book (or by a user) that no longer exists.
func isForeignKeyViolation(err error) bool {
	pqErr, ok := err.(*pq.Error)
	return ok && pqErr.Code == "23503"
}

// ProgressHandler handles reading-progress operations.
type ProgressHandler struct {
	Config *config.Config
}

func NewProgressHandler(cfg *config.Config) *ProgressHandler {
	return &ProgressHandler{Config: cfg}
}

// progressPct mirrors the mobile client's arithmetic exactly (see
// readingProgressStore's toActiveBook): the reader is *on* currentPage, so the
// page in front of them counts as read. Both ends have to agree, or a reader's
// own marker would jump the moment the server's number replaced the local one.
func progressPct(currentPage, totalPages int) int {
	if totalPages <= 0 {
		return 0
	}
	pct := int(math.Round(float64(currentPage+1) / float64(totalPages) * 100))
	if pct > 100 {
		return 100
	}
	return pct
}

// effectiveReadAt is when a progress save says its page was read. The app
// queues saves made offline and sends them later, so the page may have been
// read long before the request arrives. Anything missing or unreadable is
// read now, and so is a time ahead of the server's clock: a phone set to the
// future must not be able to pin its page over every later one.
func effectiveReadAt(raw string, now time.Time) time.Time {
	if raw == "" {
		return now
	}
	readAt, err := time.Parse(time.RFC3339, raw)
	if err != nil || readAt.After(now) {
		return now
	}
	return readAt.UTC()
}

// PutMyProgress — PUT /progress/{bookId}  {"current_page": 40, "total_pages": 210, "read_at": "…"}
//
// Publishes where the caller is in a book. The mobile app keeps its own
// position locally and reads from there, so this is a broadcast for other
// people's pace tracks rather than a save the reader waits on.
func (h *ProgressHandler) PutMyProgress(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	bookID := mux.Vars(r)["bookId"]
	if bookID == "" {
		http.Error(w, `{"error": "Book id is required"}`, http.StatusBadRequest)
		return
	}

	var req struct {
		CurrentPage int    `json:"current_page"`
		TotalPages  int    `json:"total_pages"`
		ReadAt      string `json:"read_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}
	if req.CurrentPage < 0 || req.TotalPages < 0 {
		http.Error(w, `{"error": "Page numbers cannot be negative"}`, http.StatusBadRequest)
		return
	}

	// Where the spoiler line was before this save, so the response can say
	// whether moving it unlocked anything.
	previousFurthest, err := furthestPageFor(userID, bookID)
	if err != nil {
		http.Error(w, `{"error": "Failed to save reading progress"}`, http.StatusInternalServerError)
		return
	}

	now := time.Now().UTC()
	readAt := effectiveReadAt(req.ReadAt, now)
	var stored models.ReadingProgress
	// A save read before the stored one is late, not newer: a phone that was
	// offline for a day syncing after the iPad has moved on. It keeps the
	// stored page, length and time, so it can't drag the reader backwards on
	// everyone's pace track.
	//
	// Backing out of the reader before the PDF reports its length sends a
	// total_pages of 0. That must not erase a length we already knew, or the
	// reader would drop to 0% on everyone else's track — the same guard the
	// client applies to its local copy.
	//
	// furthest_page only ever climbs, late saves included. It is the line the
	// comment spoiler rule is drawn at, so flipping back to re-read an earlier
	// chapter must not re-lock comments the reader has already been shown,
	// and pages really read offline still unlock theirs.
	err = database.DB.QueryRow(
		`INSERT INTO reading_progress (user_id, book_id, current_page, total_pages, furthest_page, last_read_at, updated_at)
		 VALUES ($1, $2, $3, $4, $3, $5, $6)
		 ON CONFLICT (user_id, book_id) DO UPDATE
		    SET current_page = CASE WHEN EXCLUDED.last_read_at >= reading_progress.last_read_at
		                            THEN EXCLUDED.current_page
		                            ELSE reading_progress.current_page END,
		        total_pages  = CASE WHEN EXCLUDED.last_read_at >= reading_progress.last_read_at
		                             AND EXCLUDED.total_pages > 0
		                            THEN EXCLUDED.total_pages
		                            ELSE reading_progress.total_pages END,
		        furthest_page = GREATEST(reading_progress.furthest_page, EXCLUDED.current_page),
		        last_read_at = GREATEST(reading_progress.last_read_at, EXCLUDED.last_read_at),
		        updated_at   = EXCLUDED.updated_at
		 RETURNING user_id, book_id, current_page, total_pages, furthest_page, last_read_at`,
		userID, bookID, req.CurrentPage, req.TotalPages, readAt, now,
	).Scan(&stored.UserID, &stored.BookID, &stored.CurrentPage, &stored.TotalPages, &stored.FurthestPage, &stored.LastReadAt)
	if isForeignKeyViolation(err) {
		http.Error(w, `{"error": "Book not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to save reading progress"}`, http.StatusInternalServerError)
		return
	}
	stored.ProgressPct = progressPct(stored.CurrentPage, stored.TotalPages)

	// Comments on the pages this save just carried the reader past: other
	// people's, in rooms the reader belongs to, counted by thread the way
	// GetBookComments locks them. Nothing here says which page — the reader
	// has reached all of them, so the next fetch returns them anyway. Best
	// effort: a failed count means the client skips one re-fetch, not that
	// the save failed.
	if stored.FurthestPage > previousFurthest {
		if err := database.DB.QueryRow(
			`SELECT COUNT(*) FROM book_comments c
			   JOIN book_comments root ON root.id = COALESCE(c.parent_id, c.id)
			  WHERE c.book_id = $2 AND c.user_id <> $1
			    AND c.deleted_at IS NULL
			    AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = $1 AND b.blocked_id IN (c.user_id, root.user_id))
			    AND root.page > $3 AND root.page <= $4
			    AND root.user_id <> $1
			    AND c.room_id IN (
			        SELECT id FROM rooms WHERE admin_id = $1
			        UNION
			        SELECT room_id FROM room_members WHERE user_id = $1
			    )`,
			userID, bookID, previousFurthest, stored.FurthestPage,
		).Scan(&stored.NewlyUnlocked); err != nil {
			log.Printf("Failed to count comments unlocked for %s in %s: %v", userID, bookID, err)
		}
	}

	// The first reader to open a book is how the catalogue learns its length
	// (Book detail's "{pages} pages"). Best effort: a failure here leaves the
	// meta line without a page count, it doesn't fail the save.
	if stored.TotalPages > 0 {
		if _, err := database.DB.Exec(
			`UPDATE books SET page_count = $2, pages_from_lookup = false
			  WHERE book_id = $1 AND (page_count IS NULL OR pages_from_lookup)`,
			bookID, stored.TotalPages,
		); err != nil {
			log.Printf("Failed to record page count for %s: %v", bookID, err)
		}
	}

	recordActivity(userID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(stored)
}

// GetMyProgress — GET /progress
//
// Every book the reader has a position in, most recently read first. Local
// storage is what a device renders; this is how a second device (or a
// reinstall) finds out what the reader was already in the middle of.
func (h *ProgressHandler) GetMyProgress(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}

	rows, err := database.DB.Query(
		`SELECT p.user_id, p.book_id, p.current_page, p.total_pages, p.furthest_page, p.last_read_at,
		        b.book_id, b.title, b.cover_image_url, b.manuscript_url
		   FROM reading_progress p
		   JOIN books b ON b.book_id = p.book_id
		  WHERE p.user_id = $1
		  ORDER BY p.last_read_at DESC`,
		userID,
	)
	if err != nil {
		http.Error(w, `{"error": "Failed to get reading progress"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	progress := []models.MyBookProgress{}
	for rows.Next() {
		var p models.MyBookProgress
		if err := rows.Scan(
			&p.UserID, &p.BookID, &p.CurrentPage, &p.TotalPages, &p.FurthestPage, &p.LastReadAt,
			&p.Book.BookID, &p.Book.Title, &p.Book.CoverImageURL, &p.Book.ManuscriptURL,
		); err != nil {
			http.Error(w, `{"error": "Failed to scan reading progress"}`, http.StatusInternalServerError)
			return
		}
		p.ProgressPct = progressPct(p.CurrentPage, p.TotalPages)
		progress = append(progress, p)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, `{"error": "Failed to get reading progress"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(progress)
}

// GetRoomProgress — GET /room/{id}/progress
//
// The pace track for what the room is currently reading: every member of the
// room, whether or not they've opened the book. Members only — a room's pace
// is not public.
func (h *ProgressHandler) GetRoomProgress(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	roomID := mux.Vars(r)["id"]

	var currentBookID sql.NullString
	err := database.DB.QueryRow(`SELECT current_book_id FROM rooms WHERE id = $1`, roomID).Scan(&currentBookID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to get room progress"}`, http.StatusInternalServerError)
		return
	}

	member, err := isRoomMember(roomID, userID)
	if err != nil {
		http.Error(w, `{"error": "Failed to get room progress"}`, http.StatusInternalServerError)
		return
	}
	if !member {
		http.Error(w, `{"error": "Not a member of this room"}`, http.StatusForbidden)
		return
	}

	progress := models.RoomProgress{RoomID: roomID, Members: []models.MemberProgress{}}
	// Nothing chosen yet: an empty track, not an error. The room page renders
	// this state (it's the room's own first run).
	if !currentBookID.Valid {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(progress)
		return
	}
	progress.BookID = currentBookID.String

	// LEFT JOIN, so a member who hasn't opened the book is still on the track
	// at page 0 rather than missing from it. Ordered like GetRoomDetail's
	// member list so the two screens agree on who comes first.
	rows, err := database.DB.Query(
		`SELECT m.user_id, u.username,
		        COALESCE(p.current_page, 0), COALESCE(p.total_pages, 0), p.last_read_at
		   FROM room_members m
		   JOIN users u ON u.uuid = m.user_id
		   LEFT JOIN reading_progress p ON p.user_id = m.user_id AND p.book_id = $2
		  WHERE m.room_id = $1
		  ORDER BY (m.role = 'admin') DESC, m.joined_at`,
		roomID, currentBookID.String,
	)
	if err != nil {
		http.Error(w, `{"error": "Failed to get room progress"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var m models.MemberProgress
		var lastReadAt sql.NullTime
		if err := rows.Scan(&m.UserID, &m.Username, &m.CurrentPage, &m.TotalPages, &lastReadAt); err != nil {
			http.Error(w, `{"error": "Failed to scan member progress"}`, http.StatusInternalServerError)
			return
		}
		if lastReadAt.Valid {
			t := lastReadAt.Time
			m.LastReadAt = &t
		}
		m.ProgressPct = progressPct(m.CurrentPage, m.TotalPages)
		progress.Members = append(progress.Members, m)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, `{"error": "Failed to get room progress"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(progress)
}
