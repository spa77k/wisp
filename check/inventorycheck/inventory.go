// Package inventorycheck is a check module for items, inventories and menus: it gives
// players items, opens a storage menu they can move items in and out of, and opens a menu
// that only reports clicks. check/inventory/check.js uses it through mineflayer.
//
// Commands (players need to be operators to use them):
//
//	/inv give <item> [count]   put items in the player's inventory
//	/inv storage               open the shared chest-like menu
//	/inv menu                  open a menu that only reports clicks
//	/inv fancy                 give an item with every data component set
//	/inv cooldown <item>       show an item cooldown
//	/inv items                 say what the player's inventory holds
package inventorycheck

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spa77k/wisp/server"
)

func init() {
	server.RegisterModule("inventorycheck", func() server.Module { return New() })
}

// Check is the module.
type Check struct {
	s     *server.Server
	chest *server.Menu
}

// New returns the module.
func New() *Check { return &Check{} }

// Name returns the module name.
func (c *Check) Name() string { return "inventorycheck" }

// Init builds the floor and registers the command.
func (c *Check) Init(s *server.Server) error {
	c.s = s
	s.World().SetSpawn(server.Location{X: 0.5, Y: 65, Z: 0.5})
	s.World().Fill(-8, 64, -8, 7, 64, 7, server.MustBlock("stone"))
	return s.RegisterCommand(server.Command{
		Name:        "inv",
		Usage:       "<give <item> [count]|storage|menu|cooldown <item>|items>",
		Description: "Item and menu check helpers",
		Run:         c.run,
	})
}

func (c *Check) run(ctx *server.CommandContext) error {
	p := ctx.Sender.Player()
	if p == nil {
		return server.ErrUsage
	}
	if len(ctx.Args) == 0 {
		return server.ErrUsage
	}
	switch ctx.Args[0] {
	case "give":
		if len(ctx.Args) < 2 {
			return server.ErrUsage
		}
		count := 1
		if len(ctx.Args) > 2 {
			n, err := strconv.Atoi(ctx.Args[2])
			if err != nil {
				return server.ErrUsage
			}
			count = n
		}
		item, ok := server.Item(ctx.Args[1])
		if !ok {
			return server.Fail(server.Text("unknown item " + ctx.Args[1]))
		}
		p.Inventory().Add(server.ItemStack{Type: item, Count: count})
		ctx.Reply(server.Text("gave " + ctx.Args[1]))
	case "storage":
		if c.chest == nil || len(c.chest.Viewers()) == 0 {
			c.chest = &server.Menu{
				Title:   server.Text("Check Chest"),
				Rows:    1,
				Storage: true,
				Items:   make([]server.ItemStack, 9),
				OnChange: func(p *server.Player, slot int, before, after server.ItemStack) {
					c.s.Broadcast(server.Text(fmt.Sprintf("changed %d %d->%d", slot, before.Count, after.Count)))
				},
			}
			c.chest.Items[0] = server.NewItem("stone", 10)
			c.chest.Items[1] = server.NewItem("diamond", 3)
			c.chest.Items[8] = server.NewItem("ender_pearl", 16)
		}
		p.OpenMenu(c.chest)
	case "fancy":
		stack := server.NewItem("diamond_sword", 1)
		stack.Name = server.Text("Check Sword")
		stack.Lore = []server.Component{server.Text("a line of lore")}
		glint := true
		stack.Glint = &glint
		stack.Enchants = map[string]int{"sharpness": 5}
		stack.Unbreakable = true
		stack.HideTooltip = true
		stack.Model = "spa77:rifle"
		stack.Color = 0xff8800
		stack.MaxStack = 8
		stack.Attributes = []server.AttributeModifier{
			{Attribute: "attack_damage", ID: "inventorycheck:gun", Amount: 3.5, Operation: "add_value", Slot: "mainhand"},
		}
		p.Inventory().Add(stack)
		ctx.Reply(server.Text("gave fancy"))
	case "menu":
		m := &server.Menu{Title: server.Text("Check Menu"), Rows: 1}
		m.Items = make([]server.ItemStack, 9)
		m.Items[0] = server.NewItem("stone", 1)
		m.Items[1] = server.NewItem("diamond", 1)
		m.OnClick = func(p *server.Player, cl server.MenuClick) {
			p.SendMessage(server.Text(fmt.Sprintf("clicked %d type %d", cl.Slot, int(cl.Type))))
		}
		p.OpenMenu(m)
	case "cooldown":
		if len(ctx.Args) < 2 {
			return server.ErrUsage
		}
		item, ok := server.Item(ctx.Args[1])
		if !ok {
			return server.Fail(server.Text("unknown item " + ctx.Args[1]))
		}
		p.SetItemCooldown(item, 100)
		ctx.Reply(server.Text("cooldown " + ctx.Args[1]))
	case "items":
		inv := p.Inventory()
		var b strings.Builder
		for slot := 0; slot < server.InventorySize; slot++ {
			if s := inv.Item(slot); !s.IsEmpty() {
				fmt.Fprintf(&b, "%d:%s x%d ", slot, s.Type.Name(), s.Count)
			}
		}
		ctx.Reply(server.Text("items " + strings.TrimSpace(b.String())))
	default:
		return server.ErrUsage
	}
	return nil
}
