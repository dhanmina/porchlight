// Package web holds the page.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"strings"
)

//go:embed index.html *.js css/*.css *.woff2 *.txt *.png *.svg *.webmanifest
var Files embed.FS

// The page for other people is not in Files, because it has places to fill in.
var (
	//go:embed share/page.html
	sharePage string
	//go:embed share/gone.html
	goneForOthers string
	//go:embed share/style.css
	shareStyle string
	//go:embed share/live.js
	shareLive string

	SharePage = strings.NewReplacer("%STYLE%", shareStyle, "%LIVE%", shareLive).Replace(sharePage)
	GonePage  = strings.NewReplacer("%STYLE%", shareStyle, "%LIVE%", shareLive).Replace(goneForOthers)
)

// ShareScript is the only script that the browser may run on these two pages. The spaces around it count.
func ShareScript() string {
	_, rest, _ := strings.Cut(SharePage, "<script>")
	script, _, _ := strings.Cut(rest, "</script>")
	sum := sha256.Sum256([]byte(script))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}
