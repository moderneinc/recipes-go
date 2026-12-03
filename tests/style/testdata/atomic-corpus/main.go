/*
 * Moderne Proprietary. Only for use by Moderne customers under the terms of a commercial contract.
 */
// Run from the recipes-go module: go run ./tests/style/testdata/atomic-corpus <bounded-working-set> <output-directory>
// Reads only repositories recorded in the working set repos-lock.csv; never edits them.
package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	gp "go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/moderneinc/recipes-go/recipes/style"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/parser"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/printer"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/recipe"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/golang"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/tree/java"
	"github.com/openrewrite/rewrite/rewrite-go/pkg/visitor"
)

type coverage struct {
	Repository                                                                                                                string
	TrackedGoFiles, ImportFiles, CandidatePackages, ParsedFiles, ExcludedFiles, PartialFiles, ParseFailures, PrintDifferences int
	Rows, LegacyMatches, RecoveredCalls, RejectedLegacyCalls, UnresolvedCandidates                                            int
}
type evidence struct {
	Repository, Kind, File, Detail string
	Row                            *style.AtomicMigrationRow `json:",omitempty"`
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func atomicName(name string) bool {
	for _, p := range []string{"CompareAndSwap", "Swap", "Add", "Load", "Store", "And", "Or"} {
		if strings.HasPrefix(name, p) {
			s := strings.TrimPrefix(name, p)
			switch s {
			case "Int32", "Int64", "Uint32", "Uint64", "Uintptr":
				return true
			case "Pointer":
				return p != "Add" && p != "And" && p != "Or"
			}
		}
	}
	return false
}
func main() {
	root := os.Args[1]
	out := os.Args[2]
	must(os.MkdirAll(out, 0755))
	input, err := os.Open(filepath.Join(root, ".moderne/repos-lock.csv"))
	must(err)
	cr := csv.NewReader(input)
	cr.Comment = '#'
	records, err := cr.ReadAll()
	must(err)
	file, err := os.Create(filepath.Join(out, "evidence.jsonl"))
	must(err)
	defer file.Close()
	enc := json.NewEncoder(file)
	var totals []coverage
	for _, record := range records[1:] {
		repo := record[1]
		dir := filepath.Join(root, repo)
		data, err := exec.Command("git", "-C", dir, "ls-files", "-z").Output()
		must(err)
		all := strings.Split(string(data), "\x00")
		r := &style.FindDeprecatedAtomicFunctions{}
		ctx := recipe.NewExecutionContext()
		store := recipe.NewInMemoryDataTableStore()
		ctx.PutMessage(recipe.DataTableStoreKey, store)
		acc := r.InitialValue(ctx)
		scanner := r.Scanner(acc)
		c := coverage{Repository: repo}
		groups := map[string][]parser.FileInput{}
		candidates := map[string]bool{}
		aliases := map[string]map[string]bool{}
		p := parser.NewGoParser()
		for _, rel := range all {
			if rel == "" {
				continue
			}
			if filepath.Base(rel) != "go.mod" && !strings.HasSuffix(rel, ".go") {
				continue
			}
			abs := filepath.Join(dir, rel)
			src, err := os.ReadFile(abs)
			must(err)
			if filepath.Base(rel) == "go.mod" {
				gm, e := parser.ParseGoModFile(rel, string(src))
				if e == nil {
					scanner.Visit(gm, ctx)
				} else {
					enc.Encode(evidence{repo, "module-parse-failure", rel, e.Error(), nil})
				}
				continue
			}
			c.TrackedGoFiles++
			f, e := gp.ParseFile(token.NewFileSet(), rel, src, gp.ImportsOnly)
			if e != nil {
				continue
			}
			group := filepath.Dir(rel) + "|" + f.Name.Name
			groups[group] = append(groups[group], parser.FileInput{Path: abs, Content: string(src)})
			for _, imp := range f.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if path != "sync/atomic" {
					continue
				}
				name := "atomic"
				if imp.Name != nil {
					name = imp.Name.Name
				}
				if aliases[abs] == nil {
					aliases[abs] = map[string]bool{}
				}
				aliases[abs][name] = true
				candidates[group] = true
				c.ImportFiles++
			}
		}
		keys := make([]string, 0, len(candidates))
		for k := range candidates {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		c.CandidatePackages = len(keys)
		for _, key := range keys {
			inputs := groups[key]
			sort.Slice(inputs, func(i, j int) bool { return inputs[i].Path < inputs[j].Path })
			cus, e := p.ParsePackage(inputs)
			if e != nil {
				c.ParseFailures++
				enc.Encode(evidence{repo, "package-parse-failure", key, e.Error(), nil})
				continue
			}
			for i, cu := range cus {
				rel, e := filepath.Rel(dir, cu.SourcePath)
				must(e)
				c.ParsedFiles++
				excluded := !parser.MatchBuildContext(p.BuildContext, filepath.Base(cu.SourcePath), inputs[i].Content)
				if excluded {
					c.ExcludedFiles++
				}
				if m := java.FindMarker[golang.PartialTypeAttribution](cu.Markers); m != nil {
					c.PartialFiles++
					enc.Encode(evidence{repo, "partial-attribution", rel, m.Reason, nil})
				}
				original := printer.Print(cu)
				if original != inputs[i].Content {
					c.PrintDifferences++
					enc.Encode(evidence{repo, "parser-print-difference", rel, "roundtrip differs before recipe", nil})
				}
				visitor.Walk(cu, func(n java.Tree) bool {
					mi, ok := n.(*java.MethodInvocation)
					if !ok || mi.Name == nil || !atomicName(mi.Name.Name) {
						return true
					}
					owner := ""
					if mi.MethodType != nil {
						owner = java.FQNOf(mi.MethodType.DeclaringType)
					}
					name := ""
					if mi.Select != nil {
						if id, ok := mi.Select.Element.(*java.Identifier); ok {
							name = id.Name
						}
					}
					legacy := name == "atomic" && !strings.HasPrefix(mi.Name.Name, "And") && !strings.HasPrefix(mi.Name.Name, "Or")
					current := owner == "sync/atomic" && mi.MethodType.Name == mi.Name.Name
					if legacy {
						c.LegacyMatches++
					}
					if current && !legacy {
						c.RecoveredCalls++
					}
					if legacy && !current {
						c.RejectedLegacyCalls++
						enc.Encode(evidence{repo, "rejected-legacy", rel, fmt.Sprintf("owner=%q call=%s", owner, printer.Print(mi)), nil})
					}
					if (owner == "" || owner == "<unknown>") && (aliases[cu.SourcePath][name] || (mi.Select == nil && aliases[cu.SourcePath]["."])) {
						c.UnresolvedCandidates++
						kind := "unresolved-candidate"
						if excluded {
							kind = "excluded-candidate"
						}
						enc.Encode(evidence{repo, kind, rel, printer.Print(mi), nil})
					}
					return true
				})
				cu.SourcePath = rel
				after := r.EditorWithData(acc).Visit(cu, ctx).(*golang.CompilationUnit)
				if printer.Print(after) != original {
					panic("recipe changed source: " + repo + "/" + rel)
				}
			}
		}
		for _, v := range store.GetRows(style.AtomicMigrationTable.Descriptor().Name, "") {
			row := v.(style.AtomicMigrationRow)
			c.Rows++
			enc.Encode(evidence{repo, "impact", row.SourcePath, "", &row})
		}
		totals = append(totals, c)
		fmt.Printf("%s: files=%d imports=%d packages=%d parsed=%d rows=%d legacy=%d recovered=%d rejected=%d unresolved=%d partial=%d excluded=%d failures=%d roundtrip=%d\n", repo, c.TrackedGoFiles, c.ImportFiles, c.CandidatePackages, c.ParsedFiles, c.Rows, c.LegacyMatches, c.RecoveredCalls, c.RejectedLegacyCalls, c.UnresolvedCandidates, c.PartialFiles, c.ExcludedFiles, c.ParseFailures, c.PrintDifferences)
		runtime.GC()
	}
	b, err := json.MarshalIndent(totals, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(out, "coverage.json"), b, 0644))
}
