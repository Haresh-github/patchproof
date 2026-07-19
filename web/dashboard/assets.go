// Package assets embeds the PatchProof dashboard's static HTML, CSS, and
// JavaScript directly into the PatchProof binary. It contains no build
// process, no external dependencies, and no third-party frontend
// framework: the embedded files are hand-written vanilla HTML/CSS/JS.
package assets

import "embed"

// FS holds the dashboard's static assets (index.html, styles.css, app.js).
//
//go:embed index.html styles.css app.js
var FS embed.FS
