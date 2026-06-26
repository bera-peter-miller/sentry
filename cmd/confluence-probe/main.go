package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultURL = "https://beraai.atlassian.net"
	// CQL search lives at v1 /wiki/rest/api/search. v2 has per-resource filters
	// but no CQL equivalent, so we use v1 for any text/CQL query.
	searchPath = "/wiki/rest/api/search"
	// Page-by-id uses the newer v2 endpoint with body-format negotiation.
	pagePathV2 = "/wiki/api/v2/pages/"
	// Auth probe — v1 endpoint that returns 401 on bad credentials instead of
	// the silent-empty-results behaviour seen on the search endpoint.
	authProbePath = "/wiki/rest/api/user/current"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "search":
		runSearch(os.Args[2:])
	case "page":
		runPage(os.Args[2:])
	case "recent":
		runRecent(os.Args[2:])
	case "whoami":
		runWhoami(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  confluence-probe search  [flags] <CQL>     list pages matching a CQL query
  confluence-probe page    [flags] <ID>      show one page's body + metadata
  confluence-probe recent  [flags]           recently-updated pages
  confluence-probe whoami  [flags]           confirm auth (returns current user)

shared flags:
  --url URL          Confluence base URL    (default $CONFLUENCE_URL or `+defaultURL+`)
  --user EMAIL       Atlassian account email (default $CONFLUENCE_USER or $JIRA_USER)
  --token TOKEN      API token              (default $CONFLUENCE_API_KEY or $JIRA_API_KEY)
  --limit N          max results            (search/recent only, default 25)
  --space KEY        scope to space         (search/recent only)

page flags:
  --body N           include first N chars of body text (default 1500, 0 disables)

recent flags:
  --days N           lookback days          (default 30)

If a .env file exists in CWD, it's loaded for the env-var defaults.

CQL examples:
  text ~ "graph rocket" AND type = page
  space = ENG AND lastmodified > "2026-04-01"
  title ~ "audiences" ORDER BY lastmodified DESC`)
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

// registerSharedFlags wires --url/--user/--token onto fs and returns a builder
// that yields a resolved config after fs.Parse runs. Mirrors jira-probe.
func registerSharedFlags(fs *flag.FlagSet) func() *config {
	loadDotEnv(".env")
	if wd, _ := os.Getwd(); wd != "" {
		loadDotEnv(filepath.Join(wd, ".env"))
	}
	// Atlassian API tokens span products, so fall back to JIRA_* env vars if
	// the Confluence-specific ones aren't set.
	urlF := fs.String("url", envOr2("CONFLUENCE_URL", "JIRA_URL", defaultURL), "Confluence base URL")
	userF := fs.String("user", envOr2("CONFLUENCE_USER", "JIRA_USER", ""), "Atlassian account email")
	tokenF := fs.String("token", envOr2("CONFLUENCE_API_KEY", "JIRA_API_KEY", ""), "Atlassian API token")
	return func() *config {
		return &config{url: *urlF, user: *userF, token: *tokenF}
	}
}

func envOr2(k1, k2, def string) string {
	if v := os.Getenv(k1); v != "" {
		return v
	}
	if v := os.Getenv(k2); v != "" {
		return v
	}
	return def
}

func (c *config) validate() error {
	missing := []string{}
	if c.url == "" {
		missing = append(missing, "--url / CONFLUENCE_URL")
	}
	if c.user == "" {
		missing = append(missing, "--user / CONFLUENCE_USER")
	}
	if c.token == "" {
		missing = append(missing, "--token / CONFLUENCE_API_KEY")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required config: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ----- HTTP client -------------------------------------------------------

var httpc = &http.Client{Timeout: 30 * time.Second}

func (c *config) doJSON(method, path string, out any) error {
	req, err := http.NewRequest(method, strings.TrimRight(c.url, "/")+path, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.token)
	req.Header.Set("Accept", "application/json")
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

type searchResult struct {
	Content struct {
		ID    string `json:"id"`
		Type  string `json:"type"`
		Title string `json:"title"`
		Space struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		} `json:"space"`
		Links struct {
			WebUI string `json:"webui"`
		} `json:"_links"`
	} `json:"content"`
	Title                string `json:"title"`
	Excerpt              string `json:"excerpt"`
	URL                  string `json:"url"`
	LastModified         string `json:"lastModified"`
	FriendlyLastModified string `json:"friendlyLastModified"`
}

type searchResp struct {
	Results        []searchResult `json:"results"`
	Size           int            `json:"size"`
	TotalSize      int            `json:"totalSize"`
	CQLQuery       string         `json:"cqlQuery"`
	Links          struct {
		Base string `json:"base"`
	} `json:"_links"`
}

type pageV2 struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	SpaceID   string `json:"spaceId"`
	ParentID  string `json:"parentId"`
	AuthorID  string `json:"authorId"`
	CreatedAt string `json:"createdAt"`
	Version   struct {
		Number    int    `json:"number"`
		Message   string `json:"message"`
		CreatedAt string `json:"createdAt"`
		AuthorID  string `json:"authorId"`
	} `json:"version"`
	Body struct {
		Storage struct {
			Value          string `json:"value"`
			Representation string `json:"representation"`
		} `json:"storage"`
	} `json:"body"`
	Links struct {
		WebUI string `json:"webui"`
	} `json:"_links"`
}

type whoamiResp struct {
	AccountID   string `json:"accountId"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	AccountType string `json:"accountType"`
}

// ----- storage-format → text -------------------------------------------

// Confluence "storage format" is XHTML-with-custom-namespaces. For a probe we
// don't need to preserve structure; collapsing it to plain text is enough.
//   - drop <script>/<style> bodies entirely
//   - strip all tags, leaving inner text
//   - decode HTML entities
//   - collapse runs of whitespace
var (
	// RE2 doesn't support backreferences, so script/style each get their own
	// pattern. Both swallow body content entirely.
	scriptTag  = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	styleTag   = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	tagRE      = regexp.MustCompile(`(?s)<[^>]+>`)
	wsRE       = regexp.MustCompile(`[ \t]+`)
	nlRE       = regexp.MustCompile(`\n{3,}`)
	// Block-level tags become newlines so paragraphs stay separated.
	blockTagRE = regexp.MustCompile(`(?i)</?(p|div|h[1-6]|li|tr|br|hr|table|thead|tbody|blockquote|pre)( [^>]*)?/?>`)
)

func storageToText(s string) string {
	if s == "" {
		return ""
	}
	s = scriptTag.ReplaceAllString(s, "")
	s = styleTag.ReplaceAllString(s, "")
	s = blockTagRE.ReplaceAllString(s, "\n")
	s = tagRE.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = wsRE.ReplaceAllString(s, " ")
	s = nlRE.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// excerpt highlight markers — Confluence wraps matched terms in @@@hl@@@ /
// @@@endhl@@@. Strip them so the excerpt reads naturally.
var excerptHL = regexp.MustCompile(`@@@(end)?hl@@@`)

func cleanExcerpt(s string) string {
	return strings.TrimSpace(excerptHL.ReplaceAllString(s, ""))
}

// ----- formatting helpers ----------------------------------------------

func fmtTime(s string) string {
	if s == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	if t, err := time.Parse("2006-01-02T15:04:05.000Z", s); err == nil {
		return t.Format("2006-01-02 15:04")
	}
	return s
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if n <= 0 || len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

// ----- search ----------------------------------------------------------

func runSearch(args []string) {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	limit := fs.Int("limit", 25, "max results")
	space := fs.String("space", "", "scope to a space key (ANDed into CQL)")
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
	cql := strings.Join(fs.Args(), " ")
	if *space != "" {
		cql = fmt.Sprintf("space = %s AND (%s)", *space, cql)
	}
	printSearch(cfg, cql, *limit)
}

func printSearch(cfg *config, cql string, limit int) {
	q := url.Values{}
	q.Set("cql", cql)
	q.Set("limit", fmt.Sprintf("%d", limit))
	q.Set("expand", "content.space")
	var resp searchResp
	if err := cfg.doJSON("GET", searchPath+"?"+q.Encode(), &resp); err != nil {
		die(err)
	}
	fmt.Printf("=== CQL: %s ===\n", cql)
	fmt.Printf("  %d results (totalSize=%d, showing up to %d)\n\n",
		len(resp.Results), resp.TotalSize, limit)
	if len(resp.Results) == 0 {
		return
	}
	fmt.Printf("  %-12s  %-8s  %-10s  %-14s  %s\n",
		"ID", "TYPE", "SPACE", "MODIFIED", "TITLE")
	for _, r := range resp.Results {
		title := r.Title
		if title == "" {
			title = r.Content.Title
		}
		fmt.Printf("  %-12s  %-8s  %-10s  %-14s  %s\n",
			r.Content.ID,
			truncate(r.Content.Type, 8),
			truncate(r.Content.Space.Key, 10),
			fmtTime(r.LastModified),
			truncate(title, 80),
		)
		if ex := cleanExcerpt(r.Excerpt); ex != "" {
			fmt.Printf("      %s\n", truncate(ex, 200))
		}
	}
}

// ----- page -----------------------------------------------------------

func runPage(args []string) {
	fs := flag.NewFlagSet("page", flag.ExitOnError)
	bodyChars := fs.Int("body", 1500, "max chars of body text to print (0 = none)")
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
	id := fs.Arg(0)

	q := url.Values{}
	q.Set("body-format", "storage")
	q.Set("include-version", "true")
	var p pageV2
	if err := cfg.doJSON("GET", pagePathV2+id+"?"+q.Encode(), &p); err != nil {
		die(err)
	}

	fmt.Printf("=== %s (id=%s) ===\n", p.Title, p.ID)
	fmt.Printf("  status:    %s\n", p.Status)
	fmt.Printf("  space:     %s\n", p.SpaceID)
	if p.ParentID != "" {
		fmt.Printf("  parent:    %s\n", p.ParentID)
	}
	fmt.Printf("  created:   %s\n", fmtTime(p.CreatedAt))
	fmt.Printf("  version:   %d (modified %s)\n",
		p.Version.Number, fmtTime(p.Version.CreatedAt))
	if p.Version.Message != "" {
		fmt.Printf("  v-message: %s\n", p.Version.Message)
	}
	if p.Links.WebUI != "" {
		fmt.Printf("  link:      %s%s\n", strings.TrimRight(cfg.url, "/")+"/wiki", p.Links.WebUI)
	}

	if *bodyChars > 0 {
		text := storageToText(p.Body.Storage.Value)
		if text != "" {
			fmt.Printf("\n  --- body (storage → text) ---\n")
			fmt.Println(indent(truncate(text, *bodyChars), "  "))
		}
	}
}

// ----- recent ---------------------------------------------------------

func runRecent(args []string) {
	fs := flag.NewFlagSet("recent", flag.ExitOnError)
	days := fs.Int("days", 30, "lookback days")
	space := fs.String("space", "", "scope to a space key")
	limit := fs.Int("limit", 25, "max results")
	buildCfg := registerSharedFlags(fs)
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	cfg := buildCfg()
	if err := cfg.validate(); err != nil {
		die(err)
	}
	since := time.Now().AddDate(0, 0, -*days).Format("2006-01-02")
	cql := fmt.Sprintf(`type = page AND lastmodified >= "%s"`, since)
	if *space != "" {
		cql = fmt.Sprintf(`space = %s AND %s`, *space, cql)
	}
	cql += " ORDER BY lastmodified DESC"
	printSearch(cfg, cql, *limit)
}

// ----- whoami ---------------------------------------------------------

// runWhoami exists because the search endpoint returns HTTP 200 with empty
// results on auth failure — same gotcha as Jira's /search/jql endpoint.
// /user/current correctly surfaces 401, so it's the canonical auth probe.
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
	var w whoamiResp
	if err := cfg.doJSON("GET", authProbePath, &w); err != nil {
		die(err)
	}
	fmt.Printf("=== authenticated as ===\n")
	fmt.Printf("  account:  %s\n", w.AccountID)
	fmt.Printf("  email:    %s\n", w.Email)
	fmt.Printf("  name:     %s\n", w.DisplayName)
	fmt.Printf("  type:     %s\n", w.AccountType)
}
