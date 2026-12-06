package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestHeadlessYoloEditsFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			args, _ := json.Marshal(map[string]string{
				"path":       "hello.txt",
				"old_string": "old",
				"new_string": "new",
			})
			payload := map[string]any{
				"choices": []any{map[string]any{
					"delta": map[string]any{
						"tool_calls": []any{map[string]any{
							"index": 0,
							"id":    "c1",
							"function": map[string]any{
								"name":      "search_replace",
								"arguments": string(args),
							},
						}},
					},
				}},
			}
			b, _ := json.Marshal(payload)
			_, _ = io.WriteString(w, "data: "+string(b)+"\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"updated hello.txt\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	home := t.TempDir()
	cfgTOML := `
[models]
default = "fake"
[model.fake]
model = "fake"
base_url = "` + srv.URL + `"
api_key = "x"
api_backend = "chat_completions"
`
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cfgTOML), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(config.Flags{
		Home:    home,
		CWD:     dir,
		Yolo:    true,
		YoloSet: true,
		Prompt:  "change old to new",
		Model:   "fake",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(cfg, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "new" {
		t.Fatalf("file content %q", data)
	}
}
