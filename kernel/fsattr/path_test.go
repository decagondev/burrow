package fsattr

import "testing"

// TestValidPath: io/fs's rules without its UTF-8 one (BUG-0046).
func TestValidPath(t *testing.T) {
	for name, want := range map[string]bool{
		".": true, "a": true, "a/b": true, "tmp/\xff": true, "x\xfey/z": true,
		"": false, "/a": false, "a/": false, "a//b": false, "a/./b": false, "a/../b": false, "..": false, "a\x00b": false,
	} {
		if got := ValidPath(name); got != want {
			t.Errorf("ValidPath(%q) = %v, want %v", name, got, want)
		}
	}
}
