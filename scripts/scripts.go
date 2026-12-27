// Package scripts holds the small programs that run on other devices.
package scripts

import _ "embed"

// Report sends the numbers of a Linux server to Porchlight.
//
//go:embed report.sh
var Report string

// Watch tells the owner when Porchlight itself stops.
//
//go:embed watch.sh
var Watch string
