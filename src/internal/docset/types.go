package docset

import "strings"

// typeAliases maps Dash's short type identifiers to display names.
var typeAliases = map[string]string{
	"func": "Function", "function": "Function", "tdef": "Type", "typedef": "Type",
	"clm": "Method", "instm": "Method", "intfm": "Method", "intfcm": "Method", "method": "Method",
	"cl": "Class", "class": "Class", "struct": "Struct", "enum": "Enum", "intf": "Interface",
	"const": "Constant", "macro": "Macro", "var": "Variable", "prop": "Property", "attribute": "Attribute",
	"cat": "Category", "ns": "Namespace", "pkg": "Package", "mod": "Module", "exc": "Exception",
	"guide": "Guide", "sec": "Section", "cmd": "Command", "opt": "Option", "env": "Environment",
	"field": "Field", "event": "Event", "ctor": "Constructor", "type": "Type",
}

// NormalizeType converts Dash type identifiers to their canonical display name.
func NormalizeType(t string) string {
	if full, ok := typeAliases[strings.ToLower(t)]; ok {
		return full
	}
	return t
}
