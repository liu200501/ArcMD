package prefs

import (
	"slices"
	"testing"
)

// The preview is on by default, keeps the card's default size, and its default
// whitelist covers the listed hosts and their subdomains only.
func TestLinkPreviewDefaultsAndWhitelist(t *testing.T) {
	p := &Prefs{}
	if !p.LinkPreviewEnabled() {
		t.Fatal("the hover preview should be on by default")
	}
	if got := p.EffectiveLinkPreviewWidth(); got != DefaultLinkPreviewWidth {
		t.Fatalf("default width = %v, want %v", got, DefaultLinkPreviewWidth)
	}
	if got := p.EffectiveLinkPreviewHeight(); got != DefaultLinkPreviewHeight {
		t.Fatalf("default height = %v, want %v", got, DefaultLinkPreviewHeight)
	}
	domains := p.EffectiveLinkPreviewDomains()
	if !slices.Equal(domains, DefaultLinkPreviewDomains) {
		t.Fatalf("default domains = %v, want %v", domains, DefaultLinkPreviewDomains)
	}
	for _, host := range []string{"github.com", "raw.githubusercontent.com", "img.shields.io", "upload.wikimedia.org"} {
		if !LinkPreviewAllows(host, domains) {
			t.Fatalf("%q should be allowed", host)
		}
	}
	// A leading dot matches subdomains only, so a look-alike host is refused.
	for _, host := range []string{"example.com", "evilgithubusercontent.com", "github.com.evil.example"} {
		if LinkPreviewAllows(host, domains) {
			t.Fatalf("%q should be refused", host)
		}
	}
	p.NoLinkPreview = true
	if p.LinkPreviewEnabled() {
		t.Fatal("NoLinkPreview should turn the preview off")
	}
}

// The stored whitelist is normalized: lower case, no scheme, path or port, no
// duplicates; an explicitly emptied list keeps the network side closed.
func TestLinkPreviewDomainNormalization(t *testing.T) {
	p := &Prefs{LinkPreviewDomains: []string{
		" HTTPS://GitHub.com/some/path ",
		".Example.COM:443",
		"",
		"github.com",
	}}
	p.normalize()
	want := []string{"github.com", ".example.com"}
	if !slices.Equal(p.LinkPreviewDomains, want) {
		t.Fatalf("domains = %v, want %v", p.LinkPreviewDomains, want)
	}
	// An emptied list is not nil: it means "fetch nothing", not "use defaults".
	empty := &Prefs{LinkPreviewDomains: []string{}}
	empty.normalize()
	if empty.LinkPreviewDomains == nil {
		t.Fatal("an emptied list became nil, which would restore the defaults")
	}
	if got := empty.EffectiveLinkPreviewDomains(); len(got) != 0 || got == nil {
		t.Fatalf("effective domains = %v, want an empty list", got)
	}
	if LinkPreviewAllows("github.com", empty.EffectiveLinkPreviewDomains()) {
		t.Fatal("nothing should be allowed once the list is emptied")
	}
}

// The card's size is clamped to its range, and the default is stored as unset.
func TestLinkPreviewSizeBounds(t *testing.T) {
	if got := NormalizeLinkPreviewWidth(0); got != DefaultLinkPreviewWidth {
		t.Fatalf("width 0 = %v, want default", got)
	}
	if got := NormalizeLinkPreviewWidth(10); got != MinLinkPreviewWidth {
		t.Fatalf("small width = %v, want %v", got, MinLinkPreviewWidth)
	}
	if got := NormalizeLinkPreviewWidth(9999); got != MaxLinkPreviewWidth {
		t.Fatalf("large width = %v, want %v", got, MaxLinkPreviewWidth)
	}
	if got := NormalizeLinkPreviewHeight(10); got != MinLinkPreviewHeight {
		t.Fatalf("small height = %v, want %v", got, MinLinkPreviewHeight)
	}
	if got := NormalizeLinkPreviewHeight(9999); got != MaxLinkPreviewHeight {
		t.Fatalf("large height = %v, want %v", got, MaxLinkPreviewHeight)
	}
	p := &Prefs{LinkPreviewWidth: DefaultLinkPreviewWidth, LinkPreviewHeight: DefaultLinkPreviewHeight}
	p.normalize()
	if p.LinkPreviewWidth != 0 || p.LinkPreviewHeight != 0 {
		t.Fatalf("defaults stored instead of unset: %+v", p)
	}
}
