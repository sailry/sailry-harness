package live

import "testing"

// An application link whose authority reads as a bad host:port still names
// its scheme; paths and drives are left to the file opener.
func TestParseChatLinkURLKeepsApplicationSchemes(t *testing.T) {
	for link, scheme := range map[string]string{
		"sample-contact://role:2f1c6b1e-7d1a-4a43-9c55-1f9f0b7f3a21": "sample-contact",
		"sample-work://11":      "sample-work",
		"https://example.com/a": "https",
		"src/main.go:12":        "",
		"C:/work/main.go":       "c",
	} {
		parsed, err := parseChatLinkURL(link)
		if err != nil {
			t.Fatalf("parseChatLinkURL(%q): %v", link, err)
		}
		if parsed.Scheme != scheme {
			t.Fatalf("parseChatLinkURL(%q).Scheme = %q, want %q", link, parsed.Scheme, scheme)
		}
	}
	if _, err := parseChatLinkURL("bad scheme://x:y"); err == nil {
		t.Fatal("a link with spaces is not an application link")
	}
}
