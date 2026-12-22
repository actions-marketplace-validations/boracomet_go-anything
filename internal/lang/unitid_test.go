package lang

import "testing"

func TestAFileBesideTheOnlyPackageHasItsFolderAsUnit(t *testing.T) {
	original := Package{Name: "jdk", Dir: "original", SrcRoot: "original/src/main/java"}
	for file, want := range map[string]string{
		"original/src/main/java/com/A.java": "original/src/main/java/com/",
		"original/tools/B.java":             "original/tools/",
		"Cli.java":                          "Cli.java", // as long as the package's folder: this was a panic
		"tools/Cli.java":                    "tools/",
		"originals/Cli.java":                "originals/",
	} {
		if got := UnitID(original, file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
