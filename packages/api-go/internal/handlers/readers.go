package handlers

// A book's readers are everyone with a reading position in it, except its
// uploader, reading their own book, and the Deleted reader (portal-analytics
// R4.4, R8.1).

// isReader is that rule for a reading_progress row p of a books row b.
const isReader = `p.user_id IS DISTINCT FROM b.user_id AND p.user_id <> '` + deletedReaderUUID + `'`

// bookReaders is a subquery of each book's reader count. Join it on book_id
// and read n.
const bookReaders = `(SELECT p.book_id, count(*) AS n
	   FROM reading_progress p
	   JOIN books b ON b.book_id = p.book_id
	  WHERE ` + isReader + `
	  GROUP BY p.book_id)`

// minReaders is how many readers a book needs before its breakdowns show,
// so one reader can't be picked out (R5.5).
const minReaders = 5

// isFinished is a reading_progress row p that reached the last page.
// furthest_page is 0-based.
const isFinished = `p.total_pages > 0 AND p.furthest_page >= p.total_pages - 1`
