package server

// A Module adds gameplay to the server. Register modules with Server.Use before Run.
//
// The server calls a module only through the optional interfaces below, always from the
// game loop goroutine (20 ticks per second). Every method of Server, World and Player must be
// called from that goroutine too, that is, from inside these callbacks or a command's Run.
type Module interface {
	Name() string
}

// Initializer is called once before the server starts listening.
// It is the place to build the world and register commands.
type Initializer interface {
	Init(s *Server) error
}

// JoinHandler is called after a player has spawned and everyone has been told.
type JoinHandler interface {
	OnJoin(p *Player)
}

// QuitHandler is called after a player has left.
type QuitHandler interface {
	OnQuit(p *Player)
}

// MoveHandler is called after a player's position or rotation has changed.
// If it teleports the player, the move is not passed on to other players.
type MoveHandler interface {
	OnMove(p *Player)
}

// DigHandler is called when a player starts, cancels or finishes breaking a block.
// Nothing changes unless a handler changes the world; the digging player is then sent the
// block's current state, which undoes any break the client predicted.
type DigHandler interface {
	OnDig(p *Player, d Dig)
}

// ChatHandler is called for each chat message before it is broadcast.
// Returning true marks the message as handled, and it is not broadcast.
type ChatHandler interface {
	OnChat(p *Player, message string) bool
}

// PrivateMessageHandler is called for each recipient of /msg (/tell, /w) before the message
// is delivered. from is nil when the console or RCON sends it. Returning true blocks the
// message to that recipient; the handler tells the sender why.
type PrivateMessageHandler interface {
	OnPrivateMessage(from *Player, to *Player, message string) bool
}

// TickHandler is called once per tick, after the tick's player events.
type TickHandler interface {
	OnTick(tick int64)
}

// StopHandler is called when the server is stopping, before players are disconnected.
type StopHandler interface {
	OnStop()
}

// DigStatus is the stage of breaking a block.
type DigStatus int32

const (
	DigStarted   DigStatus = 0
	DigCancelled DigStatus = 1
	DigFinished  DigStatus = 2
)

// Dig describes a block-breaking action.
type Dig struct {
	X, Y, Z int
	Status  DigStatus
	Face    int8
}
