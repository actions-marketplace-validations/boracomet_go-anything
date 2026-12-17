package skills

import "embed"

//go:embed go-anything
var embedded embed.FS

//go:embed */SKILL.md
var catalogEmbedded embed.FS
