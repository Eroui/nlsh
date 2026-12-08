// Package shell embeds interactive shell integration scripts for nlsh.
package shell

import _ "embed"

// ZshScript is the interactive zsh widget script.
//
//go:embed nlsh.zsh
var ZshScript string
