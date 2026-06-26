package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	defaultSite     = "datadoghq.com"
	aggregatePath   = "/api/v2/spans/analytics/aggregate"
	validatePath    = "/api/v1/validate"
	defaultQuery    = "service:rocket-* env:prod"
	defaultGroupBy  = "service"
	defaultFrom     = "now-24h"
	defaultTo       = "now"
	defaultLimit    = 20
	defaultTimeout  = 30 * time.Second
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "services":
		runAggregate(os.Args[2:])
	case "whoami":
		runWhoami(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  datadog-probe services [flags] [<query>]     aggregate span counts grouped by a facet
  datadog-probe whoami   [flags]               verify DD API credentials

shared flags:
  --site SITE        Datadog site               (default $DD_SITE or `+defaultSite+`)
  --api-key KEY      DD API key                 (default $DATADOG_API_KEY)
  --app-key KEY      DD application key         (default $DATADOG_APPLICATION_KEY)

services flags:
  --from WINDOW      window start               (default `+defaultFrom+`)
  --to   WINDOW      window end                 (default `+defaultTo+`)
  --group-by FACET   facet to group on          (default `+defaultGroupBy+`)
  --limit N          rows to show               (default 20)

If a .env file exists in CWD, it's loaded for env-var defaults.

examples:
  # top rocket services in prod over last 24h
  datadog-probe services 'service:rocket-* env:prod'

  # top operations on one service over the last day
  datadog-probe services --group-by '@http.url' 'service:rocket-brandscape-main operation_name:twirp.handler'

  # any *graph* service, last week
  datadog-probe services --from now-7d 'service:*graph*'`)
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// ----- .env loading (same pattern as jira-probe) -------------------------

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		k := strings.TrimSpace(line[:eq])
		v := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// ----- config / HTTP -----------------------------------------------------

type config struct {
	site, apiKey, appKey string
}

func registerSharedFlags(fs *flag.FlagSet) func() *config {
	loadDotEnv(".env")
	if wd, _ := os.Getwd(); wd != "" {
		loadDotEnv(filepath.Join(wd, ".env"))
	}
	// Use empty defaults on the flag so PrintDefaults() doesn't leak secrets
	// in the auto-generated help text. Resolve env fallbacks at buildCfg time.
	siteF := fs.String("site", "", "Datadog site (default $DD_SITE or "+defaultSite+")")
	apiF := fs.String("api-key", "", "DD API key (default $DATADOG_API_KEY)")
	appF := fs.String("app-key", "", "DD application key (default $DATADOG_APPLICATION_KEY)")
	return func() *config {
		site := *siteF
		if site == "" {
			site = envOr("DD_SITE", defaultSite)
		}
		api := *apiF
		if api == "" {
			api = os.Getenv("DATADOG_API_KEY")
		}
		app := *appF
		if app == "" {
			app = os.Getenv("DATADOG_APPLICATION_KEY")
		}
		return &config{site: site, apiKey: api, appKey: app}
	}
}

func (c *config) validate() error {
	missing := []string{}
	if c.site == "" {
		missing = append(missing, "--site / DD_SITE")
	}
	if c.apiKey == "" {
		missing = append(missing, "--api-key / DATADOG_API_KEY")
	}
	if c.appKey == "" {
		missing = append(missing, "--app-key / DATADOG_APPLICATION_KEY")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
	}
	return nil
}

var httpc = &http.Client{Timeout: defaultTimeout}

func (c *config) doJSON(method, path string, body any, out any) error {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}
	url := "https://api." + strings.TrimRight(c.site, "/") + path
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("DD-API-KEY", c.apiKey)
	req.Header.Set("DD-APPLICATION-KEY", c.appKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d %s: %s", resp.StatusCode, path, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// ----- response shapes ---------------------------------------------------

type aggregateResp struct {
	Data []struct {
		Attributes struct {
			Compute map[string]float64 `json:"compute"`
			By      map[string]string  `json:"by"`
		} `json:"attributes"`
	} `json:"data"`
}

// ----- services / aggregate ----------------------------------------------

func runAggregate(args []string) {
	fs := flag.NewFlagSet("services", flag.ExitOnError)
	from := fs.String("from", defaultFrom, "window start")
	to := fs.String("to", defaultTo, "window end")
	groupBy := fs.String("group-by", defaultGroupBy, "facet to group on")
	limit := fs.Int("limit", defaultLimit, "rows to show")
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	query := defaultQuery
	if fs.NArg() >= 1 {
		query = strings.Join(fs.Args(), " ")
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}

	body := map[string]any{
		"data": map[string]any{
			"type": "aggregate_request",
			"attributes": map[string]any{
				"filter": map[string]any{
					"query": query,
					"from":  *from,
					"to":    *to,
				},
				"compute": []map[string]any{
					{"type": "total", "aggregation": "count"},
				},
				"group_by": []map[string]any{
					{
						"facet": *groupBy,
						"limit": *limit,
						"sort":  map[string]any{"aggregation": "count", "order": "desc", "type": "measure"},
					},
				},
			},
		},
	}
	var resp aggregateResp
	if err := cfg.doJSON("POST", aggregatePath, body, &resp); err != nil {
		die(err)
	}

	fmt.Printf("=== %s ===\n", query)
	fmt.Printf("  window: %s → %s  · group by: %s  · %d buckets\n\n",
		*from, *to, *groupBy, len(resp.Data))
	if len(resp.Data) == 0 {
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintf(tw, "  %s\tCOUNT\t\n", strings.ToUpper(strings.TrimPrefix(*groupBy, "@")))
	for _, b := range resp.Data {
		// compute[c0] is the count; key is "c0" for a single-compute request.
		var count float64
		for _, v := range b.Attributes.Compute {
			count = v
			break
		}
		label := b.Attributes.By[*groupBy]
		if label == "" {
			label = "—"
		}
		fmt.Fprintf(tw, "  %s\t%s\t\n", cleanLabel(label), formatInt(int64(count)))
	}
	tw.Flush()
}

// cleanLabel collapses multi-line values (DD sometimes uses full GraphQL
// query bodies as resource_name) to a single readable cell.
func cleanLabel(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	const max = 80
	if len(s) > max {
		s = s[:max-1] + "…"
	}
	return s
}

func formatInt(n int64) string {
	// thousands separators, e.g. 1593382 -> "1,593,382"
	in := fmt.Sprintf("%d", n)
	neg := false
	if strings.HasPrefix(in, "-") {
		neg = true
		in = in[1:]
	}
	if len(in) <= 3 {
		if neg {
			return "-" + in
		}
		return in
	}
	var out strings.Builder
	pre := len(in) % 3
	if pre > 0 {
		out.WriteString(in[:pre])
		if len(in) > pre {
			out.WriteByte(',')
		}
	}
	for i := pre; i < len(in); i += 3 {
		out.WriteString(in[i : i+3])
		if i+3 < len(in) {
			out.WriteByte(',')
		}
	}
	if neg {
		return "-" + out.String()
	}
	return out.String()
}

// ----- whoami ------------------------------------------------------------

func runWhoami(args []string) {
	fs := flag.NewFlagSet("whoami", flag.ExitOnError)
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}
	var resp struct {
		Valid bool `json:"valid"`
	}
	if err := cfg.doJSON("GET", validatePath, nil, &resp); err != nil {
		die(err)
	}
	if !resp.Valid {
		fmt.Println("invalid: credentials rejected")
		os.Exit(1)
	}
	fmt.Printf("ok: credentials valid for site %s\n", cfg.site)
}
