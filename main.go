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

const (
	ddSite     = "datadoghq.com"
	ddService  = "rocket-brandscape-main"
	twirpURL   = "/rocket.brandscape.v2.BrandscapeService/GetBrands"
	graphField = "brands" // the GraphQL field that fronts the Twirp call (BrandscapeQuery.brands)
)

func main() {
	env, err := loadEnv(".env")
	must(err)
	apiKey := env["DATADOG_API_KEY"]
	appKey := env["DATADOG_APPLICATION_KEY"]
	if apiKey == "" || appKey == "" {
		die("missing DATADOG_API_KEY or DATADOG_APPLICATION_KEY in .env")
	}

	now := time.Now().UTC()
	from := now.AddDate(0, -1, 0)
	fromMs := from.UnixMilli()
	toMs := now.UnixMilli()

	fmt.Printf("Function: (*Service).GetBrands(ctx, *brandscape.GetBrandsRequest)\n")
	fmt.Printf("Datadog:  service=%s, twirp URL=%s\n", ddService, twirpURL)
	fmt.Printf("Window:   %s -> %s (last 30 days)\n\n", from.Format(time.RFC3339), now.Format(time.RFC3339))

	// ----------------------------------------------------------------------
	// Q1: how many times the function was called in the last month
	//
	// rocket-brandscape-main truncates the Twirp method out of resource_name
	// (everything shows up as "POST /rocket.brandscape.v2.BrandscapeService/"
	// or "twirp.handler"). The method name IS preserved as @http.url. We
	// count the server-side twirp.handler spans — that is the authoritative
	// "this Go function ran" count, vs caller-side counts which can include
	// retries / cancelled calls.
	// ----------------------------------------------------------------------

	q1 := fmt.Sprintf(`service:%s operation_name:twirp.handler @http.url:"%s"`, ddService, twirpURL)
	calls, err := countSpans(apiKey, appKey, q1, fromMs, toMs)
	must(err)
	fmt.Printf("Q1) GetBrands calls in last 30 days: %d\n\n", calls)

	// Bonus: error rate. Useful context, cheap to get.
	q1err := q1 + " status:error"
	errs, err := countSpans(apiKey, appKey, q1err, fromMs, toMs)
	if err == nil && calls > 0 {
		fmt.Printf("     errors: %d (%.2f%%)\n\n", errs, 100*float64(errs)/float64(calls))
	}

	// ----------------------------------------------------------------------
	// Q2: list / count of input parameters used
	//
	// req is a *brandscape.GetBrandsRequest protobuf. The dd-trace-go twirp
	// integration does NOT serialize protobuf fields into span tags — the
	// twirp.handler span we inspected only carries http.method/url/path,
	// rpc.system, span.kind, and infra metadata. So the actual request
	// field values are NOT recoverable from APM.
	//
	// What we CAN surface: the upstream GraphQL operations that fan into
	// this Twirp call. The GraphQL field `BrandscapeQuery.brands(ids: $ids)`
	// is the call site. Each top-level operation name is a stable identifier
	// for a known client query whose source you can read to learn its inputs.
	// ----------------------------------------------------------------------

	fmt.Println("Q2) input parameters used")
	fmt.Println(strings.Repeat("-", 60))
	fmt.Println("The Twirp tracer does not record request-body fields on")
	fmt.Println("twirp.handler spans, so actual GetBrandsRequest field values")
	fmt.Println("are NOT in Datadog APM. The closest signal is the upstream")
	fmt.Println("GraphQL field BrandscapeQuery.brands and the operations that")
	fmt.Println("call it — those queries' source code shows the input shape.")
	fmt.Println()

	// (a) graphql-gateway count for the upstream field
	q2a := fmt.Sprintf(`service:graphql resource_name:BrandscapeQuery.%s`, graphField)
	upstream, err := countSpans(apiKey, appKey, q2a, fromMs, toMs)
	must(err)
	fmt.Printf("Upstream graphql field BrandscapeQuery.%s: %d calls / 30d\n\n", graphField, upstream)

	// (b) Top GraphQL operations referencing that field
	fmt.Println("Top GraphQL operations referencing brandscape.brands(ids: ...):")
	ops, err := topResources(apiKey, appKey,
		fmt.Sprintf(`service:graphql operation_name:graphql.query resource_name:*brandscape*brands*`),
		fromMs, toMs, 15)
	must(err)
	for _, o := range ops {
		fmt.Printf("  %6d  %s\n", o.count, truncate(oneLine(o.resource), 110))
	}
	fmt.Println()

	fmt.Println("To get actual GetBrandsRequest field values you would need to:")
	fmt.Println("  - extend the twirp tracer to tag request fields (e.g. brandscape.ids)")
	fmt.Println("  - or read application/access logs that capture the request body")
}

// ---------------------------------------------------------------------------

type bucket struct {
	resource string
	count    int64
}

func topResources(apiKey, appKey, query string, fromMs, toMs int64, limit int) ([]bucket, error) {
	raw, err := ddAggregate(apiKey, appKey, query, fromMs, toMs, "resource_name", limit)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	data, _ := parsed["data"].([]any)
	out := make([]bucket, 0, len(data))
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
		res, _ := by["resource_name"].(string)
		out = append(out, bucket{resource: res, count: int64(n)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].count > out[j].count })
	return out, nil
}

func countSpans(apiKey, appKey, query string, fromMs, toMs int64) (int64, error) {
	raw, err := ddAggregate(apiKey, appKey, query, fromMs, toMs, "", 0)
	if err != nil {
		return 0, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return 0, fmt.Errorf("decode: %w\n%s", err, string(raw))
	}
	data, _ := parsed["data"].([]any)
	if len(data) == 0 {
		return 0, nil
	}
	dm, _ := data[0].(map[string]any)
	attrs, _ := dm["attributes"].(map[string]any)
	compute, _ := attrs["compute"].(map[string]any)
	for _, v := range compute {
		if f, ok := v.(float64); ok {
			return int64(f), nil
		}
	}
	return 0, nil
}

func ddAggregate(apiKey, appKey, query string, fromMs, toMs int64, groupBy string, groupLimit int) ([]byte, error) {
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
			{
				"facet": groupBy,
				"limit": groupLimit,
				"sort": map[string]any{
					"aggregation": "count",
					"order":       "desc",
					"type":        "measure",
					"metric":      "*",
				},
			},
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

func ddPost(path, apiKey, appKey string, body any) ([]byte, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("POST", "https://api."+ddSite+path, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("DD-API-KEY", apiKey)
	req.Header.Set("DD-APPLICATION-KEY", appKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return out, fmt.Errorf("datadog %s: %s\n%s", path, resp.Status, string(out))
	}
	return out, nil
}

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

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func must(err error) {
	if err != nil {
		die(err.Error())
	}
}

func die(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
