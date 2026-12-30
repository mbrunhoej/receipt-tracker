package main

import (
	"net/http"
	"slices"
)

// defaultContentType is what every file is stored and downloaded as, whatever its real type.
const defaultContentType = "application/octet-stream"

// storableTypes are the types http.DetectContentType recognises that a receipt can have. SVG and
// HTML must stay out, because they can hold scripts.
var storableTypes = []string{
	"application/pdf", "image/gif", "image/jpeg", "image/png", "image/webp",
}

// heicType is what a file with one of the heifBrands is stored as.
const heicType = "image/heic"

// heifBrands are the brands of the photos iPhones take, which Go does not recognise.
var heifBrands = []string{"heic", "heix", "heif", "mif1"}

// detectType tells the type of a file from its first bytes, because the name and the type a client
// sends can be anything. It returns false for a type that may not be stored.
func detectType(content []byte) (string, bool) {
	if len(content) >= 12 && string(content[4:8]) == "ftyp" &&
		slices.Contains(heifBrands, string(content[8:12])) {
		return heicType, true
	}
	detected := http.DetectContentType(content)
	return detected, slices.Contains(storableTypes, detected)
}
