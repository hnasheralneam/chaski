package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestParseDuckDuckGoHTML(t *testing.T) {
	page := `
<html><body>
<div class="result result--ad result--ad--small">
  <a class="result__a" href="https://duckduckgo.com/y.js?ad_domain=example.com">Sponsored Result</a>
  <a class="result__snippet" href="https://duckduckgo.com/y.js?ad_domain=example.com">Buy something</a>
</div>
<div class="result results_links results_links_deep web-result">
  <div class="links_main links_deep result__body">
    <h2 class="result__title">
      <a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2F&amp;rut=abc">The <b>Go</b> Programming Language &amp; Docs</a>
    </h2>
    <a class="result__snippet" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2F">Official   <b>documentation</b> &amp; tutorials.</a>
  </div>
</div>
<div class="result results_links results_links_deep web-result">
  <div class="links_main links_deep result__body">
    <h2 class="result__title">
      <a rel="nofollow" class="result__a" href="https://example.org/guide">Example Guide</a>
    </h2>
    <div class="result__snippet">Plain snippet text</div>
  </div>
</div>
<div class="result results_links results_links_deep web-result">
  <div class="links_main links_deep result__body">
    <h2 class="result__title">
      <a rel="nofollow" class="result__a" href="https://duckduckgo.com/y.js?u3=foo">Hidden Ad</a>
    </h2>
    <div class="result__snippet">Should be skipped</div>
  </div>
</div>
</body></html>`

	got := parseDuckDuckGoHTML(page)
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(got), got)
	}
	if got[0].Title != "The Go Programming Language & Docs" {
		t.Errorf("result[0].Title = %q", got[0].Title)
	}
	if got[0].URL != "https://go.dev/doc/" {
		t.Errorf("result[0].URL = %q", got[0].URL)
	}
	if got[0].Content != "Official documentation & tutorials." {
		t.Errorf("result[0].Content = %q", got[0].Content)
	}
	if got[1].Title != "Example Guide" || got[1].URL != "https://example.org/guide" || got[1].Content != "Plain snippet text" {
		t.Errorf("result[1] = %+v", got[1])
	}
}

func TestRunWebSearchFallsBackToDuckDuckGo(t *testing.T) {
	var gotQuery, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`
<div class="result results_links web-result">
  <a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2F1">First</a>
  <a class="result__snippet">Snippet one</a>
</div>
<div class="result results_links web-result">
  <a class="result__a" href="https://example.com/2">Second</a>
  <a class="result__snippet">Snippet two</a>
</div>`))
	}))
	defer srv.Close()

	prev := defaultDuckDuckGoURL
	defaultDuckDuckGoURL = srv.URL
	t.Cleanup(func() { defaultDuckDuckGoURL = prev })

	out, err := runWebSearch(context.Background(), "", "golang test", 1)
	if err != nil {
		t.Fatalf("runWebSearch fallback failed: %v", err)
	}
	if gotQuery != "golang test" {
		t.Errorf("query = %q, want %q", gotQuery, "golang test")
	}
	if gotUA == "" {
		t.Error("expected User-Agent header")
	}
	if !strings.Contains(out, "1. First\n   https://example.com/1\n   Snippet one\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if strings.Contains(out, "Second") {
		t.Errorf("expected limit=1 to truncate results:\n%s", out)
	}
}

func TestRunWebSearchUsesSearXNGWhenConfigured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("format") != "json" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]string{
				{"title": "SearXNG Hit", "url": "https://searx.example", "content": "From SearXNG"},
			},
		})
	}))
	defer srv.Close()

	out, err := runWebSearch(context.Background(), srv.URL, "query", 5)
	if err != nil {
		t.Fatalf("runWebSearch searxng failed: %v", err)
	}
	if !strings.Contains(out, "1. SearXNG Hit\n   https://searx.example\n   From SearXNG\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestRunDuckDuckGoSearchErrors(t *testing.T) {
	for _, code := range []int{http.StatusAccepted, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
		}))
		_, err := runDuckDuckGoSearch(context.Background(), srv.URL, "test", 5)
		srv.Close()
		if err == nil {
			t.Errorf("status %d: expected error, got nil", code)
		}
	}
}

func TestRunDuckDuckGoSearchNoResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><body><div class="no-results">No results</div></body></html>`))
	}))
	defer srv.Close()

	out, err := runDuckDuckGoSearch(context.Background(), srv.URL, "nothing", 5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out != "(no results)" {
		t.Errorf("got %q, want (no results)", out)
	}
}

func TestHTMLToText(t *testing.T) {
	page := `<html><head><style>body{color:red}</style><script>alert(1)</script></head>
<body>
  <!-- ignore me -->
  <h1>Main Title</h1>
  <p>Hello <b>world</b> &amp; friends.</p>
  <ul>
    <li>First item</li>
    <li>Second item</li>
  </ul>
  <noscript>Enable JS</noscript>
  <svg><path d="M0 0"/></svg>
</body></html>`

	got := htmlToText(page)
	for _, want := range []string{"# Main Title", "Hello world & friends.", "- First item", "- Second item"} {
		if !strings.Contains(got, want) {
			t.Errorf("htmlToText missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"color:red", "alert(1)", "ignore me", "Enable JS", "path"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("htmlToText kept %q in:\n%s", unwanted, got)
		}
	}
}

func TestRunWebReadFallsBackToDirectFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<h1>Hello</h1><p>Direct fetch works.</p>`))
		case "/raw":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("plain text body"))
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	prev := directWebClient
	directWebClient = srv.Client()
	t.Cleanup(func() { directWebClient = prev })

	got, err := runWebRead(context.Background(), "", "", srv.URL+"/page")
	if err != nil {
		t.Fatalf("direct HTML fetch failed: %v", err)
	}
	if got != "# Hello\n\nDirect fetch works." {
		t.Errorf("got %q", got)
	}

	got, err = runWebRead(context.Background(), "", "", srv.URL+"/raw")
	if err != nil {
		t.Fatalf("direct plain fetch failed: %v", err)
	}
	if got != "plain text body" {
		t.Errorf("got %q", got)
	}

	if _, err := runWebRead(context.Background(), "", "", srv.URL+"/missing"); err == nil {
		t.Error("expected error on 404")
	}
	if _, err := runWebRead(context.Background(), "", "", "file:///etc/passwd"); err == nil {
		t.Error("expected error on non-http scheme")
	}
}

func TestRunWebReadUsesFirecrawlWhenConfigured(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/scrape" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]string{"markdown": "# From Firecrawl"},
		})
	}))
	defer srv.Close()

	got, err := runWebRead(context.Background(), srv.URL, "secret", "https://example.com")
	if err != nil {
		t.Fatalf("firecrawl read failed: %v", err)
	}
	if got != "# From Firecrawl" {
		t.Errorf("got %q", got)
	}
}

func TestIsDisallowedWebIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"224.0.0.1",
		"fe80::1",
		"::ffff:127.0.0.1",
	}
	for _, s := range blocked {
		if !isDisallowedWebIP(netip.MustParseAddr(s)) {
			t.Errorf("expected %s to be blocked", s)
		}
	}
	allowed := []string{"93.184.216.34", "1.1.1.1", "2606:2800:220:1:248:1893:25c8:1946"}
	for _, s := range allowed {
		if isDisallowedWebIP(netip.MustParseAddr(s)) {
			t.Errorf("expected %s to be allowed", s)
		}
	}
}

func TestSafeWebClientBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()

	if _, err := newSafeWebClient().Get(srv.URL); err == nil {
		t.Fatal("expected safe client to block loopback test server")
	}
}
