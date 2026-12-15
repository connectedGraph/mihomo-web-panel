package web

import "embed"

// DistFS embeds the built frontend assets under web/dist.
//
//go:embed all:dist
var DistFS embed.FS
