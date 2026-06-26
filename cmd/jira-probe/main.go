package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	defaultURL = "https://beraai.atlassian.net"
	// Atlassian deprecated GET /rest/api/3/search in 2024; /search/jql is the
	// supported endpoint going forward. POST body, token-based pagination.
	searchPath = "/rest/api/3/search/jql"
	issuePath  = "/rest/api/3/issue/"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "search":
		runSearch(os.Args[2:])
	case "issue":
		runIssue(os.Args[2:])
	case "recent":
		runRecent(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  jira-probe search  [flags] <JQL>          list issues matching a JQL query
  jira-probe issue   [flags] <KEY>          show one issue's details
  jira-probe recent  [flags]                last N days of activity in a project

shared flags:
  --url URL          Jira base URL (default $JIRA_URL or `+defaultURL+`)
  --user EMAIL       Atlassian account email (default $JIRA_USER)
  --token TOKEN      API token         (default $JIRA_API_KEY)
  --limit N          max results       (search/recent only, default 25)

recent flags:
  --project KEY      project key       (default SWO)
  --days N           lookback days     (default 14)

issue flags:
  --comments N       include latest N comments (default 3)

If a .env file exists in CWD, it's loaded for the env-var defaults.`)
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// ----- config / env loading ----------------------------------------------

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
		v := strings.TrimSpace(line[eq+1:])
		v = strings.Trim(v, `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}

type config struct {
	url, user, token string
}

// registerSharedFlags wires --url/--user/--token onto `fs` and returns a
// builder that — once fs.Parse has run — yields the resolved config. This
// indirection is required: flag pointers only hold the default value until
// Parse is called, so we can't construct the config inline.
func registerSharedFlags(fs *flag.FlagSet) func() *config {
	loadDotEnv(".env")
	if wd, _ := os.Getwd(); wd != "" {
		loadDotEnv(filepath.Join(wd, ".env"))
	}
	urlF := fs.String("url", envOr("JIRA_URL", defaultURL), "Jira base URL")
	userF := fs.String("user", os.Getenv("JIRA_USER"), "Atlassian account email")
	tokenF := fs.String("token", os.Getenv("JIRA_API_KEY"), "Atlassian API token")
	return func() *config {
		return &config{url: *urlF, user: *userF, token: *tokenF}
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func (c *config) validate() error {
	missing := []string{}
	if c.url == "" {
		missing = append(missing, "--url / JIRA_URL")
	}
	if c.user == "" {
		missing = append(missing, "--user / JIRA_USER")
	}
	if c.token == "" {
		missing = append(missing, "--token / JIRA_API_KEY")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ----- HTTP client -------------------------------------------------------

var httpc = &http.Client{Timeout: 30 * time.Second}

func (c *config) doJSON(method, path string, body any, out any) error {
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(c.url, "/")+path, reqBody)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.token)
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

type issueRef struct {
	Key    string `json:"key"`
	Fields struct {
		Summary   string `json:"summary"`
		IssueType struct{ Name string } `json:"issuetype"`
		Status    struct{ Name string } `json:"status"`
		Priority  *struct{ Name string } `json:"priority"`
		Assignee  *struct{ DisplayName string } `json:"assignee"`
		Reporter  *struct{ DisplayName string } `json:"reporter"`
		Created   string `json:"created"`
		Updated   string `json:"updated"`
		Labels    []string `json:"labels"`
		Components []struct{ Name string } `json:"components"`
		Description any `json:"description"`
		Comment *struct {
			Comments []struct {
				Author  struct{ DisplayName string } `json:"author"`
				Created string                       `json:"created"`
				Body    any                          `json:"body"`
			} `json:"comments"`
		} `json:"comment"`
	} `json:"fields"`
}

type searchResp struct {
	Issues        []issueRef `json:"issues"`
	NextPageToken string     `json:"nextPageToken"`
}

// ----- ADF flattening ----------------------------------------------------

// Atlassian Document Format is a JSON tree of `{type, content?, text?, marks?}`
// nodes. For a probe we only need plain text — walk the tree and concatenate
// every `text` field, separated by spaces / newlines per block-level node.
func adfToText(v any) string {
	var b strings.Builder
	walkADF(v, &b)
	return strings.TrimSpace(b.String())
}

func walkADF(v any, b *strings.Builder) {
	switch n := v.(type) {
	case map[string]any:
		if t, _ := n["text"].(string); t != "" {
			b.WriteString(t)
		}
		switch n["type"] {
		case "paragraph", "heading", "bulletList", "orderedList", "listItem", "codeBlock":
			defer b.WriteByte('\n')
		case "hardBreak":
			b.WriteByte('\n')
		}
		if c, ok := n["content"].([]any); ok {
			for _, child := range c {
				walkADF(child, b)
			}
		}
	case []any:
		for _, child := range n {
			walkADF(child, b)
		}
	case string:
		b.WriteString(n)
	}
}

// ----- formatting helpers ------------------------------------------------

func fmtTime(s string) string {
	if s == "" {
		return ""
	}
	if t, err := time.Parse("2006-01-02T15:04:05.000-0700", s); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	return s
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func nonEmpty(s string, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func assigneeOf(r issueRef) string {
	if r.Fields.Assignee == nil {
		return "—"
	}
	return r.Fields.Assignee.DisplayName
}

// ----- search ------------------------------------------------------------

func runSearch(args []string) {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	limit := fs.Int("limit", 25, "max results")
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if fs.NArg() < 1 {
		usage()
		os.Exit(2)
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}
	jql := strings.Join(fs.Args(), " ")
	printSearch(cfg, jql, *limit)
}

func printSearch(cfg *config, jql string, limit int) {
	body := map[string]any{
		"jql":        jql,
		"maxResults": limit,
		"fields": []string{
			"summary", "issuetype", "status", "priority", "assignee", "updated",
		},
	}
	var resp searchResp
	if err := cfg.doJSON("POST", searchPath, body, &resp); err != nil {
		die(err)
	}
	fmt.Printf("=== JQL: %s ===\n", jql)
	fmt.Printf("  %d issues (showing up to %d)\n\n", len(resp.Issues), limit)
	if len(resp.Issues) == 0 {
		return
	}
	fmt.Printf("  %-10s  %-12s  %-14s  %-22s  %-14s  %s\n",
		"KEY", "TYPE", "STATUS", "ASSIGNEE", "UPDATED", "SUMMARY")
	for _, iss := range resp.Issues {
		f := iss.Fields
		fmt.Printf("  %-10s  %-12s  %-14s  %-22s  %-14s  %s\n",
			iss.Key,
			truncate(f.IssueType.Name, 12),
			truncate(f.Status.Name, 14),
			truncate(assigneeOf(iss), 22),
			fmtTime(f.Updated),
			truncate(f.Summary, 80),
		)
	}
	if resp.NextPageToken != "" {
		fmt.Printf("\n  (more available — pass --limit > %d to fetch)\n", limit)
	}
}

// ----- issue -------------------------------------------------------------

func runIssue(args []string) {
	fs := flag.NewFlagSet("issue", flag.ExitOnError)
	comments := fs.Int("comments", 3, "include latest N comments")
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if fs.NArg() < 1 {
		usage()
		os.Exit(2)
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}
	key := fs.Arg(0)

	q := url.Values{}
	q.Set("fields", "summary,issuetype,status,priority,assignee,reporter,created,updated,labels,components,description,comment")
	var iss issueRef
	if err := cfg.doJSON("GET", issuePath+key+"?"+q.Encode(), nil, &iss); err != nil {
		die(err)
	}
	f := iss.Fields

	fmt.Printf("=== %s ===\n", iss.Key)
	fmt.Printf("  %s\n", f.Summary)
	fmt.Printf("\n  type:      %s\n", f.IssueType.Name)
	fmt.Printf("  status:    %s\n", f.Status.Name)
	if f.Priority != nil {
		fmt.Printf("  priority:  %s\n", f.Priority.Name)
	}
	fmt.Printf("  assignee:  %s\n", assigneeOf(iss))
	if f.Reporter != nil {
		fmt.Printf("  reporter:  %s\n", f.Reporter.DisplayName)
	}
	fmt.Printf("  created:   %s\n", fmtTime(f.Created))
	fmt.Printf("  updated:   %s\n", fmtTime(f.Updated))
	if len(f.Labels) > 0 {
		fmt.Printf("  labels:    %s\n", strings.Join(f.Labels, ", "))
	}
	if len(f.Components) > 0 {
		comps := make([]string, len(f.Components))
		for i, c := range f.Components {
			comps[i] = c.Name
		}
		sort.Strings(comps)
		fmt.Printf("  components: %s\n", strings.Join(comps, ", "))
	}

	if desc := adfToText(f.Description); desc != "" {
		fmt.Printf("\n  --- description ---\n")
		fmt.Println(indent(truncate(desc, 1200), "  "))
	}

	if f.Comment != nil && len(f.Comment.Comments) > 0 && *comments > 0 {
		cs := f.Comment.Comments
		start := 0
		if len(cs) > *comments {
			start = len(cs) - *comments
		}
		fmt.Printf("\n  --- last %d comment(s) ---\n", len(cs[start:]))
		for _, c := range cs[start:] {
			fmt.Printf("  %s · %s\n", c.Author.DisplayName, fmtTime(c.Created))
			fmt.Println(indent(truncate(adfToText(c.Body), 600), "    "))
			fmt.Println()
		}
	}
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

// ----- recent ------------------------------------------------------------

func runRecent(args []string) {
	fs := flag.NewFlagSet("recent", flag.ExitOnError)
	project := fs.String("project", "SWO", "project key")
	days := fs.Int("days", 14, "lookback days")
	limit := fs.Int("limit", 25, "max results")
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}
	jql := fmt.Sprintf("project = %s AND updated >= -%dd ORDER BY updated DESC",
		*project, *days)
	printSearch(cfg, jql, *limit)
}
