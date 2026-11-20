package handlers

import (
	"log"

	"github.com/Mavzz/readpanda/api-go/internal/database"
)

// recordActivity notes that a reader read or posted today: saved progress,
// commented, highlighted or joined a room (portal-analytics R1.1). Once a
// day per reader. Only the account and the day are kept (R1.4).
//
// It runs after the action has succeeded and never fails it: a missed day
// only makes a chart slightly low, while a failed post would lose what the
// reader did (R1.2). The day is the database session's, as the moderation
// stats' weeks are (R1.3).
func recordActivity(userID string) {
	if _, err := database.DB.Exec(
		`INSERT INTO reader_activity (user_id, day) VALUES ($1, localtimestamp::date) ON CONFLICT DO NOTHING`,
		userID,
	); err != nil {
		log.Printf("activity: recording %s: %v", userID, err)
	}
}
