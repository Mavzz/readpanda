// Package anchor decides which comments are about the same passage.
package anchor

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode"
)

// Key groups everything written about the same passage into one thread and one
// gutter dot. The text is compared without case, spaces or hyphens, because
// iPhone and Android read a PDF's differently: iPhone puts a line break inside
// him.” where the font sets the two characters close together, and Android
// hides a hyphen at the end of a line, and in some italics drops an f beside
// another (“Chif res” for “Chiffres”), so a run of f's counts as one. A
// page-level comment keys on the page alone. The measurements are in the
// mobile repo's specs/android-reader/spike.md.
//
// Always computed here. A client-supplied key would let one device drop its
// comment into somebody else's thread.
//
// Changing the rule changes the key of comments already stored: run
// cmd/rekey-comments after deploying it.
func Key(page int, text string) string {
	var last rune
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || isHyphen(r) || (r == 'f' && last == 'f') {
			return -1
		}
		last = r
		return r
	}, strings.ToLower(text))
	if normalized == "" {
		// A passage that is only a hyphen is still a passage. Dropping it
		// would put the comment in the page's own thread.
		normalized = strings.Join(strings.Fields(text), " ")
	}
	if normalized == "" {
		return "page:" + strconv.Itoa(page)
	}
	sum := sha256.Sum256([]byte(strconv.Itoa(page) + ":" + normalized))
	return hex.EncodeToString(sum[:])[:32]
}

// isHyphen covers every way the two readers write one. En and em dashes are
// punctuation the author chose, so they count.
func isHyphen(r rune) bool {
	switch r {
	case '-',
		'\u00ad', // soft hyphen
		'\u2010', // hyphen
		'\u2011', // non-breaking hyphen
		'\ufffe': // PDFium's mark for a hyphen at a line end
		return true
	}
	return false
}
