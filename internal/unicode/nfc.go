// Package unicode normaliza rutas sin introducir separadores de texto.
package unicode

import (
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// NFC devuelve la forma canónica que usa String.normalize("NFC").
// x/text aplica además Stream-Safe Text y puede insertar U+034F. Se rehace
// esa secuencia excepcional sin modificar los U+034F presentes en la ruta.
func NFC(s string) string {
	normalized := norm.NFC.String(s)
	if strings.Count(normalized, norm.GraphemeJoiner) == strings.Count(s, norm.GraphemeJoiner) {
		return normalized
	}

	type character struct {
		value rune
		class uint8
	}
	var decomposed []character
	for _, r := range s {
		for _, d := range norm.NFD.String(string(r)) {
			decomposed = append(decomposed, character{d, norm.NFD.PropertiesString(string(d)).CCC()})
		}
	}
	for i := 0; i < len(decomposed); {
		if decomposed[i].class == 0 {
			i++
			continue
		}
		end := i + 1
		for end < len(decomposed) && decomposed[end].class != 0 {
			end++
		}
		slices.SortStableFunc(decomposed[i:end], func(a, b character) int {
			return int(a.class) - int(b.class)
		})
		i = end
	}

	composed := make([]rune, 0, len(decomposed))
	starter := -1
	var previousClass uint8
	for _, c := range decomposed {
		if starter >= 0 && (previousClass == 0 || previousClass < c.class) {
			pair := []rune(norm.NFC.String(string([]rune{composed[starter], c.value})))
			if len(pair) == 1 {
				composed[starter] = pair[0]
				continue
			}
		}
		if c.class == 0 {
			starter = len(composed)
		}
		composed = append(composed, c.value)
		previousClass = c.class
	}
	return string(composed)
}
