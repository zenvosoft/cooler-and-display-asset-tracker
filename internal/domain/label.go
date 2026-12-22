package domain

import "html/template"

// Barcode is the tag as a symbol for the label.
func (a Asset) Barcode() template.HTML { return Barcode(a.Tag) }
