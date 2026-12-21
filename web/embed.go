// Package web is the page, built by Vite into dist/ (npm run build) and embedded in the binary. A checkout that
// hasn't built it embeds only dist/.gitkeep, and the server says how to build it.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
