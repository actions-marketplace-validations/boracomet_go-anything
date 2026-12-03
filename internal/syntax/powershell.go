package syntax

import (
	powershell "github.com/airbus-cert/tree-sitter-powershell/bindings/go"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// PowerShell is the tree-sitter grammar of PowerShell scripts and modules (`.ps1`, `.psm1`).
const PowerShell Grammar = "powershell"

func init() {
	Register(PowerShell, func() *sitter.Language { return sitter.NewLanguage(powershell.Language()) })
}
