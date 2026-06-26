package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var defaultExcludes = []string{
	"*.pb.go",
	"*.twirp.go",
	"*.pb.gw.go",
	"*_gen.go",
	"*_mock.go",
	"*_mocks.go",
	"mocks/*",
	"gen/*",
	"*.sum",
	"*.lock",
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "who":
		runWho(os.Args[2:])
	case "file":
		runFile(os.Args[2:])
	case "recent":
		runRecent(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  blame-probe who    [flags] <path>   aggregate line ownership across files under <path>
  blame-probe file   [flags] <path>   per-file top-author breakdown for <path>
  blame-probe recent [flags] <path>   most-recently touched files under <path>

shared flags:
  --repo PATH       git repo (default .)
  --workers N       parallel git blame workers (default 8)
  --exclude GLOBS   comma-separated glob patterns to skip
                    (default: `+strings.Join(defaultExcludes, ",")+`)

who/file flags:
  --top N           rows to show (who: 10, file: 3 per file)
recent flags:
  --top N           files to show (default 20)`)
}

func die(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// ----- file enumeration --------------------------------------------------

func listFiles(ctx context.Context, repo, path string, excludes []string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "ls-files", "-z", "--", path)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	raw := strings.TrimRight(string(out), "\x00")
	if raw == "" {
		return nil, nil
	}
	var files []string
	for _, f := range strings.Split(raw, "\x00") {
		if f == "" || isExcluded(f, excludes) {
			continue
		}
		files = append(files, f)
	}
	return files, nil
}

func isExcluded(p string, patterns []string) bool {
	base := filepath.Base(p)
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if strings.Contains(pat, "/") {
			if m, _ := filepath.Match(pat, p); m {
				return true
			}
			if strings.HasSuffix(pat, "/*") {
				dir := strings.TrimSuffix(pat, "/*")
				if strings.Contains("/"+p, "/"+dir+"/") {
					return true
				}
			}
		} else {
			if m, _ := filepath.Match(pat, base); m {
				return true
			}
		}
	}
	return false
}

// ----- blame parsing -----------------------------------------------------

type commitMeta struct {
	author  string
	email   string
	summary string
	when    time.Time
}

// aliasMap maps any email to a canonical email. Loaded from an optional
// `--aliases` file (one `alias=canonical` pair per line). Same human with
// multiple git emails (work address vs. github noreply) collapses to one row.
var aliasMap map[string]string

func loadAliases(path string) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("aliases: %w", err)
	}
	aliasMap = map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		aliasMap[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return nil
}

// identityKey returns the value used to group commits by author. Email is
// preferred — same human, different machine configs (`Peter Schreyer` vs.
// `bera-peter-schreyer`) collapses to one row. Falls back to name when email
// is missing. Aliases from --aliases are applied first.
func identityKey(name, email string) string {
	if email != "" {
		if canon, ok := aliasMap[email]; ok {
			return canon
		}
		return email
	}
	return name
}

type fileBlame struct {
	path   string
	// keyed by identityKey(author, email); value tracks line count plus the
	// set of name spellings seen, so we can pick the most-prolific spelling
	// as the display name.
	lines  map[string]*authorContribution
	total  int
	latest commitMeta
	latSHA string
}

type authorContribution struct {
	key   string         // canonical identity key (usually email, possibly aliased)
	names map[string]int // name -> line count under that name
	lines int
}

func (c *authorContribution) displayName() string {
	return formatAuthor(c.key, c.names)
}

// formatAuthor picks the most-prolific name spelling for an identity and pairs
// it with the canonical key (e.g., the aliased email).
func formatAuthor(key string, names map[string]int) string {
	var best string
	var bestN int
	for n, k := range names {
		if k > bestN {
			bestN = k
			best = n
		}
	}
	if !strings.Contains(key, "@") {
		return best
	}
	return best + " <" + key + ">"
}

func blameFile(ctx context.Context, repo, path string) (*fileBlame, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "blame", "--porcelain", "HEAD", "--", path)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	fb := &fileBlame{path: path, lines: map[string]*authorContribution{}}
	commits := map[string]*commitMeta{}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	var curSHA string
	var pending *commitMeta

	for scanner.Scan() {
		line := scanner.Text()
		if len(line) == 0 {
			continue
		}
		if line[0] == '\t' {
			meta := commits[curSHA]
			if meta == nil {
				continue
			}
			key := identityKey(meta.author, meta.email)
			c := fb.lines[key]
			if c == nil {
				c = &authorContribution{key: key, names: map[string]int{}}
				fb.lines[key] = c
			}
			c.lines++
			c.names[meta.author]++
			fb.total++
			if meta.when.After(fb.latest.when) {
				fb.latest = *meta
				fb.latSHA = curSHA
			}
			continue
		}
		if len(line) >= 40 && isHex(line[:40]) && (len(line) == 40 || line[40] == ' ') {
			curSHA = line[:40]
			if _, seen := commits[curSHA]; !seen {
				pending = &commitMeta{}
				commits[curSHA] = pending
			} else {
				pending = nil
			}
			continue
		}
		if pending == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "author "):
			pending.author = strings.TrimPrefix(line, "author ")
		case strings.HasPrefix(line, "author-mail "):
			pending.email = strings.Trim(strings.TrimPrefix(line, "author-mail "), "<>")
		case strings.HasPrefix(line, "author-time "):
			if ts, err := strconv.ParseInt(strings.TrimPrefix(line, "author-time "), 10, 64); err == nil {
				pending.when = time.Unix(ts, 0)
			}
		case strings.HasPrefix(line, "summary "):
			pending.summary = strings.TrimPrefix(line, "summary ")
		}
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Wait()
		return nil, err
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("git blame: %w", err)
	}
	return fb, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func headSHA(ctx context.Context, repo string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(out))
}

// ----- parallel driver ---------------------------------------------------

func blameAll(ctx context.Context, repo string, files []string, workers int) ([]*fileBlame, []string) {
	if workers < 1 {
		workers = 1
	}
	type result struct {
		fb      *fileBlame
		err     error
		path    string
	}
	results := make(chan result, len(files))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, f := range files {
		wg.Add(1)
		sem <- struct{}{}
		go func(file string) {
			defer wg.Done()
			defer func() { <-sem }()
			fb, err := blameFile(ctx, repo, file)
			results <- result{fb: fb, err: err, path: file}
		}(f)
	}
	go func() { wg.Wait(); close(results) }()

	var blamed []*fileBlame
	var skipped []string
	for r := range results {
		if r.err != nil {
			skipped = append(skipped, r.path)
			continue
		}
		blamed = append(blamed, r.fb)
	}
	return blamed, skipped
}

// ----- subcommands -------------------------------------------------------

type sharedFlags struct {
	repo     string
	workers  int
	excludes []string
	top      int
}

func parseShared(fs *flag.FlagSet, args []string, defaultTop int) (*sharedFlags, []string) {
	repo := fs.String("repo", ".", "git repo path")
	workers := fs.Int("workers", 8, "parallel git blame workers")
	excludeStr := fs.String("exclude", strings.Join(defaultExcludes, ","), "comma-separated globs to skip")
	aliases := fs.String("aliases", "", "path to alias file (lines of `alias_email=canonical_email`)")
	top := fs.Int("top", defaultTop, "rows to show")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if fs.NArg() < 1 {
		usage()
		os.Exit(2)
	}
	if err := loadAliases(*aliases); err != nil {
		die(err)
	}
	return &sharedFlags{
		repo:     *repo,
		workers:  *workers,
		excludes: strings.Split(*excludeStr, ","),
		top:      *top,
	}, fs.Args()
}

func runWho(args []string) {
	fs := flag.NewFlagSet("who", flag.ExitOnError)
	sf, rest := parseShared(fs, args, 10)
	path := rest[0]

	ctx := context.Background()
	files, err := listFiles(ctx, sf.repo, path, sf.excludes)
	if err != nil {
		die(err)
	}
	if len(files) == 0 {
		fmt.Printf("no tracked files under %q (after excludes)\n", path)
		return
	}

	fmt.Fprintf(os.Stderr, "blaming %d files (workers=%d)...\n", len(files), sf.workers)
	start := time.Now()
	blamed, skipped := blameAll(ctx, sf.repo, files, sf.workers)
	elapsed := time.Since(start)

	type authorStats struct {
		key   string         // canonical identity key (email after aliases)
		names map[string]int // name -> lines, for display-name selection
		lines int
		files int
	}
	authors := map[string]*authorStats{}
	totalLines := 0
	for _, fb := range blamed {
		totalLines += fb.total
		for k, c := range fb.lines {
			a := authors[k]
			if a == nil {
				a = &authorStats{key: k, names: map[string]int{}}
				authors[k] = a
			}
			a.lines += c.lines
			a.files++
			for n, kn := range c.names {
				a.names[n] += kn
			}
		}
	}
	displayOf := func(a *authorStats) string {
		return formatAuthor(a.key, a.names)
	}

	fmt.Printf("\n=== who wrote %s ===\n", path)
	fmt.Printf("  HEAD:        %s\n", headSHA(ctx, sf.repo))
	fmt.Printf("  scanned:     %d files (%d skipped)\n", len(blamed), len(skipped))
	fmt.Printf("  total lines: %d\n", totalLines)
	fmt.Printf("  blame time:  %s\n", elapsed.Truncate(time.Millisecond))

	rows := make([]*authorStats, 0, len(authors))
	for _, a := range authors {
		rows = append(rows, a)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].lines > rows[j].lines })

	fmt.Printf("\n=== top %d authors ===\n", sf.top)
	fmt.Printf("  %6s  %5s  %5s  %s\n", "lines", "pct", "files", "author")
	shown := sf.top
	if shown > len(rows) {
		shown = len(rows)
	}
	for i := 0; i < shown; i++ {
		a := rows[i]
		pct := 100.0 * float64(a.lines) / float64(totalLines)
		fmt.Printf("  %6d  %4.1f%%  %5d  %s\n", a.lines, pct, a.files, displayOf(a))
	}
	if len(rows) > shown {
		var rest int
		for _, a := range rows[shown:] {
			rest += a.lines
		}
		fmt.Printf("  %6d  %4.1f%%  %5s  (%d other authors)\n",
			rest, 100.0*float64(rest)/float64(totalLines), "-", len(rows)-shown)
	}

	if len(rows) > 0 && totalLines > 0 {
		top1 := 100.0 * float64(rows[0].lines) / float64(totalLines)
		top3 := 0.0
		for i := 0; i < 3 && i < len(rows); i++ {
			top3 += 100.0 * float64(rows[i].lines) / float64(totalLines)
		}
		fmt.Printf("\n=== concentration ===\n")
		fmt.Printf("  top 1 author:  %4.1f%%\n", top1)
		fmt.Printf("  top 3 authors: %4.1f%%\n", top3)
		fmt.Printf("  total authors: %d\n", len(rows))
	}

	if len(skipped) > 0 {
		fmt.Printf("\n=== skipped (%d) ===\n", len(skipped))
		const showMax = 10
		for i, f := range skipped {
			if i >= showMax {
				fmt.Printf("  ... %d more\n", len(skipped)-showMax)
				break
			}
			fmt.Printf("  %s\n", f)
		}
	}
}

func runFile(args []string) {
	fs := flag.NewFlagSet("file", flag.ExitOnError)
	sf, rest := parseShared(fs, args, 3)
	path := rest[0]

	ctx := context.Background()
	files, err := listFiles(ctx, sf.repo, path, sf.excludes)
	if err != nil {
		die(err)
	}
	if len(files) == 0 {
		fmt.Printf("no tracked files under %q (after excludes)\n", path)
		return
	}

	fmt.Fprintf(os.Stderr, "blaming %d files (workers=%d)...\n", len(files), sf.workers)
	blamed, skipped := blameAll(ctx, sf.repo, files, sf.workers)

	sort.Slice(blamed, func(i, j int) bool { return blamed[i].total > blamed[j].total })

	fmt.Printf("=== per-file ownership: %s ===\n", path)
	fmt.Printf("  HEAD: %s   files: %d   skipped: %d\n\n",
		headSHA(ctx, sf.repo), len(blamed), len(skipped))

	for _, fb := range blamed {
		rows := make([]*authorContribution, 0, len(fb.lines))
		for _, c := range fb.lines {
			rows = append(rows, c)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].lines > rows[j].lines })

		fmt.Printf("%s  (%d lines)\n", fb.path, fb.total)
		showN := sf.top
		if showN > len(rows) {
			showN = len(rows)
		}
		for i := 0; i < showN; i++ {
			r := rows[i]
			pct := 100.0 * float64(r.lines) / float64(fb.total)
			fmt.Printf("    %4d  %4.0f%%  %s\n", r.lines, pct, r.displayName())
		}
		if len(rows) > showN {
			fmt.Printf("    + %d other author(s)\n", len(rows)-showN)
		}
	}
}

func runRecent(args []string) {
	fs := flag.NewFlagSet("recent", flag.ExitOnError)
	sf, rest := parseShared(fs, args, 20)
	path := rest[0]

	ctx := context.Background()
	files, err := listFiles(ctx, sf.repo, path, sf.excludes)
	if err != nil {
		die(err)
	}
	if len(files) == 0 {
		fmt.Printf("no tracked files under %q (after excludes)\n", path)
		return
	}

	type entry struct {
		path    string
		sha     string
		author  string
		when    time.Time
		summary string
	}
	results := make(chan entry, len(files))
	sem := make(chan struct{}, sf.workers)
	var wg sync.WaitGroup
	for _, f := range files {
		wg.Add(1)
		sem <- struct{}{}
		go func(file string) {
			defer wg.Done()
			defer func() { <-sem }()
			out, err := exec.CommandContext(ctx, "git", "-C", sf.repo,
				"log", "-1",
				"--pretty=format:%H%x09%aN%x09%aI%x09%s",
				"--", file).Output()
			if err != nil {
				return
			}
			parts := strings.SplitN(strings.TrimSpace(string(out)), "\t", 4)
			if len(parts) < 4 {
				return
			}
			when, _ := time.Parse(time.RFC3339, parts[2])
			results <- entry{path: file, sha: parts[0], author: parts[1], when: when, summary: parts[3]}
		}(f)
	}
	go func() { wg.Wait(); close(results) }()

	var entries []entry
	for e := range results {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].when.After(entries[j].when) })

	fmt.Printf("=== most-recent touches: %s ===\n", path)
	fmt.Printf("  HEAD: %s   files: %d\n\n", headSHA(ctx, sf.repo), len(entries))
	fmt.Printf("  %-10s  %-19s  %-22s  %s\n", "sha", "when", "author", "file / summary")
	showN := sf.top
	if showN > len(entries) {
		showN = len(entries)
	}
	for i := 0; i < showN; i++ {
		e := entries[i]
		short := e.sha
		if len(short) > 10 {
			short = short[:10]
		}
		author := e.author
		if len(author) > 22 {
			author = author[:21] + "…"
		}
		fmt.Printf("  %-10s  %s  %-22s  %s\n",
			short, e.when.Format("2006-01-02 15:04"), author, e.path)
		fmt.Printf("  %44s  %s\n", "", truncate(e.summary, 80))
	}
	if len(entries) > showN {
		fmt.Printf("\n  ... %d more files\n", len(entries)-showN)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
