// Command wisp runs the empty server core with no modules compiled in and is also the
// module and build CLI. Settings are read from wisp.json and environment variables (see the
// launcher package). Add modules to the binary with wisp module add and wisp build.
package main

import "github.com/spa77k/wisp/launcher"

func main() { launcher.Main() }
