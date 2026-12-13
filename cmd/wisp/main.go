// Command wisp runs the server with the bundled example modules.
// Settings are read from environment variables (see the launcher package).
package main

import (
	_ "github.com/spa77k/wisp/games/spleef"
	"github.com/spa77k/wisp/launcher"
)

func main() { launcher.Main() }
