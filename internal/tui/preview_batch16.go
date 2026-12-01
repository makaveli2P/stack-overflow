package tui

import (
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
	"github.com/makaveli2p/stack-overflow/internal/server"
)

// batch16Fixtures are the screens of batch 16: before the turn comes, a
// player stores a pre-move with F (Check/Fold) or C (Call any). The room
// keeps the choice; the fixtures set it in Me.PreMove. The "playing"
// fixtures show the pre-move delay: the turn came, and the room plays the
// pre-move about 1 second later.
func batch16Fixtures() []Fixture {
	return []Fixture{fxPreMoveCallAny(), fxPreMoveCheckFold(), fxPreMoveShort(), fxPreMoveLongName(),
		fxPreMovePlayingCallAny(), fxPreMovePlayingCheckFold(), fxPreMovePlayingShort()}
}

// preMoveSnap is the 6-seat flop where Priya must act, with the pre-move
// k stored for Devon.
func preMoveSnap(k server.PreMove) server.Snapshot {
	s := sixFlopWaiting().Snap
	s.Table.Seats = append(s.Table.Seats[:0:0], s.Table.Seats...)
	s.Me.PreMove = k
	return s
}

// fxPreMoveCallAny: Devon stored Call any. Marta bet 80, so a call costs 80.
func fxPreMoveCallAny() Fixture {
	return Fixture{Name: "pre-move call any, flop", Snap: preMoveSnap(server.PreMoveCallAny)}
}

// fxPreMoveCheckFold: Devon stored Check/Fold.
func fxPreMoveCheckFold() Fixture {
	return Fixture{Name: "pre-move check/fold, flop", Snap: preMoveSnap(server.PreMoveCheckFold)}
}

// fxPreMoveShort: Devon has 50 chips, less than the bet. Call any puts Devon
// all-in.
func fxPreMoveShort() Fixture {
	s := preMoveSnap(server.PreMoveCallAny)
	s.Table.Seats[2].Stack = 50
	return Fixture{Name: "pre-move call any, short stack", Snap: s}
}

// fxPreMoveLongName: the player to act has a name of the full 12 runes.
func fxPreMoveLongName() Fixture {
	s := preMoveSnap(server.PreMoveCallAny)
	s.Table.Seats[0].Name = "Maximilianus"
	return Fixture{Name: "pre-move call any, long name", Snap: s}
}

// preMovePlayingSnap is the 6-seat flop where the turn came to Devon, who
// stored the pre-move k. The room waits to play it (the pre-move delay):
// Legal is set, the turn clock runs and Me.PreMove still shows k.
func preMovePlayingSnap(k server.PreMove) server.Snapshot {
	s := preMoveSnap(k)
	clockOn(&s, s.Table.MySeat, 30*time.Second)
	s.Table.Legal = &engine.Legal{Fold: true, Call: true, CallAmount: 80, Raise: true, MinTo: 160, MaxTo: 1460, AllIn: true, AllInTo: 1460}
	return s
}

// fxPreMovePlayingCallAny: the turn came to Devon with Call any stored.
func fxPreMovePlayingCallAny() Fixture {
	return Fixture{Name: "pre-move call any, playing", Snap: preMovePlayingSnap(server.PreMoveCallAny)}
}

// fxPreMovePlayingCheckFold: the turn came to Devon with Check/Fold stored.
func fxPreMovePlayingCheckFold() Fixture {
	return Fixture{Name: "pre-move check/fold, playing", Snap: preMovePlayingSnap(server.PreMoveCheckFold)}
}

// fxPreMovePlayingShort: Devon has 50 chips, so the call is the all-in.
// The bar has fewer buttons.
func fxPreMovePlayingShort() Fixture {
	s := preMovePlayingSnap(server.PreMoveCallAny)
	s.Table.Seats[2].Stack = 50
	s.Table.Legal = &engine.Legal{Fold: true, Call: true, CallAmount: 50, AllIn: true, AllInTo: 50}
	return Fixture{Name: "pre-move call any, playing, short stack", Snap: s}
}
