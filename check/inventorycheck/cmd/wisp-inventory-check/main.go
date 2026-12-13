// Command wisp-inventory-check runs the server with the inventory check module, for
// check/inventory/check.js.
package main

import (
	_ "github.com/spa77k/wisp/check/inventorycheck"
	"github.com/spa77k/wisp/launcher"
)

func main() { launcher.Main() }
