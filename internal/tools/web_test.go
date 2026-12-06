package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseDDG(t *testing.T) {
	html := `<a class="result__a" href="https://example.com/x">Hello</a>
<a class="result__snippet">A snippet about hello</a>`
	hits := parseDDG(html)
	if len(hits) != 1 || hits[0].title != "Hello" || !strings.Contains(hits[0].href, "example.com") {
		t.Fatalf("%+v", hits)
	}
}

func TestWebFetchAndSearch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><h1>Title</h1><p>Body text</p></body></html>"))
	})
	mux.HandleFunc("/html/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<a class="result__a" href="https://ex.test/a">Alpha</a>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	fetch := &WebFetch{Client: srv.Client(), MaxBytes: 4096}
	got := fetch.Exec(context.Background(), raw(map[string]any{"url": srv.URL + "/page"}))
	if got.Error != nil {
		t.Fatal(got.Error)
	}
	if !strings.Contains(got.Content, "Title") || !strings.Contains(got.Content, "Body text") {
		t.Fatalf("fetch %q", got.Content)
	}

	search := &WebSearch{Provider: "duckduckgo", Client: srv.Client(), DDGURL: srv.URL + "/html/"}
	res := search.Exec(context.Background(), raw(map[string]any{"query": "alpha"}))
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	if !strings.Contains(res.Content, "Alpha") {
		t.Fatalf("search %q", res.Content)
	}
}
