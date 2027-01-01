//go:build windows

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"cleanwin/internal/analyzer"
	"cleanwin/internal/apps"
	"cleanwin/internal/cleaner"
	"cleanwin/internal/report"
	"cleanwin/internal/rules"
	"cleanwin/internal/scanner"
)

const version = "0.1.0"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	var err error
	switch os.Args[1] {
	case "scan":
		err = cmdScan(ctx, os.Args[2:])
	case "apps":
		err = cmdApps(ctx, os.Args[2:])
	case "clean":
		err = cmdClean(ctx, os.Args[2:])
	case "rules":
		err = cmdRules(os.Args[2:])
	case "version", "-v", "--version":
		fmt.Printf("cleanwin %s\n", version)
	case "help", "-h", "--help":
		printUsage()
	default:
		printUsage()
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`cleanwin — fast Windows disk analyzer and safe-cleaner

Usage:
  cleanwin scan [flags] [path]     Analyze disk usage and detect reclaimable bloat (read-only)
  cleanwin apps [flags] [path]     Show installed apps with Reported vs Actual disk usage
  cleanwin clean [flags]           Preview or execute safe cleanup by tier or rule ID
  cleanwin rules list [--json]     List built-in rules, tiers, and safety guards
  cleanwin version                 Print version

Examples:
  cleanwin scan --quick
  cleanwin scan C:\ --top 15
  cleanwin apps --top 25
  cleanwin apps --sort diff
  cleanwin clean --tier safe
  cleanwin clean --tier safe --apply
  cleanwin clean --rule npm-cache --apply
  cleanwin clean --tier safe --recycle --apply`)
}

// reorderArgs moves flag tokens before positional arguments so stdlib flag parses
// both `scan --top 15 C:\` and `scan C:\ --top 15`.
func reorderArgs(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if f := fs.Lookup(name); f != nil {
					type boolFlag interface{ IsBoolFlag() bool }
					if bf, ok := f.Value.(boolFlag); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func cmdScan(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	quick := fs.Bool("quick", false, "Scan only rule-targeted bloat paths (< 1s)")
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	top := fs.Int("top", 10, "Number of entries for top dirs/files/extensions")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	includeEmpty := fs.Bool("all-rules", false, "Include rules with 0 bytes matched")
	overridePath := fs.String("rules", "", "Optional path to custom JSON rule overrides")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}

	ruleList, err := rules.LoadWithOverrides(*overridePath)
	if err != nil {
		return err
	}

	start := time.Now()
	payload := report.ScanPayload{}

	if *quick {
		payload.Mode = "quick"
		payload.Backend = "targeted-win32"
		findings, err := rules.Evaluate(ctx, ruleList, rules.MatchOptions{
			Now:          start,
			IncludeEmpty: *includeEmpty,
		})
		if err != nil {
			return err
		}
		payload.Findings = findings
		payload.Totals = report.ComputeTotals(findings)
		payload.ElapsedMs = time.Since(start).Milliseconds()
	} else {
		root := `C:\`
		if fs.NArg() > 0 {
			root = fs.Arg(0)
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		sc, err := scanner.New(*backend, absRoot)
		if err != nil {
			return err
		}
		payload.Mode = "full"
		payload.Backend = sc.Name()
		payload.Root = absRoot

		var progressCb func(scanner.ScanStats)
		if !*jsonOut {
			progressCb = func(st scanner.ScanStats) {
				fmt.Fprintf(os.Stderr, "\rScanning... %d files | %d dirs | %s | %s   ",
					st.Files, st.Dirs, report.FormatBytes(st.TotalBytes), report.FormatDuration(st.Elapsed))
			}
		}

		tree, err := sc.Scan(ctx, absRoot, scanner.ScanOptions{
			Workers: *workers,
		}, progressCb)
		if !*jsonOut {
			fmt.Fprintln(os.Stderr)
		}
		if err != nil {
			return err
		}

		bd := analyzer.Analyze(tree, *top)
		payload.Stats = &tree.Stats
		payload.Breakdown = &bd

		findings, err := rules.Evaluate(ctx, ruleList, rules.MatchOptions{
			Now:          time.Now(),
			IncludeEmpty: *includeEmpty,
		})
		if err != nil {
			return err
		}
		payload.Findings = findings
		payload.Totals = report.ComputeTotals(findings)
		payload.ElapsedMs = time.Since(start).Milliseconds()
	}

	if *jsonOut {
		return report.WriteJSON(os.Stdout, payload)
	}
	report.WriteScanText(os.Stdout, payload)
	return nil
}

func cmdClean(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	tierArg := fs.String("tier", "", "Comma-separated tiers to clean: safe, cache (review requires --rule)")
	ruleArg := fs.String("rule", "", "Comma-separated rule IDs to clean")
	apply := fs.Bool("apply", false, "Actually delete matched files (default is dry-run)")
	recycle := fs.Bool("recycle", false, "Move deleted items to the Windows Recycle Bin")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	overridePath := fs.String("rules", "", "Optional path to custom JSON rule overrides")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}

	if strings.TrimSpace(*tierArg) == "" && strings.TrimSpace(*ruleArg) == "" {
		return fmt.Errorf("specify --tier safe|cache or --rule <id> (nothing is selected by default)")
	}

	tierFilter := map[rules.Tier]bool{}
	if strings.TrimSpace(*tierArg) != "" {
		for _, part := range strings.Split(*tierArg, ",") {
			t, err := rules.ParseTier(part)
			if err != nil {
				return err
			}
			if t == rules.TierReview {
				return fmt.Errorf("tier %q cannot be bulk-cleaned; pass explicit --rule <id>", t)
			}
			if t == rules.TierProtected {
				return fmt.Errorf("tier %q is protected and can never be cleaned", t)
			}
			tierFilter[t] = true
		}
	}

	ruleFilter := map[string]bool{}
	if strings.TrimSpace(*ruleArg) != "" {
		for _, part := range strings.Split(*ruleArg, ",") {
			id := strings.TrimSpace(part)
			if id != "" {
				ruleFilter[id] = true
			}
		}
	}

	ruleList, err := rules.LoadWithOverrides(*overridePath)
	if err != nil {
		return err
	}

	findings, err := rules.Evaluate(ctx, ruleList, rules.MatchOptions{
		Now:          time.Now(),
		TierFilter:   tierFilter,
		RuleIDFilter: ruleFilter,
	})
	if err != nil {
		return err
	}

	summary, err := cleaner.Execute(ctx, findings, cleaner.Options{
		Apply:   *apply,
		Recycle: *recycle,
	})
	if err != nil {
		return err
	}

	if *jsonOut {
		return report.WriteJSON(os.Stdout, summary)
	}
	report.WriteCleanText(os.Stdout, summary)
	return nil
}

func cmdRules(args []string) error {
	sub := "list"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		rest = args[1:]
	}
	if sub != "list" {
		return fmt.Errorf("unknown rules subcommand %q (expected list)", sub)
	}

	fs := flag.NewFlagSet("rules list", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	overridePath := fs.String("rules", "", "Optional path to custom JSON rule overrides")
	if err := fs.Parse(rest); err != nil {
		return err
	}

	list, err := rules.LoadWithOverrides(*overridePath)
	if err != nil {
		return err
	}
	if *jsonOut {
		return report.WriteJSON(os.Stdout, list)
	}
	report.WriteRulesText(os.Stdout, list)
	return nil
}

func cmdApps(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("apps", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	top := fs.Int("top", 25, "Number of apps to display (0 = all)")
	sortBy := fs.String("sort", "actual", "Sort order: actual, reported, diff, or name")
	includeSys := fs.Bool("all", false, "Include hidden Windows system components")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}

	root := `C:\`
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}

	start := time.Now()
	installed, err := apps.ListInstalled(*includeSys)
	if err != nil {
		return err
	}

	sc, err := scanner.New(*backend, absRoot)
	if err != nil {
		return err
	}
	var progressCb func(scanner.ScanStats)
	if !*jsonOut {
		progressCb = func(st scanner.ScanStats) {
			fmt.Fprintf(os.Stderr, "\rScanning... %d files | %d dirs | %s | %s   ",
				st.Files, st.Dirs, report.FormatBytes(st.TotalBytes), report.FormatDuration(st.Elapsed))
		}
	}
	tree, err := sc.Scan(ctx, absRoot, scanner.ScanOptions{Workers: *workers}, progressCb)
	if !*jsonOut {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil {
		return err
	}

	rep := apps.Correlate(installed, tree, apps.DefaultEnvRoots(), *sortBy)
	rep.ElapsedMs = time.Since(start).Milliseconds()

	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteAppsText(os.Stdout, rep, *top)
	return nil
}
