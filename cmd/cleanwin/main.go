//go:build windows

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cleanwin/internal/analyzer"
	"cleanwin/internal/apps"
	"cleanwin/internal/cleaner"
	"cleanwin/internal/fileops"
	"cleanwin/internal/index"
	"cleanwin/internal/report"
	"cleanwin/internal/rules"
	"cleanwin/internal/scanner"
	"cleanwin/internal/ui"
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
	case "index":
		err = cmdIndex(ctx, os.Args[2:])
	case "projects":
		err = cmdProjects(ctx, os.Args[2:])
	case "tidy":
		err = cmdTidy(ctx, os.Args[2:])
	case "search":
		err = cmdSearch(ctx, os.Args[2:])
	case "categories":
		err = cmdCategories(ctx, os.Args[2:])
	case "dupes":
		err = cmdDupes(ctx, os.Args[2:])
	case "cp":
		err = cmdTransfer(ctx, os.Args[2:], false)
	case "mv":
		err = cmdTransfer(ctx, os.Args[2:], true)
	case "gui", "transfer-ui":
		err = ui.RunTransferWindow()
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
  cleanwin scan [flags] [path]          Analyze disk usage and detect reclaimable bloat (read-only)
  cleanwin index <build|status|clear>   Save/manage persistent drive index for instant search
  cleanwin apps [flags] [path]          Show installed apps with Reported vs Actual disk usage
  cleanwin projects [flags] [path]      Find stale node_modules/target/.venv/dist project bloat
  cleanwin tidy [flags] [path]          List empty directories and broken shortcuts (read-only)
  cleanwin search [flags] <query> [dir] Fast in-memory file/folder search (reuses index if built)
  cleanwin categories [flags] [path]    Categorize disk usage into mutually exclusive buckets
  cleanwin dupes [flags] [path]         Find byte-identical duplicates (size -> partial -> SHA-256)
  cleanwin cp [flags] <src> <dst>       Multi-threaded fast file/folder copy
  cleanwin mv [flags] <src> <dst>       Instant same-drive move or verified cross-drive move
  cleanwin gui                          Open the native Windows Fast Transfer GUI
  cleanwin clean [flags]                Preview or execute safe cleanup by tier or rule ID
  cleanwin rules list [--json]          List built-in rules, tiers, and safety guards
  cleanwin version                      Print version

Examples:
  cleanwin scan --quick
  cleanwin scan C:\ --top 15
  cleanwin apps --top 25
  cleanwin search "ollama" C:\Users
  cleanwin categories C:\
  cleanwin dupes C:\Users --min-size 10MB
  cleanwin cp D:\src D:\dst --workers 16 --verify
  cleanwin mv D:\old D:\new
  cleanwin clean --tier safe
  cleanwin clean --tier safe --apply`)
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
	includeMSIX := fs.Bool("msix", false, "Also include Microsoft Store / MSIX packages")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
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
	if *includeMSIX {
		installed = append(installed, apps.ListAppxPackages()...)
	}

	tree, err := loadOrScanTree(ctx, *backend, absRoot, *workers, *fresh, *jsonOut)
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

func scanTreeWithProgress(ctx context.Context, backend, root string, workers int, jsonOut bool) (*scanner.Tree, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	sc, err := scanner.New(backend, absRoot)
	if err != nil {
		return nil, err
	}
	var progressCb func(scanner.ScanStats)
	if !jsonOut {
		progressCb = func(st scanner.ScanStats) {
			fmt.Fprintf(os.Stderr, "\rScanning... %d files | %d dirs | %s | %s   ",
				st.Files, st.Dirs, report.FormatBytes(st.TotalBytes), report.FormatDuration(st.Elapsed))
		}
	}
	tree, err := sc.Scan(ctx, absRoot, scanner.ScanOptions{Workers: workers}, progressCb)
	if !jsonOut {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil && sc.Name() == "ntfs-mft" && (backend == "" || strings.EqualFold(backend, "auto")) {
		// Automatic safe fallback if elevated raw $MFT access fails.
		sc = &scanner.WalkScanner{}
		tree, err = sc.Scan(ctx, absRoot, scanner.ScanOptions{Workers: workers}, progressCb)
		if !jsonOut {
			fmt.Fprintln(os.Stderr)
		}
	}
	return tree, err
}

func loadOrScanTree(ctx context.Context, backend, root string, workers int, fresh, jsonOut bool) (*scanner.Tree, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if !fresh && (backend == "" || strings.EqualFold(backend, "auto")) {
		idxPath := index.PathForRoot(index.DefaultDir(), absRoot)
		if tree, meta, lErr := index.Load(idxPath); lErr == nil {
			if !jsonOut {
				fmt.Fprintf(os.Stderr, "Loaded cached index (%d files, built %s)\n",
					meta.Files, meta.CreatedAt.Format("2006-01-02 15:04:05"))
			}
			return tree, nil
		}
	}
	return scanTreeWithProgress(ctx, backend, absRoot, workers, jsonOut)
}

func parseByteSize(s string) (uint64, error) {
	s = strings.TrimSpace(strings.ToUpper(s))
	if s == "" || s == "0" {
		return 0, nil
	}
	mult := uint64(1)
	switch {
	case strings.HasSuffix(s, "GB"):
		mult = 1024 * 1024 * 1024
		s = strings.TrimSuffix(s, "GB")
	case strings.HasSuffix(s, "MB"):
		mult = 1024 * 1024
		s = strings.TrimSuffix(s, "MB")
	case strings.HasSuffix(s, "KB"):
		mult = 1024
		s = strings.TrimSuffix(s, "KB")
	case strings.HasSuffix(s, "G"):
		mult = 1024 * 1024 * 1024
		s = strings.TrimSuffix(s, "G")
	case strings.HasSuffix(s, "M"):
		mult = 1024 * 1024
		s = strings.TrimSuffix(s, "M")
	case strings.HasSuffix(s, "K"):
		mult = 1024
		s = strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "B"):
		s = strings.TrimSuffix(s, "B")
	}
	val, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || val < 0 {
		return 0, fmt.Errorf("invalid byte size %q (use e.g. 500KB, 10MB, 1GB)", s)
	}
	return uint64(val * float64(mult)), nil
}

func cmdSearch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	ext := fs.String("ext", "", "Filter by file extension (e.g. pdf, mp4)")
	minSizeArg := fs.String("min-size", "", "Minimum file size (e.g. 1MB, 100MB)")
	maxSizeArg := fs.String("max-size", "", "Maximum file size")
	kind := fs.String("type", "", "Filter by type: file or dir")
	limit := fs.Int("limit", 50, "Maximum results to display")
	matchPath := fs.Bool("path", false, "Match query against full path instead of filename only")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: cleanwin search [flags] <query> [path]")
	}
	query := fs.Arg(0)
	root := `C:\`
	if fs.NArg() >= 2 {
		root = fs.Arg(1)
	}
	minBytes, err := parseByteSize(*minSizeArg)
	if err != nil {
		return err
	}
	maxBytes, err := parseByteSize(*maxSizeArg)
	if err != nil {
		return err
	}

	tree, err := loadOrScanTree(ctx, *backend, root, *workers, *fresh, *jsonOut)
	if err != nil {
		return err
	}
	sStart := time.Now()
	res := fileops.Search(tree, fileops.SearchOptions{
		Query:      query,
		Extension:  *ext,
		MinSize:    minBytes,
		MaxSize:    maxBytes,
		TypeFilter: *kind,
		Limit:      *limit,
		MatchPath:  *matchPath,
	})
	res.SearchMs = float64(time.Since(sStart).Microseconds()) / 1000.0
	if *jsonOut {
		return report.WriteJSON(os.Stdout, res)
	}
	report.WriteSearchText(os.Stdout, res)
	return nil
}

func cmdCategories(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("categories", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	root := `C:\`
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	tree, err := loadOrScanTree(ctx, *backend, root, *workers, *fresh, *jsonOut)
	if err != nil {
		return err
	}
	rep := fileops.Categorize(tree)
	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteCategoriesText(os.Stdout, rep)
	return nil
}

func cmdDupes(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dupes", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	minSizeArg := fs.String("min-size", "1MB", "Minimum file size to compare (e.g. 1MB, 10MB)")
	limit := fs.Int("top", 25, "Maximum duplicate groups to show (0 = all)")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	root := `C:\`
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	minBytes, err := parseByteSize(*minSizeArg)
	if err != nil {
		return err
	}
	start := time.Now()
	tree, err := loadOrScanTree(ctx, *backend, root, *workers, *fresh, *jsonOut)
	if err != nil {
		return err
	}
	rep, err := fileops.FindDupes(ctx, tree, minBytes, *limit, 8)
	if err != nil {
		return err
	}
	rep.ElapsedMs = time.Since(start).Milliseconds()
	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteDupesText(os.Stdout, rep)
	return nil
}

func cmdTransfer(ctx context.Context, args []string, move bool) error {
	name := "cp"
	if move {
		name = "mv"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	engine := fs.String("engine", "win32", "Transfer engine: win32 (live progress, verify) or robocopy (Windows native /MT)")
	workers := fs.Int("workers", 0, "Parallel workers for small/medium files (0 = auto)")
	conflict := fs.String("conflict", "skip", "Conflict policy: skip, overwrite, or rename")
	verify := fs.Bool("verify", false, "Verify copied files with SHA-256")
	noTime := fs.Bool("no-preserve-time", false, "Do not preserve source modification timestamps")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("usage: cleanwin %s [flags] <src> <dst>", name)
	}
	src := fs.Arg(0)
	dst := fs.Arg(1)

	var prog func(fileops.TransferProgress)
	if !*jsonOut {
		prog = func(p fileops.TransferProgress) {
			fmt.Fprintf(os.Stderr, "\rTransferring... %d/%d files | %s/%s | %s/s | ETA %s   ",
				p.FilesDone, p.TotalFiles,
				report.FormatBytes(p.BytesDone), report.FormatBytes(p.TotalBytes),
				report.FormatBytes(uint64(p.BytesPerSec)), report.FormatDuration(p.ETA))
		}
	}

	rep, err := fileops.Transfer(ctx, src, dst, fileops.TransferOptions{
		Engine:       *engine,
		Move:         move,
		Workers:      *workers,
		Conflict:     fileops.ConflictMode(strings.ToLower(*conflict)),
		Verify:       *verify,
		PreserveTime: !*noTime,
		Progress:     prog,
	})
	if !*jsonOut && rep.Mode != "move-instant" {
		fmt.Fprintln(os.Stderr)
	}
	if err != nil {
		return err
	}
	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteTransferText(os.Stdout, rep)
	return nil
}

func cmdIndex(ctx context.Context, args []string) error {
	sub := "status"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}
	fs := flag.NewFlagSet("index "+sub, flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, rest)); err != nil {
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
	idxPath := index.PathForRoot(index.DefaultDir(), absRoot)

	switch sub {
	case "build":
		start := time.Now()
		tree, err := scanTreeWithProgress(ctx, *backend, absRoot, *workers, *jsonOut)
		if err != nil {
			return err
		}
		if err := index.Save(idxPath, tree); err != nil {
			return err
		}
		meta, err := index.ReadMeta(idxPath)
		if err != nil {
			return err
		}
		if *jsonOut {
			return report.WriteJSON(os.Stdout, meta)
		}
		fmt.Printf("Saved index for %s in %s (backend: %s | %d files, %d dirs)\nPath: %s\n",
			absRoot, report.FormatDuration(time.Since(start)), tree.Backend, meta.Files, meta.Dirs, idxPath)
		return nil
	case "status":
		meta, err := index.ReadMeta(idxPath)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Printf("No index found for %s. Build one with: cleanwin index build %s\n", absRoot, absRoot)
				return nil
			}
			return err
		}
		if *jsonOut {
			return report.WriteJSON(os.Stdout, meta)
		}
		fmt.Printf("Index for %s\n  Built:   %s\n  Backend: %s\n  Entries: %d files, %d dirs (%s)\n  File:    %s\n",
			meta.Root, meta.CreatedAt.Format("2006-01-02 15:04:05"), meta.Backend,
			meta.Files, meta.Dirs, report.FormatBytes(meta.Bytes), meta.FilePath)
		return nil
	case "clear":
		if err := os.Remove(idxPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Printf("Cleared index for %s\n", absRoot)
		return nil
	default:
		return fmt.Errorf("unknown index subcommand %q (expected build, status, or clear)", sub)
	}
}

func cmdProjects(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("projects", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	olderThan := fs.Int("older-than", 14, "Mark artifacts older than N days as stale")
	limit := fs.Int("top", 30, "Maximum project artifacts to show (0 = all)")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	root := `C:\`
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	tree, err := loadOrScanTree(ctx, *backend, root, *workers, *fresh, *jsonOut)
	if err != nil {
		return err
	}
	rep := fileops.FindProjectBloat(tree, *olderThan, time.Now())
	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteProjectsText(os.Stdout, rep, *limit)
	return nil
}

func cmdTidy(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tidy", flag.ContinueOnError)
	backend := fs.String("backend", "auto", "Scanner backend: auto, walk, or mft")
	workers := fs.Int("workers", 0, "Parallel worker count (0 = auto)")
	limit := fs.Int("limit", 50, "Maximum items per category to display")
	fresh := fs.Bool("fresh", false, "Force live scan instead of reusing saved index")
	jsonOut := fs.Bool("json", false, "Output structured JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	root := `C:\`
	if fs.NArg() > 0 {
		root = fs.Arg(0)
	}
	tree, err := loadOrScanTree(ctx, *backend, root, *workers, *fresh, *jsonOut)
	if err != nil {
		return err
	}
	rep := fileops.FindTidyItems(tree, *limit)
	if *jsonOut {
		return report.WriteJSON(os.Stdout, rep)
	}
	report.WriteTidyText(os.Stdout, rep)
	return nil
}
