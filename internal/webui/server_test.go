package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sanyachistiy7-cyber/sbuild/internal/config"
)

func TestStateAndIndex(t *testing.T) {
	s := &server{cfg: config.Defaults()}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("index %d", res.StatusCode)
	}

	res, err = http.Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Providers []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Providers) < 5 {
		t.Fatalf("providers %+v", body.Providers)
	}
}
