package projects

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	nextShown    = 3
	skippedShown = 20
)

// plain keeps a folder's name from controlling the terminal.
func plain(text string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return '?'
		}
		return c
	}, text)
}

// Text is the list as `projects` prints it.
func (l *List) Text() string {
	var b strings.Builder
	if len(l.Projects) == 0 {
		b.WriteString("No projects found. A project is a folder with `.git` or a project file such as " +
			"`package.json`. `--depth N` looks deeper.\n")
	} else {
		l.rows(&b)
	}
	if len(l.Skipped) > 0 {
		b.WriteString("\nSkipped:\n")
		for i, s := range l.Skipped {
			if i == skippedShown {
				fmt.Fprintf(&b, "- %d more: `--json` has all of them.\n", len(l.Skipped)-i)
				break
			}
			fmt.Fprintf(&b, "- %s: %s\n", plain(s.Path), plain(s.Why))
		}
	}
	if !l.Complete {
		b.WriteString("\nThis is not everything: a limit left folders or projects out, named under Skipped.\n")
	}
	return b.String()
}

func (l *List) rows(b *strings.Builder) {
	fmt.Fprintf(b, "%s. No project code was run.\n\n", counted(len(l.Projects), "project"))
	same := map[string]int{}
	for _, p := range l.Projects {
		same[p.Name]++
	}
	names := make([]string, len(l.Projects))
	wide, speech := 0, 0
	for i, p := range l.Projects {
		names[i] = plain(p.Name)
		if same[p.Name] > 1 {
			names[i] = plain(p.Root)
		}
		wide = max(wide, utf8.RuneCountInString(names[i]))
		speech = max(speech, len(p.Language.DisplayName()))
	}
	for i, p := range l.Projects {
		line := fmt.Sprintf("%d ready, %d caution, %d blocked, %d keep", p.Units.Ready, p.Units.Caution, p.Units.Blocked, p.Units.Keep)
		if p.Ported > 0 {
			line += fmt.Sprintf(", %d ported", p.Ported)
		}
		if len(p.StartHere) > 0 {
			line += "; start with " + p.StartHere[0]
		}
		fmt.Fprintf(b, "%-*s  %-*s  %s\n", wide, names[i], speech, p.Language.DisplayName(), plain(line))
	}
	b.WriteString("\nNext:\n")
	for i, p := range l.Projects {
		if i == nextShown {
			fmt.Fprintf(b, "- %d more: `--json` has the next step of each.\n", len(l.Projects)-i)
			break
		}
		fmt.Fprintf(b, "- %s: %s\n", names[i], plain(p.Next))
	}
	b.WriteString("\nThe counts say what looks portable, not what is slow: only a measured run says that.\n")
}
