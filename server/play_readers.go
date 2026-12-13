package server

import "sync"

// A playReader decodes one serverbound play packet on the connection's reader goroutine.
// It must not touch game state: it hands the result to the game loop with s.post.
type playReader func(s *Server, p *Player, r *reader)

// playReaderNames are the packets read outside the core switch in readPlay, by packet name.
// Files register theirs from init with onPlay.
var playReaderNames = map[string]playReader{}

// onPlay registers the reader of a serverbound play packet.
func onPlay(name string, read playReader) { playReaderNames[name] = read }

var playReadersOnce [len(versions)]sync.Once
var playReadersByID [len(versions)]map[int32]playReader

// playReaders returns the registered readers by this version's packet ids.
func (v *version) playReaders() map[int32]playReader {
	i := v.packetIndex
	playReadersOnce[i].Do(func() {
		m := make(map[int32]playReader, len(playReaderNames))
		for name, read := range playReaderNames {
			if id, ok := v.packet.PlayServerbound[name]; ok {
				m[id] = read
			}
		}
		playReadersByID[i] = m
	})
	return playReadersByID[i]
}
