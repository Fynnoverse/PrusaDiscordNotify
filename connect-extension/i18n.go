package main

import (
	"embed"
	"encoding/json"
	"strings"
)

// The language files of PrusaDiscordNotify, copied from ../lang.
//
//go:embed lang/*.json
var langFiles embed.FS

// texts is one language's strings, with English behind every missing key.
type texts struct {
	strings  map[string]string
	fallback map[string]string
}

func loadTexts(language string) texts {
	return texts{strings: loadLang(language), fallback: loadLang("en")}
}

func loadLang(language string) map[string]string {
	raw, err := langFiles.ReadFile("lang/" + strings.ToLower(language) + ".json")
	if err != nil {
		return map[string]string{}
	}
	parsed := map[string]string{}
	if json.Unmarshal(raw, &parsed) != nil {
		return map[string]string{}
	}
	return parsed
}

// T is the text of key, the English one when the language lacks it, and the
// key itself when English lacks it too.
func (t texts) T(key string) string {
	if value, ok := t.strings[key]; ok {
		return value
	}
	if value, ok := t.fallback[key]; ok {
		return value
	}
	return key
}

// colorOf is the embed colour of a printer state, as in Colors.cs.
func colorOf(state string) int {
	switch state {
	case "IDLE":
		return 0x3498DB
	case "BUSY":
		return 0x95A5A6
	case "PRINTING":
		return 0xF1C40F
	case "PAUSED":
		return 0x3498DB
	case "FINISHED":
		return 0x2ECC71
	case "STOPPED":
		return 0x9B59B6
	case "ERROR":
		return 0xE74C3C
	case "ATTENTION":
		return 0xE67E22
	case "READY":
		return 0x5DADE2
	default:
		return 0x95A5A6
	}
}
