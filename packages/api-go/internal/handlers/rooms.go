package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"

	"github.com/Mavzz/readpanda/api-go/internal/config"
	"github.com/Mavzz/readpanda/api-go/internal/database"
	"github.com/Mavzz/readpanda/api-go/internal/models"
	"github.com/Mavzz/readpanda/api-go/internal/notify"
	"github.com/Mavzz/readpanda/api-go/internal/utils"
)

// isUniqueViolation reports whether err is a Postgres unique-constraint violation.
func isUniqueViolation(err error) bool {
	pqErr, ok := err.(*pq.Error)
	return ok && pqErr.Code == "23505"
}

// RoomHandler handles room-related operations
type RoomHandler struct {
	Config *config.Config
}

func NewRoomHandler(cfg *config.Config) *RoomHandler {
	return &RoomHandler{Config: cfg}
}

func (h *RoomHandler) CreateRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	if !requireActive(w, userID) {
		return
	}

	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		IsPrivate   *bool  `json:"is_private"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	// A room only becomes findable when its creator says so. A plain bool
	// would read a missing value as false, which is Open.
	isPrivate := req.IsPrivate == nil || *req.IsPrivate

	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 50 {
		http.Error(w, "name is required and must be 1-50 characters", http.StatusBadRequest)
		return
	}
	if refusedWords(w, "name", name) || refusedWords(w, "description", req.Description) {
		return
	}

	// Full UUID — a truncated 8-char prefix has no uniqueness check/retry, and
	// the rooms PK constraint assumes real UUID-level collision resistance.
	roomID := "rm_" + uuid.New().String()
	now := time.Now().UTC()

	// Every room gets an invite code, not just private ones — Room Detail
	// shows the code for any room ("Anyone with the code can join this room").
	maxRetries := 5
	var inviteCode string
	for i := 0; i < maxRetries; i++ {
		code, err := utils.GenerateInviteCode()
		if err != nil {
			http.Error(w, `{"error": "Failed to generate invite code"}`, http.StatusInternalServerError)
			return
		}

		_, err = database.DB.Exec(
			`INSERT INTO rooms (id,name,description,is_private,invite_code,created_at,updated_at,admin_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			roomID, name, req.Description, isPrivate, code, now, now, userID,
		)
		if err == nil {
			inviteCode = code
			break
		}
		// Only retry on an invite_code collision (check-then-insert race);
		// any other error is a real failure.
		if !isUniqueViolation(err) {
			http.Error(w, `{"error": "Failed to create room"}`, http.StatusInternalServerError)
			return
		}
		if i == maxRetries-1 {
			http.Error(w, `{"error": "Could not generate a unique invite code"}`, http.StatusInternalServerError)
			return
		}
	}

	// The creator is a member of their own room (member #1 on Room Detail).
	if _, err := database.DB.Exec(
		`INSERT INTO room_members (room_id, user_id, role, joined_at) VALUES ($1, $2, 'admin', $3)
		 ON CONFLICT (room_id, user_id) DO NOTHING`,
		roomID, userID, now,
	); err != nil {
		http.Error(w, `{"error": "Failed to add creator to room"}`, http.StatusInternalServerError)
		return
	}

	respondRoomCreated(w, roomID, name, req.Description, isPrivate, &inviteCode, userID, now)
}

func respondRoomCreated(w http.ResponseWriter, roomID, name, description string, isPrivate bool, inviteCode *string, adminID string, now time.Time) {
	room := models.Room{
		ID:          roomID,
		Name:        name,
		Description: description,
		IsPrivate:   isPrivate,
		InviteCode:  inviteCode,
		CreatedAt:   now,
		UpdatedAt:   now,
		AdminID:     adminID,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(room)
}

func (h *RoomHandler) GetMyRooms(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	// Pull to refresh on Home and Rooms (report-block R10.1).
	if !requireActive(w, userID) {
		return
	}

	var rows *sql.Rows
	var err error
	rows, err = database.DB.Query(
		`
			SELECT r.id, r.name, r.description, r.invite_code, r.is_private, r.admin_id, r.created_at, r.updated_at,
			       r.current_book_id, r.current_bucket_id,
			       b.book_id, b.title, b.cover_image_url, b.manuscript_url
			FROM rooms r
			LEFT JOIN books b ON b.book_id = r.current_book_id
			WHERE r.admin_id = $1 OR r.id IN (SELECT room_id FROM room_members WHERE user_id = $1)`,
		userID,
	)
	if err != nil {
		http.Error(w, `{"error": "Failed to get rooms"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	rooms := []models.RoomSummary{}

	for rows.Next() {
		var room models.RoomSummary
		var bookID, bookTitle sql.NullString
		var coverURL, manuscriptURL *string
		err := rows.Scan(
			&room.ID, &room.Name, &room.Description, &room.InviteCode, &room.IsPrivate, &room.AdminID, &room.CreatedAt, &room.UpdatedAt,
			&room.CurrentBookID, &room.CurrentBucketID,
			&bookID, &bookTitle, &coverURL, &manuscriptURL,
		)
		if err != nil {
			http.Error(w, `{"error": "Failed to get room"}`, http.StatusInternalServerError)
			return
		}
		if bookID.Valid {
			room.CurrentBook = &models.BookPreview{
				BookID:        bookID.String,
				Title:         bookTitle.String,
				CoverImageURL: coverURL,
				ManuscriptURL: manuscriptURL,
			}
		}
		rooms = append(rooms, room)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, `{"error": "Failed to get rooms"}`, http.StatusInternalServerError)
		return
	}
	rows.Close()

	for i := range rooms {
		var bookID sql.NullString
		if rooms[i].CurrentBookID != nil {
			bookID = sql.NullString{String: *rooms[i].CurrentBookID, Valid: true}
		}
		members, groupPct, err := loadRoomMembers(rooms[i].ID, bookID, userID)
		if err != nil {
			http.Error(w, `{"error": "Failed to get room members"}`, http.StatusInternalServerError)
			return
		}
		rooms[i].Members = members
		rooms[i].GroupProgressPct = groupPct
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(rooms)
}

const (
	openRoomsDefaultLimit = 20
	openRoomsMaxLimit     = 50
)

// ListOpenRooms lists rooms whose creator chose Open and the caller isn't in,
// optionally only those reading ?book_id. Rooms reading something come first,
// then bigger rooms, then newer ones: a simple order that favours rooms a
// reader can start on today.
func (h *RoomHandler) ListOpenRooms(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}

	q := r.URL.Query()
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = openRoomsDefaultLimit
	}
	limit = min(limit, openRoomsMaxLimit)
	offset, err := strconv.Atoi(q.Get("offset"))
	if err != nil || offset < 0 {
		offset = 0
	}

	// One row past the page says whether there's another, without a count.
	rows, err := database.DB.Query(`
		SELECT r.id, r.name, COALESCE(r.description, ''), r.created_at,
		       b.book_id, b.title, b.cover_image_url,
		       u.username,
		       (SELECT COUNT(*) FROM room_members m WHERE m.room_id = r.id) AS member_count
		  FROM rooms r
		  JOIN users u ON u.uuid = r.admin_id
		  LEFT JOIN books b ON b.book_id = r.current_book_id
		 WHERE NOT r.is_private
		   AND r.admin_id <> $1
		   AND NOT EXISTS (SELECT 1 FROM room_members m WHERE m.room_id = r.id AND m.user_id = $1)
		   AND NOT EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = $1 AND b.blocked_id = r.admin_id)
		   AND ($2 = '' OR r.current_book_id = $2)
		 ORDER BY (r.current_book_id IS NOT NULL) DESC, member_count DESC, r.created_at DESC, r.id
		 LIMIT $3 OFFSET $4`,
		userID, q.Get("book_id"), limit+1, offset,
	)
	if err != nil {
		log.Printf("ListOpenRooms: %v", err)
		http.Error(w, `{"error": "Failed to get open rooms"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	rooms := []models.OpenRoom{}
	for rows.Next() {
		var room models.OpenRoom
		var bookID, bookTitle sql.NullString
		var coverURL *string
		if err := rows.Scan(
			&room.ID, &room.Name, &room.Description, &room.CreatedAt,
			&bookID, &bookTitle, &coverURL,
			&room.CreatorName, &room.MemberCount,
		); err != nil {
			log.Printf("ListOpenRooms scan: %v", err)
			http.Error(w, `{"error": "Failed to get open rooms"}`, http.StatusInternalServerError)
			return
		}
		if bookID.Valid {
			room.CurrentBook = &models.BookPreview{
				BookID:        bookID.String,
				Title:         bookTitle.String,
				CoverImageURL: coverURL,
			}
		}
		rooms = append(rooms, room)
	}
	if err := rows.Err(); err != nil {
		log.Printf("ListOpenRooms rows: %v", err)
		http.Error(w, `{"error": "Failed to get open rooms"}`, http.StatusInternalServerError)
		return
	}

	hasMore := len(rooms) > limit
	if hasMore {
		rooms = rooms[:limit]
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"rooms": rooms, "has_more": hasMore})
}

// isRoomMember reports whether the user belongs to the room (as creator or member).
// notifyJoin tells a room's creator that userID joined. It pushes before the
// join answers (Cloud Run throttles CPU afterwards); a failure is only
// logged, since the join itself has happened.
func notifyJoin(room models.Room, userID string) {
	if room.AdminID == userID {
		return
	}
	var username string
	if err := database.DB.QueryRow(`SELECT username FROM users WHERE uuid = $1`, userID).Scan(&username); err != nil {
		log.Printf("JoinRoom: not notifying about %s joining %s, username unreadable: %v", userID, room.ID, err)
		return
	}
	if err := notify.Send([]string{room.AdminID}, notify.Notification{
		ActorID:  userID,
		Type:     models.NotificationTypeRoomJoin,
		Title:    room.Name,
		Message:  username + " joined the room",
		RoomID:   room.ID,
		RoomName: room.Name,
	}); err != nil {
		log.Printf("JoinRoom: join notification for %s: %v", room.ID, err)
	}
}

func isRoomMember(roomID, userID string) (bool, error) {
	var exists bool
	err := database.DB.QueryRow(
		`SELECT EXISTS (
			SELECT 1 FROM rooms WHERE id = $1 AND admin_id = $2
			UNION ALL
			SELECT 1 FROM room_members WHERE room_id = $1 AND user_id = $2
		)`,
		roomID, userID,
	).Scan(&exists)
	return exists, err
}

// loadRoomBucket reads the room's reading list. Buckets live in two tables, so
// bucketType says which one to read from.
func loadRoomBucket(bucketID, bucketType string) (*models.RoomBucket, error) {
	bucket := models.RoomBucket{ID: bucketID, Type: bucketType, Books: []models.BookPreview{}}

	var nameQuery, booksQuery string
	if bucketType == "curated" {
		nameQuery = `SELECT title FROM curated_buckets WHERE id = $1`
		booksQuery = `SELECT b.book_id, b.title, b.cover_image_url, b.manuscript_url
			FROM curated_bucket_books cbb
			JOIN books b ON b.book_id = cbb.book_id
			WHERE cbb.bucket_id = $1
			ORDER BY cbb.sort_order`
	} else {
		nameQuery = `SELECT name FROM user_buckets WHERE id = $1`
		booksQuery = `SELECT b.book_id, b.title, b.cover_image_url, b.manuscript_url
			FROM user_bucket_books ubb
			JOIN books b ON b.book_id = ubb.book_id
			WHERE ubb.bucket_id = $1
			ORDER BY ubb.added_at`
	}

	if err := database.DB.QueryRow(nameQuery, bucketID).Scan(&bucket.Name); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil // bucket was deleted out from under the room
		}
		return nil, err
	}

	rows, err := database.DB.Query(booksQuery, bucketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var b models.BookPreview
		if err := rows.Scan(&b.BookID, &b.Title, &b.CoverImageURL, &b.ManuscriptURL); err != nil {
			return nil, err
		}
		bucket.Books = append(bucket.Books, b)
	}
	return &bucket, rows.Err()
}

// loadRoomMembers reads a room's members with each one's progress through the
// room's current book, and the group's average. LEFT JOIN, so a member who
// hasn't opened the book still counts — at 0 — rather than inflating the
// average by dropping out of it. Ordered like GetRoomProgress.
func loadRoomMembers(roomID string, currentBookID sql.NullString, viewerID string) ([]models.RoomMemberDetail, int, error) {
	rows, err := database.DB.Query(
		`SELECT m.user_id, u.username, m.role, m.joined_at,
		        COALESCE(p.current_page, 0), COALESCE(p.total_pages, 0),
		        EXISTS (SELECT 1 FROM user_blocks b WHERE b.blocker_id = $3 AND b.blocked_id = m.user_id)
		   FROM room_members m
		   JOIN users u ON u.uuid = m.user_id
		   LEFT JOIN reading_progress p ON p.user_id = m.user_id AND p.book_id = $2
		  WHERE m.room_id = $1
		  ORDER BY (m.role = 'admin') DESC, m.joined_at`,
		roomID, currentBookID, viewerID,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	members := []models.RoomMemberDetail{}
	total := 0
	for rows.Next() {
		var m models.RoomMemberDetail
		var currentPage, totalPages int
		if err := rows.Scan(&m.UserID, &m.Username, &m.Role, &m.JoinedAt, &currentPage, &totalPages, &m.Blocked); err != nil {
			return nil, 0, err
		}
		if currentBookID.Valid {
			m.ProgressPct = progressPct(currentPage, totalPages)
		}
		total += m.ProgressPct
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	groupPct := 0
	if len(members) > 0 {
		groupPct = int(math.Round(float64(total) / float64(len(members))))
	}
	return members, groupPct, nil
}

// loadRoomDetail reads everything Room Detail shows: the room, what it's
// reading (standalone book, or a current book from a bucket), and its members.
// sql.ErrNoRows means there is no such room. Membership is the caller's check.
// viewerID is who's asking, for the members they've blocked.
func loadRoomDetail(roomID, viewerID string) (*models.RoomDetail, error) {
	var detail models.RoomDetail
	var currentBookID, currentBucketID, currentBucketType sql.NullString
	err := database.DB.QueryRow(
		`SELECT id, name, description, invite_code, is_private, admin_id, created_at, updated_at,
		        current_book_id, current_bucket_id, current_bucket_type
		 FROM rooms WHERE id = $1`,
		roomID,
	).Scan(
		&detail.ID, &detail.Name, &detail.Description, &detail.InviteCode, &detail.IsPrivate,
		&detail.AdminID, &detail.CreatedAt, &detail.UpdatedAt,
		&currentBookID, &currentBucketID, &currentBucketType,
	)
	if err != nil {
		return nil, err
	}

	if currentBookID.Valid {
		var book models.BookPreview
		err := database.DB.QueryRow(
			`SELECT book_id, title, cover_image_url, manuscript_url FROM books WHERE book_id = $1`,
			currentBookID.String,
		).Scan(&book.BookID, &book.Title, &book.CoverImageURL, &book.ManuscriptURL)
		if err == nil {
			detail.CurrentBook = &book
		} else if err != sql.ErrNoRows {
			return nil, fmt.Errorf("current book: %w", err)
		}
	}

	if currentBucketID.Valid && currentBucketType.Valid {
		bucket, err := loadRoomBucket(currentBucketID.String, currentBucketType.String)
		if err != nil {
			return nil, fmt.Errorf("room bucket: %w", err)
		}
		detail.Bucket = bucket
	}

	members, groupPct, err := loadRoomMembers(roomID, currentBookID, viewerID)
	if err != nil {
		return nil, fmt.Errorf("room members: %w", err)
	}
	detail.Members = members
	detail.GroupProgressPct = groupPct
	return &detail, nil
}

// GetRoomDetail — GET /room/{id}
// The whole Room Detail screen in one call: the room, what it's reading
// (standalone book, or a current book from a bucket), and its members.
func (h *RoomHandler) GetRoomDetail(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	roomID := mux.Vars(r)["id"]

	detail, err := loadRoomDetail(roomID, userID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to get room"}`, http.StatusInternalServerError)
		return
	}

	member, err := isRoomMember(roomID, userID)
	if err != nil {
		http.Error(w, `{"error": "Failed to get room"}`, http.StatusInternalServerError)
		return
	}
	if !member {
		http.Error(w, `{"error": "Not a member of this room"}`, http.StatusForbidden)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(detail)
}

// JoinRoom — POST /room/join  {"invite_code": "AB12CD"}
func (h *RoomHandler) JoinRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	if !requireActive(w, userID) {
		return
	}

	var req struct {
		InviteCode string `json:"invite_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	code := strings.ToUpper(strings.TrimSpace(req.InviteCode))
	if code == "" {
		http.Error(w, `{"error": "invite_code is required"}`, http.StatusBadRequest)
		return
	}

	var room models.Room
	err := database.DB.QueryRow(
		`SELECT id, name, description, invite_code, is_private, admin_id, created_at, updated_at
		   FROM rooms WHERE invite_code = $1`,
		code,
	).Scan(&room.ID, &room.Name, &room.Description, &room.InviteCode, &room.IsPrivate,
		&room.AdminID, &room.CreatedAt, &room.UpdatedAt)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "No room found for that code"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to join room"}`, http.StatusInternalServerError)
		return
	}

	joinRoomAs(w, room, userID)
}

// joinRoomAs makes userID a member of room and answers with its Room Detail.
// Joining by code and joining an open room share it, so the creator's
// notification and the response are the same for both.
func joinRoomAs(w http.ResponseWriter, room models.Room, userID string) {
	already, err := isRoomMember(room.ID, userID)
	if err != nil {
		http.Error(w, `{"error": "Failed to join room"}`, http.StatusInternalServerError)
		return
	}
	if already {
		http.Error(w, `{"error": "You're already in this room"}`, http.StatusConflict)
		return
	}

	joined, err := database.DB.Exec(
		`INSERT INTO room_members (room_id, user_id, role, joined_at) VALUES ($1, $2, 'reader', $3)
		 ON CONFLICT (room_id, user_id) DO NOTHING`,
		room.ID, userID, time.Now().UTC(),
	)
	if err != nil {
		http.Error(w, `{"error": "Failed to join room"}`, http.StatusInternalServerError)
		return
	}
	// Two taps on Join can race past the membership check; only the one that
	// actually added the row tells the creator.
	if n, _ := joined.RowsAffected(); n == 1 {
		notifyJoin(room, userID)
	}

	// The whole Room Detail, not just the room row: a reader joining a room
	// that is already reading something takes up its book straight away, and
	// the client can only do that if it's told what the book is.
	// The join itself has already happened, so a failure here mustn't turn
	// into an error: a retry would only be told "already in this room". Fall
	// back to the bare room, which is what this endpoint used to return.
	var payload interface{} = room
	if detail, err := loadRoomDetail(room.ID, userID); err == nil {
		payload = detail
	} else {
		log.Printf("JoinRoom: joined %s but failed to load its detail: %v", room.ID, err)
	}

	recordActivity(userID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(payload)
}

// JoinOpenRoom joins a room without a code, which only an open room allows.
// The preview the reader joined from can be stale: the creator may have made
// the room invite-only or deleted it since, and the app says which.
func (h *RoomHandler) JoinOpenRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	if !requireActive(w, userID) {
		return
	}

	var room models.Room
	err := database.DB.QueryRow(
		`SELECT id, name, description, invite_code, is_private, admin_id, created_at, updated_at
		   FROM rooms WHERE id = $1`,
		mux.Vars(r)["id"],
	).Scan(&room.ID, &room.Name, &room.Description, &room.InviteCode, &room.IsPrivate,
		&room.AdminID, &room.CreatedAt, &room.UpdatedAt)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to join room"}`, http.StatusInternalServerError)
		return
	}
	// A member is told so even if the room has closed since, so the app
	// opens the room rather than saying it's invite-only.
	if room.IsPrivate {
		if member, err := isRoomMember(room.ID, userID); err == nil && member {
			http.Error(w, `{"error": "You're already in this room"}`, http.StatusConflict)
			return
		}
		http.Error(w, `{"error": "This room is invite-only"}`, http.StatusForbidden)
		return
	}

	joinRoomAs(w, room, userID)
}

// UpdateRoom — PATCH /room/{id}
// Body: {"is_private": true|false}
// Only the creator may change who can join. Closing a room keeps everyone
// already in it and its invite code; it just leaves the open-rooms lists.
// Fields left out stay as they are, so name and description can join later.
func (h *RoomHandler) UpdateRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	if !requireActive(w, userID) {
		return
	}
	roomID := mux.Vars(r)["id"]

	var req struct {
		IsPrivate *bool `json:"is_private"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	var adminID string
	err := database.DB.QueryRow(`SELECT admin_id FROM rooms WHERE id = $1`, roomID).Scan(&adminID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to update room"}`, http.StatusInternalServerError)
		return
	}
	if adminID != userID {
		http.Error(w, `{"error": "Only the room creator can change this room"}`, http.StatusForbidden)
		return
	}

	if req.IsPrivate != nil {
		if _, err := database.DB.Exec(
			`UPDATE rooms SET is_private = $1, updated_at = $2 WHERE id = $3`,
			*req.IsPrivate, time.Now().UTC(), roomID,
		); err != nil {
			http.Error(w, `{"error": "Failed to update room"}`, http.StatusInternalServerError)
			return
		}
	}

	h.GetRoomDetail(w, r)
}

// SetRoomReading — PATCH /room/{id}/reading
// Body: {"current_book_id": "...", "bucket_id": "...", "bucket_type": "user"|"curated"}
// Sending a bucket without a book, or neither, clears that side. The room's
// creator decides what the room reads.
func (h *RoomHandler) SetRoomReading(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	if !requireActive(w, userID) {
		return
	}
	roomID := mux.Vars(r)["id"]

	var req struct {
		CurrentBookID *string `json:"current_book_id"`
		BucketID      *string `json:"bucket_id"`
		BucketType    *string `json:"bucket_type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	var adminID string
	err := database.DB.QueryRow(`SELECT admin_id FROM rooms WHERE id = $1`, roomID).Scan(&adminID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to update room"}`, http.StatusInternalServerError)
		return
	}
	if adminID != userID {
		http.Error(w, `{"error": "Only the room creator can change what the room reads"}`, http.StatusForbidden)
		return
	}

	if (req.BucketID == nil) != (req.BucketType == nil) {
		http.Error(w, `{"error": "bucket_id and bucket_type must be sent together"}`, http.StatusBadRequest)
		return
	}
	if req.BucketType != nil && *req.BucketType != "user" && *req.BucketType != "curated" {
		http.Error(w, `{"error": "bucket_type must be 'user' or 'curated'"}`, http.StatusBadRequest)
		return
	}

	// Invariant from the design: with a bucket set, the current book comes
	// from that bucket.
	if req.BucketID != nil && req.CurrentBookID != nil {
		bucket, err := loadRoomBucket(*req.BucketID, *req.BucketType)
		if err != nil {
			http.Error(w, `{"error": "Failed to read bucket"}`, http.StatusInternalServerError)
			return
		}
		if bucket == nil {
			http.Error(w, `{"error": "Bucket not found"}`, http.StatusNotFound)
			return
		}
		inBucket := false
		for _, b := range bucket.Books {
			if b.BookID == *req.CurrentBookID {
				inBucket = true
				break
			}
		}
		if !inBucket {
			http.Error(w, `{"error": "current_book_id must be a book in the bucket"}`, http.StatusBadRequest)
			return
		}
	}

	// The book it had before comes back from the same statement (the FOR
	// UPDATE subquery), so two quick changes each see the one before them and
	// a repeat of the same book can be told apart from a change.
	var previousBook sql.NullString
	var roomName string
	if err := database.DB.QueryRow(
		`UPDATE rooms r
		    SET current_book_id = $1, current_bucket_id = $2, current_bucket_type = $3, updated_at = $4
		   FROM (SELECT id, current_book_id FROM rooms WHERE id = $5 FOR UPDATE) previous
		  WHERE r.id = previous.id
		  RETURNING previous.current_book_id, r.name`,
		req.CurrentBookID, req.BucketID, req.BucketType, time.Now().UTC(), roomID,
	).Scan(&previousBook, &roomName); err != nil {
		http.Error(w, `{"error": "Failed to update what the room is reading"}`, http.StatusInternalServerError)
		return
	}
	if req.CurrentBookID != nil && *req.CurrentBookID != previousBook.String {
		notifyRoomBook(roomID, roomName, adminID, *req.CurrentBookID)
	}

	h.GetRoomDetail(w, r)
}

// notifyRoomBook tells every member but the creator what the room is reading
// now. Clearing the book, or picking the one it already had, doesn't come
// here. Pushes before the request answers; failures are only logged.
func notifyRoomBook(roomID, roomName, creatorID, bookID string) {
	var title string
	if err := database.DB.QueryRow(`SELECT title FROM books WHERE book_id = $1`, bookID).Scan(&title); err != nil {
		log.Printf("SetRoomReading: not notifying %s, book %s unreadable: %v", roomID, bookID, err)
		return
	}
	rows, err := database.DB.Query(
		`SELECT user_id FROM room_members WHERE room_id = $1 AND user_id <> $2`, roomID, creatorID)
	if err != nil {
		log.Printf("SetRoomReading: not notifying %s, members unreadable: %v", roomID, err)
		return
	}
	var members []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			members = append(members, id)
		}
	}
	rows.Close()

	if err := notify.Send(members, notify.Notification{
		Type:     models.NotificationTypeRoomBook,
		Title:    roomName,
		Message:  "Now reading " + title,
		BookID:   bookID,
		RoomID:   roomID,
		RoomName: roomName,
	}); err != nil {
		log.Printf("SetRoomReading: book notification for %s: %v", roomID, err)
	}
}

// DeleteRoom — DELETE /room/{id}
// Only the creator can delete a room. room_members rows cascade with it.
func (h *RoomHandler) DeleteRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	roomID := mux.Vars(r)["id"]

	var adminID string
	err := database.DB.QueryRow(`SELECT admin_id FROM rooms WHERE id = $1`, roomID).Scan(&adminID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to delete room"}`, http.StatusInternalServerError)
		return
	}
	if adminID != userID {
		http.Error(w, `{"error": "Only the room creator can delete this room"}`, http.StatusForbidden)
		return
	}

	if _, err := database.DB.Exec(`DELETE FROM rooms WHERE id = $1`, roomID); err != nil {
		http.Error(w, `{"error": "Failed to delete room"}`, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// LeaveRoom — DELETE /room/{id}/members/me
// Anyone but the creator can walk away; the creator deletes the room instead.
func (h *RoomHandler) LeaveRoom(w http.ResponseWriter, r *http.Request) {
	userID, ok := utils.ExtractUserID(w, r, h.Config.JWTSecret)
	if !ok {
		return
	}
	roomID := mux.Vars(r)["id"]

	var adminID string
	err := database.DB.QueryRow(`SELECT admin_id FROM rooms WHERE id = $1`, roomID).Scan(&adminID)
	if err == sql.ErrNoRows {
		http.Error(w, `{"error": "Room not found"}`, http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, `{"error": "Failed to leave room"}`, http.StatusInternalServerError)
		return
	}
	if adminID == userID {
		http.Error(w, `{"error": "The room creator can't leave — delete the room instead"}`, http.StatusForbidden)
		return
	}

	res, err := database.DB.Exec(
		`DELETE FROM room_members WHERE room_id = $1 AND user_id = $2`, roomID, userID,
	)
	if err != nil {
		http.Error(w, `{"error": "Failed to leave room"}`, http.StatusInternalServerError)
		return
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		http.Error(w, `{"error": "You're not in this room"}`, http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
