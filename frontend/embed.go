// Package frontend exposes the static build of the Perchline SPA. The real build is
// committed (frontend/dist) so a fresh checkout builds and serves the UI with a
// plain `go build`. Regenerate it with `npm run build` in frontend/.
package frontend

import "embed"

// Dist contains the built SPA: an index.html plus hashed assets under
// dist/assets/.
//
//go:embed dist
var Dist embed.FS
