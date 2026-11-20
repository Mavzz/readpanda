package handlers

import (
	"net/http"
	"time"

	"github.com/Mavzz/readpanda/api-go/internal/database"
)

// The weekly ranges the moderation stats and the analytics share: 4, 12 or
// 52 Monday-start weeks, the last being this unfinished one (portal-
// moderation R7.7, portal-analytics R7). Weeks are cut in the database
// session's zone, the one now() writes timestamps in: UTC in production.

// parseWeeks reads ?weeks=, 12 by default. Anything else is a 400.
func parseWeeks(w http.ResponseWriter, r *http.Request) (int, bool) {
	switch r.URL.Query().Get("weeks") {
	case "", "12":
		return 12, true
	case "4":
		return 4, true
	case "52":
		return 52, true
	}
	adminError(w, http.StatusBadRequest, "Choose 4, 12 or 52 weeks")
	return 0, false
}

// rangeStart is the Monday the range begins on.
func rangeStart(weeks int) (time.Time, error) {
	var start time.Time
	err := database.DB.QueryRow(
		`SELECT date_trunc('week', localtimestamp) - ($1 - 1) * interval '1 week'`, weeks,
	).Scan(&start)
	return start, err
}

// weekSeries lists every week's start from $1 (rangeStart), $2 (weeks) of
// them, as ws, empty weeks included. Use it as a FROM item.
const weekSeries = `generate_series($1::timestamp, $1::timestamp + ($2 - 1) * interval '1 week', interval '1 week') AS ws`
