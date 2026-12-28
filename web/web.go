// Package web holds the page.
package web

import "embed"

//go:embed index.html *.js css/*.css *.woff2 *.txt *.png *.svg *.webmanifest
var Files embed.FS

// SharePage is the page for other people. It is not in Files, because it has places to fill in.
//
//go:embed share/page.html
var SharePage string
