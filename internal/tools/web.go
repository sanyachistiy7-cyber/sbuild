package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type WebSearch struct {
	Provider string
	Client   *http.Client
	DDGURL   string
	BraveURL string
}

func (t *WebSearch) Name() string   { return "web_search" }
func (t *WebSearch) ReadOnly() bool { return true }
func (t *WebSearch) Description() string {
	return "Search the web. Returns titles, URLs, and snippets. Use web_fetch to read a page."
}
func (t *WebSearch) Schema() map[string]any {
	return objectSchema(map[string]any{
		"query": map[string]any{"type": "string"},
	}, []string{"query"})
}

func (t *WebSearch) Exec(ctx context.Context, args json.RawMessage) Result {
	q, err := strArg(args, "query")
	if err != nil {
		return Result{Error: err}
	}
	client := t.client()
	switch strings.ToLower(t.Provider) {
	case "off", "none":
		return Result{Error: fmt.Errorf("web_search is disabled")}
	case "brave":
		return t.brave(ctx, client, q)
	default:
		return t.duckduckgo(ctx, client, q)
	}
}

func (t *WebSearch) client() *http.Client {
	if t.Client != nil {
		return t.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (t *WebSearch) duckduckgo(ctx context.Context, client *http.Client, q string) Result {
	base := t.DDGURL
	if base == "" {
		base = "https://html.duckduckgo.com/html/"
	}
	u, _ := url.Parse(base)
	qs := u.Query()
	qs.Set("q", q)
	u.RawQuery = qs.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{Error: err}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 SBuild/0.2")
	resp, err := client.Do(req)
	if err != nil {
		return Result{Error: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{Error: err}
	}
	results := parseDDG(string(body))
	if len(results) == 0 {
		return Result{Content: "no results"}
	}
	var b strings.Builder
	for i, r := range results {
		if i >= 8 {
			break
		}
		fmt.Fprintf(&b, "%d. %s\n   %s\n   %s\n", i+1, r.title, r.href, r.snippet)
	}
	return Result{Content: b.String()}
}

func (t *WebSearch) brave(ctx context.Context, client *http.Client, q string) Result {
	key := os.Getenv("BRAVE_API_KEY")
	if key == "" {
		return Result{Error: fmt.Errorf("BRAVE_API_KEY is not set")}
	}
	base := t.BraveURL
	if base == "" {
		base = "https://api.search.brave.com/res/v1/web/search"
	}
	u, _ := url.Parse(base)
	qs := u.Query()
	qs.Set("q", q)
	u.RawQuery = qs.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{Error: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", key)
	resp, err := client.Do(req)
	if err != nil {
		return Result{Error: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{Error: err}
	}
	if resp.StatusCode >= 300 {
		return Result{Error: fmt.Errorf("brave http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))}
	}
	var parsed struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return Result{Error: err}
	}
	if len(parsed.Web.Results) == 0 {
		return Result{Content: "no results"}
	}
	var b strings.Builder
	for i, r := range parsed.Web.Results {
		if i >= 8 {
			break
		}
		fmt.Fprintf(&b, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, r.Description)
	}
	return Result{Content: b.String()}
}

type ddgHit struct{ title, href, snippet string }

var (
	reResultA = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reSnippet = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>|<td[^>]*class="[^"]*result-snippet[^"]*"[^>]*>(.*?)</td>`)
)

func parseDDG(html string) []ddgHit {
	matches := reResultA.FindAllStringSubmatch(html, 12)
	var out []ddgHit
	for _, m := range matches {
		href := htmlUnescape(m[1])
		if u, err := url.Parse(href); err == nil {
			if uddg := u.Query().Get("uddg"); uddg != "" {
				href = uddg
			}
		}
		out = append(out, ddgHit{title: stripTags(m[2]), href: href})
	}
	snips := reSnippet.FindAllStringSubmatch(html, 12)
	for i := range out {
		if i < len(snips) {
			s := snips[i][1]
			if s == "" && len(snips[i]) > 2 {
				s = snips[i][2]
			}
			out[i].snippet = stripTags(s)
		}
	}
	return out
}

type WebFetch struct {
	MaxBytes int
	Client   *http.Client
}

func (t *WebFetch) Name() string   { return "web_fetch" }
func (t *WebFetch) ReadOnly() bool { return true }
func (t *WebFetch) Description() string {
	return "Fetch a URL and return extracted text. HTTP/HTTPS only."
}
func (t *WebFetch) Schema() map[string]any {
	return objectSchema(map[string]any{
		"url": map[string]any{"type": "string"},
	}, []string{"url"})
}

func (t *WebFetch) Exec(ctx context.Context, args json.RawMessage) Result {
	rawURL, err := strArg(args, "url")
	if err != nil {
		return Result{Error: err}
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Result{Error: fmt.Errorf("url must be http or https")}
	}
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{Error: err}
	}
	req.Header.Set("User-Agent", "SBuild/0.2")
	resp, err := client.Do(req)
	if err != nil {
		return Result{Error: err}
	}
	defer resp.Body.Close()
	max := t.MaxBytes
	if max <= 0 {
		max = 80 << 10
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(max)+1))
	if err != nil {
		return Result{Error: err}
	}
	if resp.StatusCode >= 300 {
		return Result{Error: fmt.Errorf("http %d", resp.StatusCode)}
	}
	ct := resp.Header.Get("Content-Type")
	text := string(body)
	if strings.Contains(ct, "html") || strings.Contains(strings.ToLower(text[:min(len(text), 200)]), "<html") {
		text = stripTags(text)
	}
	text = collapseWS(text)
	if len(body) > max {
		text += "\n...[truncated]"
	}
	return Result{Content: fmt.Sprintf("%s\n\n%s", u.String(), text)}
}

var reTag = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>|<[^>]+>`)

func stripTags(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = htmlUnescape(s)
	return collapseWS(s)
}

func htmlUnescape(s string) string {
	r := strings.NewReplacer(
		"&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ",
	)
	return r.Replace(s)
}

func collapseWS(s string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
