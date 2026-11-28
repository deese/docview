package main

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Palette. Adaptive colors pick the light or dark value from the terminal
// background.
var (
	colorAccent  = lipgloss.AdaptiveColor{Light: "#5b4bd6", Dark: "#a99bff"}
	colorMuted   = lipgloss.AdaptiveColor{Light: "#7a7a85", Dark: "#7f7f8c"}
	colorBorder  = lipgloss.AdaptiveColor{Light: "#c8c8d0", Dark: "#3c3c46"}
	colorSelBg   = lipgloss.AdaptiveColor{Light: "#e6e2ff", Dark: "#2e2a4a"}
	colorText    = lipgloss.AdaptiveColor{Light: "#1d1d22", Dark: "#e4e4ea"}
	colorError   = lipgloss.AdaptiveColor{Light: "#c0263a", Dark: "#ff6b7d"}
	colorOK      = lipgloss.AdaptiveColor{Light: "#1d8a4c", Dark: "#5fd39a"}
	colorMatchBg = lipgloss.AdaptiveColor{Light: "#ffe28a", Dark: "#6b5a12"}
	colorMatchFg = lipgloss.AdaptiveColor{Light: "#1d1d22", Dark: "#fff4c2"}
	colorCurBg   = lipgloss.AdaptiveColor{Light: "#ffb347", Dark: "#d9822b"}
)

var (
	styleTitle    = lipgloss.NewStyle().Bold(true).Foreground(colorAccent)
	styleMuted    = lipgloss.NewStyle().Foreground(colorMuted)
	styleText     = lipgloss.NewStyle().Foreground(colorText)
	styleSelected = lipgloss.NewStyle().Background(colorSelBg).Foreground(colorText).Bold(true)
	styleError    = lipgloss.NewStyle().Foreground(colorError)
	styleOK       = lipgloss.NewStyle().Foreground(colorOK)
	styleKey      = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleMatch    = lipgloss.NewStyle().Background(colorMatchBg).Foreground(colorMatchFg)
	styleCurMatch = lipgloss.NewStyle().Background(colorCurBg).Foreground(lipgloss.Color("#1d1d22")).Bold(true)

	stylePane = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder)
	stylePaneFocused = stylePane.BorderForeground(colorAccent)
)

// typeBadge is a one-letter colored tag for a symbol type, in the colors of
// the Dash type icons the desktop app uses.
func typeBadge(typ string) string {
	letter := "?"
	if typ != "" {
		letter = strings.ToUpper(typ[:1])
	}
	fill, ok := typeColors[strings.ToLower(typ)]
	if !ok {
		fill = "#9a9aa6"
	}
	fg := "#1b1b1f"
	if luminance(fill) < 0.35 {
		fg = "#f4f4f6"
	}
	return lipgloss.NewStyle().
		Background(lipgloss.Color(fill)).
		Foreground(lipgloss.Color(fg)).
		Bold(true).
		Render(" " + letter + " ")
}

// luminance is the relative brightness (0..1) of a "#rrggbb" color.
func luminance(hex string) float64 {
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		return 1
	}
	r, g, b := float64(v>>16&0xff), float64(v>>8&0xff), float64(v&0xff)
	return (0.2126*r + 0.7152*g + 0.0722*b) / 255
}

// typeColors maps a lowercase symbol type to the fill color of its Dash icon.
// TODO: this duplicates the fill colors of frontend/src/typeColors.ts; both
// could be generated from one source.
var typeColors = map[string]string{
	"abbreviation": "#a87fd2", "alias": "#6d7ce5", "annotation": "#6d7ce5", "attribute": "#e56daa",
	"axiom": "#6d7ce5", "binding": "#9fc6b2", "block": "#c6ae9f", "bookmark": "#cf760d",
	"builtin": "#c6ae9f", "callback": "#b1bfd3", "category": "#e9c6aa", "class": "#bfb1d1",
	"collection": "#e9dcaa", "column": "#e9aac5", "command": "#b1ccd3", "component": "#e9aac5",
	"constant": "#8bbaa2", "constructor": "#b0a091", "conversion": "#b6d3b1", "data source": "#976d92",
	"database": "#c9c189", "decorator": "#976d92", "define": "#dea3a4", "delegate": "#796d97",
	"device": "#976d92", "diagram": "#976d92", "directive": "#c9c189", "element": "#de97d7",
	"entry": "#9c97de", "enumeration": "#deab97", "environment": "#9c97de", "error": "#c2610d",
	"event": "#91cccf", "exception": "#c13c55", "expression": "#3cc1a8", "extension": "#3c43c1",
	"field": "#cf7db1", "file": "#deb897", "filter": "#cf7db1", "flag": "#cf7db1",
	"foreign key": "#cf7db1", "framework": "#deb897", "function": "#9fc6b2", "global": "#ce9092",
	"glossary": "#ba90ce", "guide": "#9372ec", "handler": "#cf760d", "helper": "#cfcd0d",
	"hook": "#cf760d", "index": "#d3b1b2", "indirection": "#c6d3b1", "inductive": "#c6d3b1",
	"instance": "#c3a280", "instruction": "#d3b1b2", "interface": "#beb1d3", "iterator": "#c6d3b1",
	"keyword": "#b7a18a", "kind": "#b7b08a", "lemma": "#d185d6", "library": "#d6ab85",
	"literal": "#85d69d", "macro": "#dea3a4", "member": "#ce89c8", "message": "#89ce8f",
	"method": "#899ece", "mixin": "#89c9ce", "modifier": "#cf8f95", "module": "#deb897",
	"namespace": "#deb897", "newsnippet": "#ffaeae", "node": "#dea697", "notation": "#dea697",
	"object": "#bb92a7", "operator": "#bbaf92", "option": "#92b9bb", "package": "#deb897",
	"parameter": "#bdbf9d", "pattern": "#bdbf9d", "pipe": "#bdbf9d", "plugin": "#deb897",
	"procedure": "#b0a091", "projection": "#b0a091", "property": "#899ece", "protocol": "#bfb1d1",
	"provider": "#bdbf9d", "provisioner": "#b0a091", "query": "#9fa1a5", "record": "#cf760d",
	"reference": "#cf760d", "register": "#cf760d", "relationship": "#cf760d", "report": "#cf760d",
	"request": "#cf760d", "resource": "#cf760d", "role": "#cf760d", "sample": "#4b76b9",
	"schema": "#a1abc4", "script": "#e0a685", "section": "#b3b3b3", "sender": "#716594",
	"service": "#a1abc4", "setting": "#e0c685", "shortcut": "#716594", "signature": "#a1abc4",
	"special form": "#cf7db1", "state": "#a1abc4", "statement": "#a1abc4", "structure": "#b7c4a1",
	"style": "#e0c685", "subroutine": "#e0c685", "syntax": "#e0a685", "table": "#ad9ec9",
	"tactic": "#e9dfaa", "tag": "#ad9ec9", "template": "#e9dfaa", "test": "#e9dfaa",
	"trait": "#ad9ec9", "trigger": "#e9dfaa", "type": "#e9c6aa", "union": "#c5a2a9",
	"unknown": "#414141", "value": "#b6a08a", "variable": "#ba8ba3", "variant": "#b6a08a",
	"view": "#8b98ba", "widget": "#7b95c3", "word": "#7b95c3",
}
