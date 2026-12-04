package botdesktop

import "embed"

// Locales contains the embedded translation files for the Bot desktop module.
//
//go:embed locales/*.yml
var Locales embed.FS
