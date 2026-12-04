// Package drive9cap describes the companion interface used by ti.
package drive9cap

import (
	"slices"
	"strings"
	"unicode"
)

// The standalone installers carry this list inline; installer tests check parity.
const LayerCommands = "create ls inspect fork merge rm"

func HasToken(help, token string) bool {
	return slices.Contains(strings.FieldsFunc(help, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("<>|", r)
	}), token)
}

func MissingLayerCommand(help string) string {
	for _, command := range strings.Fields(LayerCommands) {
		if !HasToken(help, command) {
			return command
		}
	}
	return ""
}

func SupportsLayerMount(help string) bool {
	return HasToken(help, "-layer") || HasToken(help, "--layer")
}
