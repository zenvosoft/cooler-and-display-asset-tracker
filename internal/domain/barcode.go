package domain

import (
	"fmt"
	"html"
	"html/template"
	"strings"
)

// code39 holds nine elements for each sign, bar and space in turn, starting
// with a bar. A set bit is a wide element. Every sign has three of them.
var code39 = map[rune]uint16{
	'0': 0x034, '1': 0x121, '2': 0x061, '3': 0x160, '4': 0x031, '5': 0x130, '6': 0x070, '7': 0x025, '8': 0x124, '9': 0x064,
	'A': 0x109, 'B': 0x049, 'C': 0x148, 'D': 0x019, 'E': 0x118, 'F': 0x058, 'G': 0x00D, 'H': 0x10C, 'I': 0x04C, 'J': 0x01C,
	'K': 0x103, 'L': 0x043, 'M': 0x142, 'N': 0x013, 'O': 0x112, 'P': 0x052, 'Q': 0x007, 'R': 0x106, 'S': 0x046, 'T': 0x016,
	'U': 0x181, 'V': 0x0C1, 'W': 0x1C0, 'X': 0x091, 'Y': 0x190, 'Z': 0x0D0, '-': 0x085, '*': 0x094,
}

// Barcode draws a tag as a Code 39 symbol. Wide elements are three times as
// wide as narrow ones, and ten narrow widths stay empty on both sides.
func Barcode(tag string) template.HTML {
	var bars strings.Builder
	x := 10
	for _, sign := range "*" + CleanTag(tag) + "*" {
		bits, ok := code39[sign]
		if !ok {
			return ""
		}
		for i := 8; i >= 0; i-- {
			width := 1
			if bits>>i&1 == 1 {
				width = 3
			}
			if i%2 == 0 {
				fmt.Fprintf(&bars, "M%d 0h%dv40h-%dz", x, width, width)
			}
			x += width
		}
		x++ // narrow gap between two signs
	}
	return template.HTML(fmt.Sprintf(`<svg class="barcode" viewBox="0 0 %d 40" preserveAspectRatio="none" role="img" aria-label="Barcode %s"><path d="%s"/></svg>`, x+9, html.EscapeString(tag), bars.String()))
}
