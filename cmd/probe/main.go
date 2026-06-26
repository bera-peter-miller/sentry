package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

func loadEnv(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		env[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
	}
	return env, nil
}

func ddPost(path string, apiKey, appKey string, body any) ([]byte, int, error) {
	buf, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", "https://api.datadoghq.com"+path, bytes.NewReader(buf))
	req.Header.Set("DD-API-KEY", apiKey)
	req.Header.Set("DD-APPLICATION-KEY", appKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return out, resp.StatusCode, nil
}

func aggCount(apiKey, appKey, query string, fromMs, toMs int64, groupBy string) ([]byte, int, error) {
	attrs := map[string]any{
		"compute": []map[string]any{
			{"aggregation": "count", "type": "total", "metric": "*"},
		},
		"filter": map[string]any{
			"from":  fmt.Sprintf("%d", fromMs),
			"to":    fmt.Sprintf("%d", toMs),
			"query": query,
		},
	}
	if groupBy != "" {
		attrs["group_by"] = []map[string]any{
			{"facet": groupBy, "limit": 50, "sort": map[string]any{
				"aggregation": "count", "order": "desc", "type": "measure", "metric": "*",
			}},
		}
	}
	body := map[string]any{
		"data": map[string]any{
			"type":       "aggregate_request",
			"attributes": attrs,
		},
	}
	return ddPost("/api/v2/spans/analytics/aggregate", apiKey, appKey, body)
}

func main() {
	env, err := loadEnv(".env")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	apiKey := env["DATADOG_API_KEY"]
	appKey := env["DATADOG_APPLICATION_KEY"]

	now := time.Now().UTC()
	from := now.AddDate(0, 0, -7) // smaller window for the probe
	fromMs := from.UnixMilli()
	toMs := now.UnixMilli()

	// Find GetBrands resource names + inspect a sample span.
	probes := []struct {
		label string
		query string
		group string
	}{
		{"ALL rocket-* services (audit)", `service:rocket-*`, "service"},
		{"ALL rocket-* services in PROD only", `service:rocket-* env:prod`, "service"},
		{"ALL rocket-* services in DEV only", `service:rocket-* env:dev`, "service"},
	}
	for _, p := range probes {
		fmt.Printf("\n=== %s ===\nQuery: %s\nGroupBy: %s\n", p.label, p.query, p.group)
		raw, status, err := aggCount(apiKey, appKey, p.query, fromMs, toMs, p.group)
		if err != nil {
			fmt.Printf("  error: %v\n", err)
			continue
		}
		fmt.Printf("  HTTP %d\n", status)
		if status >= 300 {
			fmt.Printf("  body: %s\n", string(raw))
			continue
		}
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		printBuckets(parsed)
	}

}

func dumpOneSpan(apiKey, appKey, query string, fromMs, toMs int64) {
	body := map[string]any{
		"data": map[string]any{
			"type": "search_request",
			"attributes": map[string]any{
				"filter": map[string]any{
					"from":  fmt.Sprintf("%d", fromMs),
					"to":    fmt.Sprintf("%d", toMs),
					"query": query,
				},
				"sort": "-timestamp",
				"page": map[string]any{"limit": 1},
			},
		},
	}
	raw, status, err := ddPost("/api/v2/spans/events/search", apiKey, appKey, body)
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Printf("HTTP %d, query=%s\n\n", status, query)
	var pretty map[string]any
	_ = json.Unmarshal(raw, &pretty)
	out, _ := json.MarshalIndent(pretty, "", "  ")
	fmt.Println(string(out))
}

func printBuckets(parsed map[string]any) {
	data, _ := parsed["data"].([]any)
	type row struct {
		key   string
		count float64
	}
	var rows []row
	for _, d := range data {
		dm, _ := d.(map[string]any)
		attrs, _ := dm["attributes"].(map[string]any)
		by, _ := attrs["by"].(map[string]any)
		compute, _ := attrs["compute"].(map[string]any)
		var n float64
		for _, v := range compute {
			if f, ok := v.(float64); ok {
				n = f
			}
		}
		// Build key from by{}
		keys := make([]string, 0, len(by))
		for k := range by {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%v", k, by[k]))
		}
		rows = append(rows, row{key: strings.Join(parts, ","), count: n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].count > rows[j].count })
	if len(rows) == 0 {
		fmt.Println("  (no buckets returned)")
		return
	}
	for i, r := range rows {
		if i >= 20 {
			fmt.Printf("  ... %d more\n", len(rows)-20)
			break
		}
		fmt.Printf("  %-60s %.0f\n", r.key, r.count)
	}
}
