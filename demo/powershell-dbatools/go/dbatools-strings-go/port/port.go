// Package port is the Go port of three string helpers of dbatools (private/functions,
// MIT, https://github.com/dataplat/dbatools): Convert-ByteToHexString,
// Convert-DbVersionToSqlVersion and Convert-DbaTimelineStatusColor.
package port

import (
	"fmt"
	"strings"
	"unicode"

	"dbatools_strings_go/goany"
)

// ConvertByteToHexString is the port of `Convert-ByteToHexString`: "0x" and two upper-case
// hex digits per byte. `$null | ForEach-Object` runs once with `$_` null, and `"{0:X}" -f $null`
// is empty, padded to "00": no argument gives "0x00", an empty array "0x". The wrapper's
// `[byte[]]` refuses values outside 0..255 before Go is called.
func ConvertByteToHexString(inputObject *[]int64) (goany.Value, error) {
	if inputObject == nil {
		return goany.Str("0x00"), nil
	}
	var b strings.Builder
	b.WriteString("0x")
	for _, v := range *inputObject {
		fmt.Fprintf(&b, "%02X", v)
	}
	return goany.Str(b.String()), nil
}

// versions is the switch of `Convert-DbVersionToSqlVersion`. The switch compares the string it
// was given with each number written as a string, so "0869" and " 869" are not 869.
var versions = map[string]string{
	"869": "SQL Server 2017",
	"856": "SQL Server vNext CTP1",
	"852": "SQL Server 2016",
	"829": "SQL Server 2016 Prerelease",
	"782": "SQL Server 2014",
	"706": "SQL Server 2012",
	"684": "SQL Server 2012 CTP1",
	"661": "SQL Server 2008 R2",
	"660": "SQL Server 2008 R2",
	"655": "SQL Server 2008 SP2+",
	"612": "SQL Server 2005",
	"611": "SQL Server 2005",
	"539": "SQL Server 2000",
	"515": "SQL Server 7.0",
	"408": "SQL Server 6.5",
}

// ConvertDbVersionToSqlVersion is the port of `Convert-DbVersionToSqlVersion`: the product of
// an internal database version, else the text it was given.
func ConvertDbVersionToSqlVersion(dbversion string) (goany.Value, error) {
	if name, ok := versions[dbversion]; ok {
		return goany.Str(name), nil
	}
	return goany.Str(dbversion), nil
}

// fold upper-cases one character as .NET's invariant culture does, which the switch's
// case-insensitive comparison uses: ı and ſ stay themselves (Go would make them I and S).
func fold(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c == 0x131 || c == 0x17f {
			b.WriteRune(c)
			continue
		}
		b.WriteRune(unicode.ToUpper(c))
	}
	return b.String()
}

var colors = []struct{ status, color string }{
	{"Failed", "#FF3D3D"},
	{"Succeeded", "#36B300"},
	{"Retry", "#FFFF00"},
	{"Canceled", "#C2C2C2"},
	{"In Progress", "#00CCFF"},
}

// ConvertDbaTimelineStatusColor is the port of `Convert-DbaTimelineStatusColor`: the colour of a
// job status, compared without case, else magenta.
func ConvertDbaTimelineStatusColor(status string) (goany.Value, error) {
	for _, c := range colors {
		if fold(status) == fold(c.status) {
			return goany.Str(c.color), nil
		}
	}
	return goany.Str("#FF00CC"), nil
}
