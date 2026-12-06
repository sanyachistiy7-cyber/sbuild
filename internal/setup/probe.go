package setup

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

func ProbeOllama(base string) []string {
	u := strings.TrimRight(base, "/")
	u = strings.TrimSuffix(u, "/v1")
	return probeJSON(u+"/api/tags", func(body []byte) []string {
		var doc struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.Unmarshal(body, &doc) != nil {
			return nil
		}
		var out []string
		for _, m := range doc.Models {
			if m.Name != "" {
				out = append(out, m.Name)
			}
		}
		return out
	})
}

func ProbeOpenAIModels(base, key string) []string {
	u := strings.TrimRight(base, "/") + "/models"
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var doc struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return nil
	}
	var out []string
	for _, m := range doc.Data {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
}

func probeJSON(url string, parse func([]byte) []string) []string {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get(url)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	return parse(body)
}
