package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// maxWebResponse caps what a search or scrape answer may carry; anything larger is an error from the service.
const maxWebResponse = 8 << 20

var defaultDuckDuckGoURL = "https://html.duckduckgo.com/html/"

var (
	ddgLinkRe    = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*\bresult__a\b[^"]*"[^>]*href="([^"]*)"[^>]*>(.*?)</a>`)
	ddgSnippetRe = regexp.MustCompile(`(?is)<(?:a|div)[^>]*class="[^"]*\bresult__snippet\b[^"]*"[^>]*>(.*?)</(?:a|div)>`)
	htmlTagRe    = regexp.MustCompile(`<[^>]*>`)
)

type webSearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

func formatWebResults(results []webSearchResult, limit int) string {
	if limit <= 0 {
		limit = 5
	}
	if len(results) > limit {
		results = results[:limit]
	}
	var b strings.Builder
	for i, r := range results {
		fmt.Fprintf(&b, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, strings.TrimSpace(r.Content))
	}
	if b.Len() == 0 {
		return "(no results)"
	}
	return b.String()
}

func runWebSearch(ctx context.Context, baseURL, query string, limit int) (string, error) {
	if baseURL == "" {
		return runDuckDuckGoSearch(ctx, defaultDuckDuckGoURL, query, limit)
	}
	if limit <= 0 {
		limit = 5
	}
	endpoint := fmt.Sprintf("%s/search?format=json&q=%s", strings.TrimRight(baseURL, "/"), url.QueryEscape(query))
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("searxng status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Results []webSearchResult `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxWebResponse)).Decode(&parsed); err != nil {
		return "", err
	}
	return formatWebResults(parsed.Results, limit), nil
}

func runDuckDuckGoSearch(ctx context.Context, baseURL, query string, limit int) (string, error) {
	if limit <= 0 {
		limit = 5
	}
	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	endpoint := baseURL + sep + "q=" + url.QueryEscape(query)
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 400 {
		return "", fmt.Errorf("duckduckgo status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebResponse))
	if err != nil {
		return "", err
	}
	return formatWebResults(parseDuckDuckGoHTML(string(body)), limit), nil
}

func parseDuckDuckGoHTML(page string) []webSearchResult {
	var results []webSearchResult
	// Split on each result container so snippets stay paired with their link and ads can be skipped.
	chunks := strings.Split(page, `class="result `)
	for _, chunk := range chunks[1:] {
		if end := strings.IndexByte(chunk, '"'); end >= 0 {
			if strings.Contains(chunk[:end], "result--ad") {
				continue
			}
		}
		linkMatch := ddgLinkRe.FindStringSubmatch(chunk)
		if linkMatch == nil {
			continue
		}
		href := unwrapDuckDuckGoURL(html.UnescapeString(linkMatch[1]))
		if href == "" || strings.Contains(href, "duckduckgo.com/y.js") {
			continue
		}
		title := cleanHTMLText(linkMatch[2])
		var snippet string
		if snippetMatch := ddgSnippetRe.FindStringSubmatch(chunk); snippetMatch != nil {
			snippet = cleanHTMLText(snippetMatch[1])
		}
		results = append(results, webSearchResult{
			Title:   title,
			URL:     href,
			Content: snippet,
		})
	}
	return results
}

func unwrapDuckDuckGoURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if strings.HasSuffix(u.Host, "duckduckgo.com") && u.Path == "/l/" {
		if target := u.Query().Get("uddg"); target != "" {
			return target
		}
	}
	return raw
}

func cleanHTMLText(s string) string {
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func runWebRead(ctx context.Context, baseURL, apiKey, targetURL string) (string, error) {
	if baseURL == "" {
		return runDirectWebRead(ctx, targetURL)
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/v2/scrape"
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	payload, _ := json.Marshal(map[string]any{
		"url":     targetURL,
		"formats": []string{"markdown"},
	})
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("firecrawl status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Data struct {
			Markdown string `json:"markdown"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxWebResponse)).Decode(&parsed); err != nil {
		return "", err
	}
	return parsed.Data.Markdown, nil
}

const directWebUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

var directWebClient = newSafeWebClient()

var (
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlDropRe    = regexp.MustCompile(`(?is)<(script|style|noscript|svg)\b[^>]*>.*?</(?:script|style|noscript|svg)>`)
	htmlHeadingRe = regexp.MustCompile(`(?is)<h([1-6])\b[^>]*>`)
	htmlListRe    = regexp.MustCompile(`(?is)<li\b[^>]*>`)
	htmlBreakRe   = regexp.MustCompile(`(?is)<(?:br|hr)\b[^>]*>|<(?:p|div|tr|blockquote|pre|section|article|header|footer|nav|main|li|h[1-6])\b[^>]*>|</(?:p|div|tr|blockquote|pre|section|article|header|footer|nav|main|li|h[1-6])>`)
)

func isDisallowedWebIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] == 100 && b[1] >= 64 && b[1] <= 127 {
			return true // CGNAT / Tailscale
		}
	}
	return false
}

func newSafeWebClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no addresses for %s", host)
			}
			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok || isDisallowedWebIP(parsed) {
					return nil, fmt.Errorf("refusing to fetch non-public address %s", ipAddr.IP.String())
				}
			}
			var lastErr error
			for _, ipAddr := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("unsupported redirect scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}

func runDirectWebRead(ctx context.Context, targetURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("url must be a valid http or https URL")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", directWebUserAgent)
	req.Header.Set("Accept", "text/html,text/plain,application/xhtml+xml,*/*;q=0.8")

	resp, err := directWebClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("fetch status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebResponse))
	if err != nil {
		return "", err
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	text := string(body)
	if strings.Contains(ct, "html") || (ct == "" && strings.HasPrefix(strings.TrimSpace(text), "<")) {
		return htmlToText(text), nil
	}
	return text, nil
}

func htmlToText(page string) string {
	s := htmlCommentRe.ReplaceAllString(page, "")
	s = htmlDropRe.ReplaceAllString(s, "")
	s = htmlHeadingRe.ReplaceAllStringFunc(s, func(tag string) string {
		m := htmlHeadingRe.FindStringSubmatch(tag)
		if m == nil {
			return "\n"
		}
		level := int(m[1][0] - '0')
		return "\n\n" + strings.Repeat("#", level) + " "
	})
	s = htmlListRe.ReplaceAllString(s, "\n- ")
	s = htmlBreakRe.ReplaceAllString(s, "\n")
	s = htmlTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)

	var out []string
	blank := 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			blank++
			if blank <= 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		blank = 0
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
