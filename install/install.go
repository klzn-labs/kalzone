package install

import "embed"

//go:embed all:stack
var Stack embed.FS

//go:embed all:secrets
var SecretTemplates embed.FS
