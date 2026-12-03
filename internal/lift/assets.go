package lift

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// assetDirs are folders an app commonly reads at run time.
var assetDirs = []string{"assets", "templates", "static", "data", "locales", "i18n", "public", "resources", "share"}

// hostDirs are folders of the machine itself: a file there belongs to the host, so it cannot be
// embedded or shipped with the binary.
var hostDirs = []string{"/proc/", "/sys/", "/dev/", "/etc/", "/usr/", "/var/", "/run/"}

func isHostPath(path string) bool {
	for _, d := range hostDirs {
		if strings.HasPrefix(path, d) {
			return true
		}
	}
	return false
}

var runtimeRead = regexp.MustCompile("\\b(?:os\\.(?:ReadFile|Open|OpenFile|ReadDir)|ioutil\\.(?:ReadFile|ReadDir)|template\\.(?:ParseFiles|ParseGlob)|fs\\.ReadFile)\\(\\s*[\"`]([^\"`]+)[\"`]")

// AssetItems are the checklist's "assets" lines: files the Go sources read at run time from a
// fixed path, and the original's asset folders that no `//go:embed` names.
func AssetItems(repo string, sources []string) []Item {
	var items []Item
	var embedded strings.Builder
	for _, root := range sources {
		for _, file := range goFiles(root) {
			data, _ := os.ReadFile(file)
			text := string(data)
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(line, "//go:embed") {
					embedded.WriteString(line + "\n")
				}
			}
			for _, m := range runtimeRead.FindAllStringSubmatch(withoutComments(text), -1) {
				if isHostPath(m[1]) {
					continue
				}
				items = append(items, item("assets", Warn, fmt.Sprintf("%s reads `%s` at run time from the working directory: embed it with //go:embed or ship it with the binary", filepath.Base(file), m[1])))
			}
		}
	}
	for _, dir := range assetDirs {
		if st, err := os.Stat(filepath.Join(repo, dir)); err == nil && st.IsDir() && !strings.Contains(embedded.String(), dir) {
			items = append(items, item("assets", Warn, fmt.Sprintf("the original has `%s/` and no //go:embed names it: embed what the app reads, or ship it with the binary", dir)))
		}
	}
	if len(items) == 0 {
		items = append(items, item("assets", Pass, "no file read at run time from a fixed path, and no asset folder in the original"))
	}
	return items
}
