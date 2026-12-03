// Package port is the Go port of the string functions of PEAR's XML_Util, as the facade
// `xml_util_facade.php` offers them.
package port

import (
	"fmt"
	"regexp"
	"strings"

	"xml_util_go/goany"
)

// checkMode is the facade's own check: the HTML mode needs htmlentities()'s tables.
func checkMode(mode int64) error {
	if mode < 0 || mode > 2 {
		return fmt.Errorf("InvalidArgumentException: mode must be 0, 1 or 2, got %d", mode)
	}
	return nil
}

// xmlEntities is XML_UTIL_ENTITIES_XML; PHP's strtr replaces left to right and never rescans
// what it wrote, as strings.Replacer does.
var xmlEntities = strings.NewReplacer("&", "&amp;", ">", "&gt;", "<", "&lt;", "\"", "&quot;", "'", "&apos;")

// requiredEntities is XML_UTIL_ENTITIES_XML_REQUIRED.
var requiredEntities = strings.NewReplacer("&", "&amp;", "<", "&lt;", "\"", "&quot;")

var reverseXML = strings.NewReplacer("&amp;", "&", "&gt;", ">", "&lt;", "<", "&quot;", "\"", "&apos;", "'")

var reverseRequired = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&quot;", "\"")

// ReplaceEntities is `replace_entities` (xml_util_facade.php:19).
func ReplaceEntities(s string, mode int64) (string, error) {
	if err := checkMode(mode); err != nil {
		return "", err
	}
	switch mode {
	case 1:
		return xmlEntities.Replace(s), nil
	case 2:
		return requiredEntities.Replace(s), nil
	}
	return s, nil
}

// ReverseEntities is `reverse_entities` (xml_util_facade.php:26).
func ReverseEntities(s string, mode int64) (string, error) {
	if err := checkMode(mode); err != nil {
		return "", err
	}
	switch mode {
	case 1:
		return reverseXML.Replace(s), nil
	case 2:
		return reverseRequired.Replace(s), nil
	}
	return s, nil
}

// CreateEndElement is `create_end_element`.
func CreateEndElement(qname string) (string, error) {
	return "</" + qname + ">", nil
}

// CreateComment is `create_comment`.
func CreateComment(content string) (string, error) {
	return "<!-- " + content + " -->", nil
}

// CreateCdataSection is `create_cdata_section`: a `]]>` inside the data ends the section and
// starts another.
func CreateCdataSection(data string) (string, error) {
	return "<![CDATA[" + strings.ReplaceAll(data, "]]>", "]]]]><![CDATA[>") + "]]>", nil
}

// SplitQualifiedName is `split_qualified_name`: `ns:tag` is its namespace and local part (a third
// part after a second colon is dropped, as explode()[1] drops it); without a colon the namespace
// is the default one.
func SplitQualifiedName(qname string, defaultNs *string) (*goany.Map[*string], error) {
	out := goany.NewMap[*string]()
	if parts := strings.Split(qname, ":"); len(parts) > 1 {
		out.Set("namespace", &parts[0])
		out.Set("localPart", &parts[1])
		return out, nil
	}
	out.Set("namespace", defaultNs)
	out.Set("localPart", &qname)
	return out, nil
}

// An XML name: letters, digits, `_`, `-` and `.` in the ASCII sense PCRE's POSIX classes have
// without /u, with at most one `prefix:`.
var xmlName = regexp.MustCompile(`^([[:alpha:]_][[:alnum:]\-.]*:)?[[:alpha:]_]([[:alnum:]_\-.]+)?\z`)

// IsValidName is `is_valid_name`: XML_Util answers a PEAR_Error for a bad name, the facade false.
func IsValidName(name string) (bool, error) {
	if name == "" || !(name[0] == '_' || name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z') {
		return false, nil
	}
	return xmlName.MatchString(name), nil
}

// XmlDeclaration is `xml_declaration`: `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
// each value with its XML entities replaced.
func XmlDeclaration(version string, encoding *string, standalone *bool) (string, error) {
	attribute := func(name, value string) string {
		return " " + name + "=\"" + xmlEntities.Replace(value) + "\""
	}
	out := attribute("version", version)
	if encoding != nil {
		out += attribute("encoding", *encoding)
	}
	if standalone != nil {
		answer := "no"
		if *standalone {
			answer = "yes"
		}
		out += attribute("standalone", answer)
	}
	return "<?xml" + out + "?>", nil
}
