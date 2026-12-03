package apphttp

import (
	"path/filepath"

	"github.com/boracomet/go-anything/internal/app"
)

// UnrecordedExamples are the curl lines in a server's docs that no recorded case sends, each as
// `METHOD path`, in the order the docs give them (rust-anything's `http::unrecorded_examples`,
// for `app drift`).
func UnrecordedExamples(repo string) ([]string, error) {
	specs, err := loadSpecs(filepath.Join(app.Dir(repo), Dir))
	if err != nil {
		return nil, err
	}
	recorded := map[string]bool{}
	for _, s := range specs {
		recorded[s.req.key()] = true
	}
	seen := map[string]bool{}
	out := []string{}
	app.ScanExamples(repo, func(line, docDir string) {
		req, ok := parseCurl(line, repo, docDir)
		if !ok {
			return
		}
		k := req.key()
		if recorded[k] || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, req.Method+" "+req.Path)
	})
	return out, nil
}
