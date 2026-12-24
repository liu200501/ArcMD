package plugin

import (
	"net/http"
	"testing"
)

func TestClientThroughProxy(t *testing.T) {
	base := &http.Client{}
	h := &WASMHost{}

	direct, err := h.clientThroughProxy(base, HostRequest{})
	if err != nil || direct.Transport != nil {
		t.Fatalf("direct client changed: %+v, %v", direct, err)
	}

	proxied, err := h.clientThroughProxy(base, HostRequest{
		ProxyURL:      "http://127.0.0.1:7890",
		ProxyUsername: "u",
		ProxyPassword: "p",
	})
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := proxied.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T; want *http.Transport", proxied.Transport)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	proxyURL, err := tr.Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	if proxyURL.Host != "127.0.0.1:7890" || proxyURL.Scheme != "http" {
		t.Fatalf("proxy URL = %v", proxyURL)
	}
	if user := proxyURL.User.Username(); user != "u" {
		t.Fatalf("proxy user = %q", user)
	}
	if pass, _ := proxyURL.User.Password(); pass != "p" {
		t.Fatal("proxy password not applied")
	}

	// A second call with the same proxy config reuses the same transport, so
	// keep-alive connections survive between requests.
	again, err := h.clientThroughProxy(base, HostRequest{
		ProxyURL:      "http://127.0.0.1:7890",
		ProxyUsername: "u",
		ProxyPassword: "p",
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.Transport != proxied.Transport {
		t.Fatal("proxied transport was not reused for identical config")
	}

	if _, err := h.clientThroughProxy(base, HostRequest{ProxyURL: "ftp://proxy"}); err == nil {
		t.Fatal("unsupported proxy scheme accepted")
	}
	if _, err := h.clientThroughProxy(base, HostRequest{ProxyURL: "not a url"}); err == nil {
		t.Fatal("invalid proxy URL accepted")
	}
}
