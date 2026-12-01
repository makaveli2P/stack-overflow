package tui

import "github.com/makaveli2p/stack-overflow/internal/server"

// batch16Fixtures are the screens of batch 16: before the turn comes, a
// player stores a pre-move with F (Check/Fold) or C (Call any). The room
// keeps the choice; the fixtures set it in Me.PreMove.
func batch16Fixtures() []Fixture {
	return []Fixture{fxPreMoveCallAny(), fxPreMoveCheckFold(), fxPreMoveShort(), fxPreMoveLongName()}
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
