// Command rekey-comments brings stored comments up to date with the rule in
// internal/anchor that decides which ones share a thread. Run it after
// deploying a change to that rule: until then, a new comment on a passage
// starts a second thread beside the old one.
//
//	go run ./cmd/rekey-comments          # lists what would change
//	go run ./cmd/rekey-comments -apply   # saves it
//
// It uses the database in .env.local; PG_HOST and friends set in the
// environment win, to run it against another database.
package main

import (
	"flag"
	"log"

	"github.com/Mavzz/readpanda/api-go/internal/anchor"
	"github.com/Mavzz/readpanda/api-go/internal/config"
	"github.com/Mavzz/readpanda/api-go/internal/database"
)

func main() {
	log.SetFlags(0)
	apply := flag.Bool("apply", false, "save the new keys")
	flag.Parse()

	if err := database.Connect(config.Load()); err != nil {
		log.Fatal(err)
	}
	defer database.Close()

	plan, err := anchor.Rekey(database.DB, *apply)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d comments, %d with an out-of-date key", plan.Comments, plan.Changed)
	log.Printf("%d threads made by joining others", len(plan.Merges))
	for _, m := range plan.Merges {
		log.Printf("  room %s, book %s, page %d", m.RoomID, m.BookID, m.Page+1)
		for _, text := range m.Texts {
			log.Printf("    %q", text)
		}
	}
	switch {
	case plan.Changed == 0:
		log.Print("Nothing to do.")
	case *apply:
		log.Print("Saved.")
	default:
		log.Print("Nothing was saved. Run again with -apply to save it.")
	}
}
