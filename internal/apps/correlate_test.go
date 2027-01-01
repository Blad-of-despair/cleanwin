package apps

import (
	"testing"

	"cleanwin/internal/scanner"
)

func TestCorrelateActualVsReportedAndNoDoubleCount(t *testing.T) {
	tree := &scanner.Tree{
		Root: `C:\`,
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "Program Files", Flags: scanner.FlagDir},
			{Parent: 1, Name: "MyTool", Flags: scanner.FlagDir},
			{Parent: 2, Name: "mytool.exe", Size: 400},
			{Parent: 2, Name: "sub", Flags: scanner.FlagDir},
			{Parent: 4, Name: "lib.dll", Size: 600},
			{Parent: 0, Name: "Users", Flags: scanner.FlagDir},
			{Parent: 6, Name: "me", Flags: scanner.FlagDir},
			{Parent: 7, Name: "AppData", Flags: scanner.FlagDir},
			{Parent: 8, Name: "Local", Flags: scanner.FlagDir},
			{Parent: 9, Name: "MyTool", Flags: scanner.FlagDir},
			{Parent: 10, Name: "cache.bin", Size: 2000},
			{Parent: 7, Name: ".ollama", Flags: scanner.FlagDir},
			{Parent: 12, Name: "blob.bin", Size: 5000},
		},
	}
	tree.Rollup()

	env := EnvRoots{
		LocalAppData: `C:\Users\me\AppData\Local`,
		UserProfile:  `C:\Users\me`,
	}
	installed := []InstalledApp{
		{
			Name:            "MyTool Desktop",
			InstallLocation: `C:\Program Files\MyTool`,
			ReportedBytes:   500,
		},
		{
			Name:          "Ollama",
			ReportedBytes: 0,
		},
	}

	rep := Correlate(installed, tree, env, "actual")
	if len(rep.Apps) != 2 {
		t.Fatalf("expected 2 apps, got %d", len(rep.Apps))
	}
	// Ollama (5000) should sort first.
	if rep.Apps[0].Name != "Ollama" || rep.Apps[0].ActualBytes != 5000 {
		t.Fatalf("unexpected first app: %+v", rep.Apps[0])
	}
	// MyTool should be 1000 program + 2000 data = 3000 (diff +2500).
	mt := rep.Apps[1]
	if mt.ProgramBytes != 1000 || mt.DataBytes != 2000 || mt.ActualBytes != 3000 || mt.DiffBytes != 2500 {
		t.Fatalf("unexpected MyTool usage: %+v", mt)
	}
	if rep.MissingReports != 1 {
		t.Fatalf("expected 1 missing reported size, got %d", rep.MissingReports)
	}
}

func TestCorrelateSkipsSharedVendorParentFolders(t *testing.T) {
	tree := &scanner.Tree{
		Root: `C:\`,
		Nodes: []scanner.Node{
			{Parent: scanner.NoParent, Name: `C:\`, Flags: scanner.FlagDir},
			{Parent: 0, Name: "Users", Flags: scanner.FlagDir},
			{Parent: 1, Name: "me", Flags: scanner.FlagDir},
			{Parent: 2, Name: "AppData", Flags: scanner.FlagDir},
			{Parent: 3, Name: "Local", Flags: scanner.FlagDir},
			{Parent: 4, Name: "Google", Flags: scanner.FlagDir},
			{Parent: 5, Name: "Chrome", Flags: scanner.FlagDir},
			{Parent: 6, Name: "cache.bin", Size: 5000},
		},
	}
	tree.Rollup()
	env := EnvRoots{LocalAppData: `C:\Users\me\AppData\Local`, UserProfile: `C:\Users\me`}
	rep := Correlate([]InstalledApp{
		{Name: "Google Keep"},
		{Name: "Google Chrome"},
	}, tree, env, "actual")

	for _, a := range rep.Apps {
		if a.Name == "Google Keep" && a.ActualBytes != 0 {
			t.Fatalf("Google Keep should not claim shared Local\\Google folder, got %+v", a)
		}
		if a.Name == "Google Chrome" && a.ActualBytes != 5000 {
			t.Fatalf("Google Chrome should claim Local\\Google\\Chrome (5000), got %+v", a)
		}
	}
}
