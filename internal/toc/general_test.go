package toc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTocFileToGameFlavor(t *testing.T) {
	tests := []struct {
		suffix   string
		expected GameFlavor
	}{
		{"TestAddon_Classic", CurrentClassic},
		{"TestAddon-Vanilla", ClassicEra},
		{"TestAddon_TBC", TbcClassic},
		{"TestAddon-Bcc", TbcClassic},
		{"TestAddon_Wrath", WotlkClassic},
		{"TestAddon_Wotlk", WotlkClassic},
		{"TestAddon_Cata", CataClassic},
		{"TestAddon_Mists", MistsClassic},
		{"TestAddon_Wod", WodClassic},
		{"TestAddon_Legion", LegionClassic},
		{"TestAddon_Bfa", BfaClassic},
		{"TestAddon_Sl", SlClassic},
		{"TestAddon_Df", DfClassic},
		{"TestAddon_Mainline", Retail},
		{"TestAddon", Retail},
		{"TestAddon_NotReal", Unknown},
		{"Test-Addon_Mainline", Retail},
		{"Test_Addon-Classic", CurrentClassic},
	}

	for _, test := range tests {
		result, _ := TocFileToGameFlavor(test.suffix)
		if result != test.expected {
			t.Errorf("For suffix %s, expected %d, but got %d", test.suffix, test.expected, result)
		}
	}
}

func TestFindTocFiles(t *testing.T) {
	// This test assumes that there are no .toc files in the current directory.
	// Adjust the path as needed for your test environment.
	path := "./testdata"
	expected := []string{}

	result, err := FindTocFiles(path)
	if err == nil {
		t.Errorf("Expected error, but got nil")
	}

	if len(result) != len(expected) {
		t.Errorf("Expected %d TOC files, but got %d", len(expected), len(result))
	}
}

func TestDetermineProjectName(t *testing.T) {
	tests := []struct {
		name     string
		tocFiles []string
		expected string
	}{
		{"no files", nil, ""},
		{"classic suffix", []string{"./testdata/Project-Classic.toc"}, "Project"},
		{"bcc suffix", []string{"./testdata/Project-BCC.toc"}, "Project"},
		{"wotlk suffix", []string{"./testdata/Project-WotLK.toc"}, "Project"},
		{"plain", []string{"./testdata/Project.toc"}, "Project"},
		{"unknown suffix is part of the name", []string{"./testdata/Project-Unknown.toc"}, "Project-Unknown"},
		{"underscore module", []string{"Name_Module/Name_Module.toc"}, "Name_Module"},
		{"dash module", []string{"Name-Module/Name-Module.toc"}, "Name-Module"},
		{"underscore module with flavor", []string{"Name_Module_Mainline.toc"}, "Name_Module"},
		{"dash module with flavor", []string{"Name-Module-Classic.toc"}, "Name-Module"},
		{"dash module with underscore flavor", []string{"Name-Module_Mainline.toc"}, "Name-Module"},
		{"underscore module with dash flavor", []string{"Name_Module-Classic.toc"}, "Name_Module"},
		{
			"module with base and flavor tocs",
			[]string{"RPGLootFeed_Currency/RPGLootFeed_Currency.toc", "RPGLootFeed_Currency/RPGLootFeed_Currency_Mainline.toc"},
			"RPGLootFeed_Currency",
		},
		{"flavor text inside module name", []string{"Foo_Dfx_Df.toc"}, "Foo_Dfx"},
		{"repeated flavor suffix cut once", []string{"Foo-Df_Df.toc"}, "Foo-Df"},
		{"unknown toc sorted before plain toc", []string{"Name/Name-Beta.toc", "Name/Name.toc"}, "Name"},
		{"unknown toc sorted before flavor toc", []string{"Name/Name-Beta.toc", "Name/Name_Mainline.toc"}, "Name"},
		{"folder match preferred", []string{"Name_Module/Name-Beta.toc", "Name_Module/Name_Module.toc"}, "Name_Module"},
		{"first toc without folder match", []string{"repo/Name_Module.toc", "repo/Name_Other.toc"}, "Name_Module"},
		{"module named after a flavor", []string{"Name_Classic/Name_Classic.toc"}, "Name"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := DetermineProjectName(test.tocFiles)
			if result != test.expected {
				t.Errorf("For TOC files %v, expected project name %q, but got %q", test.tocFiles, test.expected, result)
			}
		})
	}
}

func TestDetermineProjectName_RelativeToCurrentDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Name_Module")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	result := DetermineProjectName([]string{"./Name-Beta.toc", "./Name_Module.toc"})
	if result != "Name_Module" {
		t.Errorf("Expected project name %q, but got %q", "Name_Module", result)
	}
}

func TestRunTocCheck_SeparatedFolderName(t *testing.T) {
	for _, name := range []string{"RPGLootFeed_Currency", "Name-Module"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name+".toc"), []byte("## Interface: 110007\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			params, checkParams := TocParams, TocCheckParams
			t.Cleanup(func() { TocParams, TocCheckParams = params, checkParams })
			TocParams.AddonDir = dir
			TocCheckParams.SkipNameCheck = false
			TocCheckParams.SkipInterfaceCheck = true

			if err := RunTocCheck(); err != nil {
				t.Errorf("Expected TOC check to pass, got %v", err)
			}
		})
	}
}
