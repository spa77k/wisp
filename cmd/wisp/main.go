// Command wisp runs the server with the bundled modules and is also the module/build CLI.
// Settings are read from wisp.json and environment variables (see the launcher package).
package main

import (
	_ "github.com/spa77k/wisp/games/spleef"
	"github.com/spa77k/wisp/launcher"
	_ "github.com/spa77k/wisp/modules/blockupdate"
	_ "github.com/spa77k/wisp/modules/worldsave"
)

func main() { launcher.Main() }
