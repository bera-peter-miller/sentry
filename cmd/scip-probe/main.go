package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/sourcegraph/scip/bindings/go/scip"
	"google.golang.org/protobuf/proto"
)

func main() {
	if len(os.Args) < 3 {
		usage()
		os.Exit(2)
	}
	cmd, path := os.Args[1], os.Args[2]

	idx, err := loadIndex(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	switch cmd {
	case "stats":
		printMetadata(idx)
		printTotals(idx)
		printTopPackages(idx, 10)
		printTopReferencedSymbols(idx, 5)
	case "callers":
		if len(os.Args) < 4 {
			usage()
			os.Exit(2)
		}
		findCallers(idx, os.Args[3])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  scip-probe stats   <index.scip>
  scip-probe callers <index.scip> <symbol-substring>`)
}

func loadIndex(path string) (*scip.Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var idx scip.Index
	if err := proto.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("unmarshal: %w", err)
	}
	return &idx, nil
}

type ref struct {
	path string
	line int32
	col  int32
}

func findCallers(idx *scip.Index, pattern string) {
	matched := map[string][]ref{}
	defSites := map[string]ref{}

	for _, d := range idx.Documents {
		for _, occ := range d.Occurrences {
			if !strings.Contains(occ.Symbol, pattern) {
				continue
			}
			if len(occ.Range) < 2 {
				continue
			}
			r := ref{path: d.RelativePath, line: occ.Range[0], col: occ.Range[1]}
			if int32(occ.SymbolRoles)&int32(scip.SymbolRole_Definition) != 0 {
				if _, seen := defSites[occ.Symbol]; !seen {
					defSites[occ.Symbol] = r
				}
				continue
			}
			matched[occ.Symbol] = append(matched[occ.Symbol], r)
		}
	}

	if len(matched) == 0 && len(defSites) == 0 {
		fmt.Printf("no symbols found matching %q\n", pattern)
		return
	}

	syms := make([]string, 0, len(matched)+len(defSites))
	seen := map[string]bool{}
	for s := range matched {
		syms = append(syms, s)
		seen[s] = true
	}
	for s := range defSites {
		if !seen[s] {
			syms = append(syms, s)
		}
	}
	sort.Slice(syms, func(i, j int) bool { return len(matched[syms[i]]) > len(matched[syms[j]]) })

	fmt.Printf("matched %d symbol(s) with pattern %q\n", len(syms), pattern)
	const showMax = 30
	for _, s := range syms {
		fmt.Printf("\n== %s ==\n", s)
		if d, ok := defSites[s]; ok {
			fmt.Printf("  defined at: %s:%d:%d\n", d.path, d.line+1, d.col+1)
		}
		refs := matched[s]
		if len(refs) == 0 {
			fmt.Println("  (no references)")
			continue
		}
		sort.Slice(refs, func(i, j int) bool {
			if refs[i].path != refs[j].path {
				return refs[i].path < refs[j].path
			}
			return refs[i].line < refs[j].line
		})
		for i, r := range refs {
			if i >= showMax {
				fmt.Printf("  ... %d more references\n", len(refs)-showMax)
				break
			}
			fmt.Printf("  %s:%d:%d\n", r.path, r.line+1, r.col+1)
		}
		fmt.Printf("  (%d references)\n", len(refs))
	}
}

func printMetadata(idx *scip.Index) {
	m := idx.Metadata
	fmt.Println("=== metadata ===")
	if m == nil {
		fmt.Println("  (none)")
		return
	}
	fmt.Printf("  project_root: %s\n", m.ProjectRoot)
	if m.ToolInfo != nil {
		fmt.Printf("  tool:         %s %s\n", m.ToolInfo.Name, m.ToolInfo.Version)
		if len(m.ToolInfo.Arguments) > 0 {
			fmt.Printf("  args:         %s\n", strings.Join(m.ToolInfo.Arguments, " "))
		}
	}
}

func printTotals(idx *scip.Index) {
	var occurrences, localSymbols int
	for _, d := range idx.Documents {
		occurrences += len(d.Occurrences)
		localSymbols += len(d.Symbols)
	}
	fmt.Println("\n=== totals ===")
	fmt.Printf("  documents:        %d\n", len(idx.Documents))
	fmt.Printf("  occurrences:      %d\n", occurrences)
	fmt.Printf("  local symbols:    %d\n", localSymbols)
	fmt.Printf("  external symbols: %d\n", len(idx.ExternalSymbols))
}

// scipPackage extracts the backtick-quoted package path from a SCIP symbol
// string. Symbols look like:
//
//	scip-go gomod github.com/bera/rocket VER `github.com/bera/rocket/services/foo`/Bar#
//
// Returns "" if no backtick-quoted segment is found.
func scipPackage(sym string) string {
	first := strings.IndexByte(sym, '`')
	if first < 0 {
		return ""
	}
	rest := sym[first+1:]
	second := strings.IndexByte(rest, '`')
	if second < 0 {
		return ""
	}
	return rest[:second]
}

func printTopPackages(idx *scip.Index, n int) {
	counts := map[string]int{}
	for _, d := range idx.Documents {
		for _, s := range d.Symbols {
			if pkg := scipPackage(s.Symbol); pkg != "" {
				counts[pkg]++
			}
		}
	}
	fmt.Printf("\n=== top %d packages by local-symbol count ===\n", n)
	printTopN(counts, n)
}

func printTopReferencedSymbols(idx *scip.Index, n int) {
	counts := map[string]int{}
	for _, d := range idx.Documents {
		for _, occ := range d.Occurrences {
			if strings.HasPrefix(occ.Symbol, "local ") {
				continue
			}
			counts[occ.Symbol]++
		}
	}
	fmt.Printf("\n=== top %d most-referenced global symbols ===\n", n)
	printTopN(counts, n)
}

func printTopN(counts map[string]int, n int) {
	type row struct {
		key string
		n   int
	}
	rows := make([]row, 0, len(counts))
	for k, v := range counts {
		rows = append(rows, row{k, v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	if len(rows) > n {
		rows = rows[:n]
	}
	for _, r := range rows {
		fmt.Printf("  %6d  %s\n", r.n, r.key)
	}
}
