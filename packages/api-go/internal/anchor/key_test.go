package anchor

import "testing"

func TestKey(t *testing.T) {
	a := Key(12, "It was the best of times")
	if len(a) != 32 {
		t.Fatalf("key %q has length %d, want 32", a, len(a))
	}

	// Two selections of the same sentence rarely agree on case or spacing.
	if b := Key(12, "  it was   the BEST\nof times "); b != a {
		t.Errorf("normalised selections should share a key: %q vs %q", a, b)
	}
	if b := Key(13, "It was the best of times"); b == a {
		t.Error("the same text on a different page is a different thread")
	}
	if b := Key(12, "It was the worst of times"); b == a {
		t.Error("different text must not collide")
	}

	for _, text := range []string{"", "   "} {
		if got := Key(7, text); got != "page:7" {
			t.Errorf("Key(7, %q) = %q, want page:7", text, got)
		}
	}
}

// What each reader really sends for the same words, from the comparison in
// the mobile repo's specs/android-reader/spike.md.
func TestKeyMatchesAcrossReaders(t *testing.T) {
	cases := []struct{ name, iphone, android string }{
		{"hyphen at a line end", "the flickering fire-\nlight. In a", "the flickering fire\ufffelight. In a"},
		{"cleaned hyphen at a line end", "the flickering fire-\nlight. In a", "the flickering fire-\nlight. In a"},
		{"break before a closing quote", "you\nwould see him.\n”\n“Is it?", "you\r\nwould see him.”\r\n“Is it?"},
		{"break inside a word", "The first thing I’\nve got to do,\n” said", "The first thing I’ve got to do,” said"},
		{"dropped f", "Traité des Chiffres,\nFalconer's", "Traité des Chif res,\nFalconer's"},
		{"dropped f at a word end", "thaff face", "thaf face"},
		{"break before a dash", "called “receipts”\n—as she", "called “receipts”—as she"},
	}
	for _, c := range cases {
		if Key(3, c.iphone) != Key(3, c.android) {
			t.Errorf("%s: iPhone and Android get different threads", c.name)
		}
	}
}

func TestKeyHyphensAndDashes(t *testing.T) {
	// A passage that is only a hyphen stays out of the page's own thread.
	if got := Key(7, " - "); got == "page:7" {
		t.Error("a hyphen on its own took the page's key")
	}
	if Key(7, "wait—what") == Key(7, "wait what") {
		t.Error("an em dash is part of the text")
	}
}
