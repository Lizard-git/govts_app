// Package assets holds the binary resources embedded into Sonoryx binaries,
// kept apart from the code that uses them. go:embed only reads files below
// the embedding package, so the embedding lives here.
package assets

import "embed"

// VoicePrompts holds the announcement clips, voiceprompts/<name>.srxp (see
// internal/voiceprompts/clipfile for the layout and the names).
//
//go:embed voiceprompts/*.srxp
var VoicePrompts embed.FS
