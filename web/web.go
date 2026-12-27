// Package web holds the page.
package web

import "embed"

//go:embed *.html *.js *.css *.woff2 *.txt *.png *.svg *.webmanifest
var Files embed.FS
