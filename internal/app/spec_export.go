package app

import "path/filepath"

// CasePreview is a case as `spec approve` shows it to the user (rust-anything's `CasePreview`).
type CasePreview struct {
	Name   string
	Args   []string
	Stdout []byte // nil: the case compares no stdout
}

// CasePreviews are the cases in dir, in name order.
func CasePreviews(dir string) ([]CasePreview, error) {
	specs, err := loadSpecs(dir)
	if err != nil {
		// No case at all is an empty spec, not an error; a case that does not read is.
		if matches, _ := filepath.Glob(filepath.Join(dir, "*.toml")); isDir(dir) && len(matches) == 0 {
			return []CasePreview{}, nil
		}
		return nil, err
	}
	out := []CasePreview{}
	for _, s := range specs {
		p := CasePreview{Name: s.name, Args: s.c.Args}
		if b, ok := s.texts["stdout"]; ok {
			p.Stdout = b
		}
		out = append(out, p)
	}
	return out, nil
}
