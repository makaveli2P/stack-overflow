package server

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch 16: a player in the hand stores a pre-move before the turn comes
// (Session.SetPreMove). The room plays it at the start of the turn.
//
// All tests here use 3 players with blinds 10/20 and stacks of 1000. alice
// has the button and acts first preflop, bob posts the small blind and
// carol posts the big blind. After the flop, bob acts first.

// newPreTable seats alice, bob and carol, connects the spectator dave, runs
// before (when it is not nil) on the Run goroutine and deals the first hand.
func newPreTable(t *testing.T, cfg Config, before func(r *Room)) *table9 {
	t.Helper()
	h := newHarness(t, cfg, stackedDeck(""))
	tb := &table9{h: h}
	tb.alice = h.connect("key:alice", "alice")
	tb.bob = h.connect("key:bob", "bob")
	tb.carol = h.connect("key:carol", "carol")
	tb.dave = h.connect("key:dave", "dave")
	for _, s := range tb.players() {
		must(t, s.Sit(-1))
	}
	if before != nil {
		h.inRun(before)
	}
	h.advance(cfg.NextHandDelay)
	v := h.snap(tb.alice).Table
	if !v.InHand || v.ToAct != seatOf(v, h.keyOf(tb.alice)).Index {
		t.Fatalf("hand did not start with alice to act: %+v", v)
	}
	return tb
}

// preMoveOf returns the stored pre-move of key in the room.
func (tb *table9) preMoveOf(key string) PreMove {
	var k PreMove
	tb.h.inRun(func(r *Room) { k = r.preMoves[key].kind })
	return k
}

// preMoveCount returns the number of stored pre-moves in the room.
func (tb *table9) preMoveCount() int {
	n := 0
	tb.h.inRun(func(r *Room) { n = len(r.preMoves) })
	return n
}

// wantTurn fails when s is not the player to act with a normal turn.
func (tb *table9) wantTurn(t *testing.T, s *Session, name string) {
	t.Helper()
	snap := tb.h.snap(s)
	v := snap.Table
	if v.ToAct != v.MySeat || v.Legal == nil {
		t.Fatalf("%s: ToAct %d, MySeat %d, Legal %v: want the turn of %s", name, v.ToAct, v.MySeat, v.Legal, name)
	}
	if snap.Me.PreMove != PreMoveNone {
		t.Errorf("%s: Me.PreMove %d on the own turn", name, snap.Me.PreMove)
	}
}

// keyOf returns the account key of s, read on the Run goroutine.
func (h *harness) keyOf(s *Session) string {
	h.t.Helper()
	var key string
	h.inRun(func(*Room) { key = s.key })
	return key
}

// sessionKey returns the account key of the live session with name. Call
// it on the Run goroutine.
func sessionKey(r *Room, name string) string {
	for key, s := range r.sessions {
		if s.name == name {
			return key
		}
	}
	return ""
}

func raise(to int64) engine.Action { return engine.Action{Type: engine.Raise, Amount: to} }

var (
	actCall  = engine.Action{Type: engine.Call}
	actCheck = engine.Action{Type: engine.Check}
	actFold  = engine.Action{Type: engine.Fold}
	actAllIn = engine.Action{Type: engine.AllIn}
)

// The owner sees the stored kind in Me.PreMove. The same kind again keeps
// it, the other kind changes it and PreMoveNone cancels it.
func TestPreMoveSetChangeCancel(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	steps := []PreMove{PreMoveCallAny, PreMoveCallAny, PreMoveCheckFold, PreMoveNone, PreMoveNone, PreMoveCheckFold}
	for _, k := range steps {
		must(t, tb.bob.SetPreMove(k))
		if got := tb.h.snap(tb.bob).Me.PreMove; got != k {
			t.Errorf("after SetPreMove(%d): Me.PreMove %d", k, got)
		}
		if got := tb.preMoveOf(tb.h.keyOf(tb.bob)); got != k {
			t.Errorf("after SetPreMove(%d): room has %d", k, got)
		}
	}
}

// Call any calls the bet at the start of the turn. The log shows the
// normal call line, and the next player gets the turn.
func TestPreMoveCallAnyCalls(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	v := tb.h.snap(tb.carol).Table
	bob := seatOf(v, tb.h.keyOf(tb.bob))
	if bob.Bet != 60 || !strings.HasPrefix(bob.LastAction, "Call") {
		t.Errorf("bob: bet %d, last action %q; want a call to 60", bob.Bet, bob.LastAction)
	}
	if !logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Errorf("no call line in the log: %q", tb.h.snap(tb.carol).Log)
	}
	tb.wantTurn(t, tb.carol, "carol")
	if got := tb.h.snap(tb.bob).Me.PreMove; got != PreMoveNone {
		t.Errorf("bob: Me.PreMove %d after it fired", got)
	}
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves stay after the fire", n)
	}
}

// Check/fold folds when there is a bet to call.
func TestPreMoveCheckFoldFolds(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCheckFold))
	must(t, tb.alice.Act(raise(60)))
	v := tb.h.snap(tb.carol).Table
	if bob := seatOf(v, tb.h.keyOf(tb.bob)); !bob.Folded || bob.Bet != 10 {
		t.Errorf("bob: folded %v, bet %d; want a fold with the small blind in", bob.Folded, bob.Bet)
	}
	if !logHas(tb.h.snap(tb.carol), "bob folds") {
		t.Errorf("no fold line in the log: %q", tb.h.snap(tb.carol).Log)
	}
	tb.wantTurn(t, tb.carol, "carol")
}

// Both kinds check when a check is free: the big blind with no raise.
func TestPreMoveChecksWhenFree(t *testing.T) {
	for _, k := range []PreMove{PreMoveCheckFold, PreMoveCallAny} {
		tb := newPreTable(t, testConfig(), nil)
		must(t, tb.carol.SetPreMove(k))
		must(t, tb.alice.Act(actCall))
		must(t, tb.bob.Act(actCall))
		snap := tb.h.snap(tb.carol)
		if snap.Table.Street != engine.Flop {
			t.Fatalf("kind %d: street %v, want the flop after the check of carol", k, snap.Table.Street)
		}
		if !logHas(snap, "carol checks") || logHas(snap, "carol calls") || logHas(snap, "carol folds") {
			t.Errorf("kind %d: want a check of carol in the log: %q", k, snap.Log)
		}
		if seatOf(snap.Table, tb.h.keyOf(tb.carol)).Folded {
			t.Errorf("kind %d: carol folded", k)
		}
	}
}

// Call any calls for the whole stack when the bet is bigger than the stack:
// the player is then all-in, and can store no new pre-move.
func TestPreMoveCallAnyAllInWhenShort(t *testing.T) {
	tb := newPreTable(t, testConfig(), func(r *Room) {
		if err := r.table.AddChips(sessionKey(r, "alice"), 1000); err != nil { // alice covers bob
			t.Error(err)
		}
	})
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(actAllIn))
	v := tb.h.snap(tb.carol).Table
	bob := seatOf(v, tb.h.keyOf(tb.bob))
	if !bob.AllIn || bob.Stack != 0 || bob.Committed != 1000 || bob.Folded {
		t.Errorf("bob: %+v; want all-in for 1000", *bob)
	}
	tb.wantTurn(t, tb.carol, "carol")
	if err := tb.bob.SetPreMove(PreMoveCheckFold); !errors.Is(err, ErrCannotPreMove) {
		t.Errorf("SetPreMove when all-in: %v", err)
	}
	// prunePreMoves deletes a pre-move of an all-in player.
	tb.h.inRun(func(r *Room) {
		v := r.table.View("")
		r.preMoves[sessionKey(r, "bob")] = preMove{kind: PreMoveCallAny, hand: v.HandNumber, street: v.Street}
		r.prunePreMoves()
		if _, ok := r.preMoves[sessionKey(r, "bob")]; ok {
			t.Error("the pre-move of an all-in player stays")
		}
	})
}

// A pre-move fires once. A raise after it gives the player a normal turn
// with a turn alert.
func TestPreMoveFiresOnce(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	must(t, tb.carol.Act(raise(200)))
	must(t, tb.alice.Act(actCall))
	tb.wantTurn(t, tb.bob, "bob")
	if a := tb.h.snap(tb.bob).Alert; a != "turn" {
		t.Errorf("bob: alert %q at the second turn, want \"turn\"", a)
	}
	// The engine refuses nothing here, but firePreMove deletes the pre-move
	// also when the engine refuses it: a stored pre-move of a player who
	// need not act goes, and step does not loop.
	tb.h.inRun(func(r *Room) {
		v := r.table.View("")
		r.preMoves[sessionKey(r, "carol")] = preMove{kind: PreMoveCallAny, hand: v.HandNumber, street: v.Street}
		if r.firePreMove(sessionKey(r, "carol")) {
			t.Error("a pre-move fired for a player who need not act")
		}
		if _, ok := r.preMoves[sessionKey(r, "carol")]; ok {
			t.Error("a refused pre-move stays")
		}
	})
}

// A new street deletes every pre-move, also the pre-move of the first
// player to act on the new street.
func TestPreMoveClearedOnNewStreet(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.alice.Act(actCall))
	must(t, tb.bob.Act(actCall))
	must(t, tb.bob.SetPreMove(PreMoveCheckFold))
	must(t, tb.alice.SetPreMove(PreMoveCallAny))
	must(t, tb.carol.Act(actCheck))
	if s := tb.h.snap(tb.bob).Table.Street; s != engine.Flop {
		t.Fatalf("street %v, want the flop", s)
	}
	tb.wantTurn(t, tb.bob, "bob")
	if got := tb.h.snap(tb.alice).Me.PreMove; got != PreMoveNone {
		t.Errorf("alice: Me.PreMove %d on the flop", got)
	}
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves stay on the new street", n)
	}
	// A pre-move of this street stays until the turn.
	must(t, tb.alice.SetPreMove(PreMoveCheckFold))
	must(t, tb.bob.Act(actCheck))
	if got := tb.h.snap(tb.alice).Me.PreMove; got != PreMoveCheckFold {
		t.Errorf("alice: Me.PreMove %d, want check/fold to stay on the flop", got)
	}
}

// The end of the hand deletes every pre-move.
func TestPreMoveClearedOnHandEnd(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.alice.Act(raise(60)))
	must(t, tb.alice.SetPreMove(PreMoveCallAny))
	must(t, tb.bob.Act(actFold))
	must(t, tb.carol.Act(actFold))
	if tb.h.snap(tb.alice).Table.InHand {
		t.Fatal("the hand did not end")
	}
	if got := tb.h.snap(tb.alice).Me.PreMove; got != PreMoveNone {
		t.Errorf("alice: Me.PreMove %d after the hand", got)
	}
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves stay after the hand", n)
	}
	if err := tb.alice.SetPreMove(PreMoveCallAny); !errors.Is(err, ErrCannotPreMove) {
		t.Errorf("SetPreMove between hands: %v", err)
	}
	// A pre-move of the last hand never reaches the next hand.
	tb.h.inRun(func(r *Room) {
		r.preMoves[sessionKey(r, "carol")] = preMove{kind: PreMoveCallAny, hand: r.table.View("").HandNumber, street: engine.Preflop}
		r.startHand()
		if len(r.preMoves) != 0 {
			t.Error("startHand keeps a pre-move")
		}
		r.settle()
	})
}

// A fold ends the pre-move: the player can store no new one, and
// prunePreMoves deletes a stored one.
func TestPreMoveClearedOnFold(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCheckFold))
	must(t, tb.alice.Act(raise(60)))
	if !seatOf(tb.h.snap(tb.bob).Table, tb.h.keyOf(tb.bob)).Folded {
		t.Fatal("bob did not fold")
	}
	if err := tb.bob.SetPreMove(PreMoveCallAny); !errors.Is(err, ErrCannotPreMove) {
		t.Errorf("SetPreMove after a fold: %v", err)
	}
	tb.h.inRun(func(r *Room) {
		v := r.table.View("")
		r.preMoves[sessionKey(r, "bob")] = preMove{kind: PreMoveCallAny, hand: v.HandNumber, street: v.Street}
		r.prunePreMoves()
		if len(r.preMoves) != 0 {
			t.Error("the pre-move of a folded player stays")
		}
	})
}

// A stand-up deletes the pre-move of the player.
func TestPreMoveClearedOnStand(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	must(t, tb.alice.Act(actCall))
	must(t, tb.alice.SetPreMove(PreMoveCallAny))
	must(t, tb.carol.SetPreMove(PreMoveCheckFold))
	must(t, tb.alice.Stand())
	if got := tb.preMoveOf(tb.h.keyOf(tb.alice)); got != PreMoveNone {
		t.Errorf("alice: the room keeps the pre-move %d after the stand-up", got)
	}
	if got := tb.h.snap(tb.alice).Me.PreMove; got != PreMoveNone {
		t.Errorf("alice: Me.PreMove %d after the stand-up", got)
	}
	// The stand-up of another player keeps the pre-move of carol.
	if got := tb.h.snap(tb.carol).Me.PreMove; got != PreMoveCheckFold {
		t.Errorf("carol: Me.PreMove %d after the stand-up of alice", got)
	}
}

// MarkSettled runs only between hands and leaves no pre-move.
func TestPreMoveClearedOnSettle(t *testing.T) {
	h := newHarness(t, testConfig(), stackedDeck(""))
	alice := h.connectWith("key:alice", "alice", ConnectOptions{Admin: true})
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(-1))
	must(t, bob.Sit(-1))
	h.advance(h.r.cfg.NextHandDelay)
	actor, other := h.toAct(alice, bob)
	must(t, other.SetPreMove(PreMoveCallAny))
	must(t, actor.Act(actFold))
	h.inRun(func(r *Room) {
		r.preMoves[sessionKey(r, "bob")] = preMove{kind: PreMoveCallAny, hand: r.table.View("").HandNumber, street: engine.Preflop}
	})
	must(t, alice.MarkSettled())
	h.inRun(func(r *Room) {
		if len(r.preMoves) != 0 {
			t.Errorf("%d pre-moves stay after the settle", len(r.preMoves))
		}
	})
	if got := h.snap(bob).Me.PreMove; got != PreMoveNone {
		t.Errorf("bob: Me.PreMove %d after the settle", got)
	}
}

// LinkPIN switches the session to a PIN account. The pre-move of that
// account goes: the player then gets a normal turn.
func TestPreMoveClearedOnLinkPIN(t *testing.T) {
	h := newHarness(t, testConfig(), stackedDeck(""))
	must(t, h.r.CreatePINAccount("bob", "4826"))
	alice := h.connect("key:alice", "alice")
	pb := h.connectWith("pin:bob", "bob", ConnectOptions{})
	must(t, alice.Sit(-1))
	must(t, pb.Sit(-1))
	h.advance(h.r.cfg.NextHandDelay)
	actor, other := h.toAct(alice, pb)
	if actor != alice || other != pb {
		t.Fatal("alice does not act first")
	}
	must(t, pb.SetPreMove(PreMoveCallAny))
	if got := h.snap(pb).Me.PreMove; got != PreMoveCallAny {
		t.Fatalf("bob: Me.PreMove %d", got)
	}
	k := h.connectWith("key:SHA256:new", "laptop", ConnectOptions{})
	must(t, k.LinkPIN("bob", "4826"))
	h.inRun(func(r *Room) {
		if len(r.preMoves) != 0 {
			t.Errorf("%d pre-moves stay after the link", len(r.preMoves))
		}
	})
	if got := h.snap(k).Me.PreMove; got != PreMoveNone {
		t.Errorf("after the link: Me.PreMove %d", got)
	}
	must(t, alice.Act(raise(60)))
	v := h.snap(k).Table
	if v.ToAct != v.MySeat || v.Legal == nil {
		t.Errorf("after the link: ToAct %d, MySeat %d; want a normal turn", v.ToAct, v.MySeat)
	}
}

// A disconnect deletes the pre-move, and the away rule (the timeout
// action) wins over a stored call any.
func TestPreMoveAwayWins(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	tb.bob.Close()
	if got := tb.preMoveOf(bobKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d of a disconnected player", got)
	}
	// Even a stored call any does not call for an away player.
	tb.h.inRun(func(r *Room) {
		v := r.table.View("")
		r.preMoves[bobKey] = preMove{kind: PreMoveCallAny, hand: v.HandNumber, street: v.Street}
	})
	must(t, tb.alice.Act(raise(60)))
	snap := tb.h.snap(tb.carol)
	if bob := seatOf(snap.Table, bobKey); !bob.Folded || bob.Bet != 10 {
		t.Errorf("away bob: folded %v, bet %d; want the timeout fold", bob.Folded, bob.Bet)
	}
	if logHas(snap, "bob calls") {
		t.Error("away bob called")
	}
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves stay", n)
	}
}

// The room refuses a pre-move when the caller has no decision to make
// later in this street.
func TestPreMoveRefused(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	refuse := func(name string, s *Session, k PreMove) {
		t.Helper()
		if err := s.SetPreMove(k); !errors.Is(err, ErrCannotPreMove) {
			t.Errorf("%s: SetPreMove(%d) = %v, want ErrCannotPreMove", name, k, err)
		}
	}
	refuse("own turn", tb.alice, PreMoveCallAny)
	refuse("own turn", tb.alice, PreMoveCheckFold)
	refuse("spectator", tb.dave, PreMoveCallAny)
	refuse("unknown kind", tb.bob, PreMove(7))
	refuse("negative kind", tb.bob, PreMove(-1))
	for _, s := range []*Session{tb.alice, tb.dave} {
		must(t, s.SetPreMove(PreMoveNone)) // A cancel always succeeds.
	}
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves after refused calls", n)
	}

	// A player who sat down during the hand is not dealt in.
	eve := tb.h.connect("key:eve", "eve")
	must(t, eve.Sit(-1))
	refuse("not dealt in", eve, PreMoveCallAny)

	// Nobody can store a pre-move during a run-out.
	cfg := testConfig()
	cfg.RunoutDelay = 3 * time.Second
	ro := newPreTable(t, cfg, func(r *Room) {
		if err := r.table.AddChips(sessionKey(r, "carol"), 1000); err != nil { // carol covers alice
			t.Error(err)
		}
	})
	must(t, ro.alice.Act(actAllIn))
	must(t, ro.bob.Act(actFold))
	must(t, ro.carol.Act(actCall))
	if !ro.h.snap(ro.carol).Table.Runout {
		t.Fatal("no run-out")
	}
	refuse("run-out", ro.carol, PreMoveCheckFold)
	refuse("run-out, all-in", ro.alice, PreMoveCallAny)
}

// No turn clock and no turn alert start for the player whose pre-move
// fires. The next player gets one new clock and one new turn.
func TestPreMoveNoClockNoAlert(t *testing.T) {
	rec := recordSnaps(t)
	tb := newPreTable(t, testConfig(), nil)
	bobKey, carolKey := tb.h.keyOf(tb.bob), tb.h.keyOf(tb.carol)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	var clockSeq, turnSeq uint64
	tb.h.inRun(func(r *Room) { clockSeq, turnSeq = r.clockSeq, r.turnSeq })
	from := len(rec.all())
	must(t, tb.alice.Act(raise(60)))
	tb.h.inRun(func(r *Room) {
		if r.clockSeq != clockSeq+1 || r.turnSeq != turnSeq+1 {
			t.Errorf("clockSeq %d -> %d, turnSeq %d -> %d: want one new clock and one new turn", clockSeq, r.clockSeq, turnSeq, r.turnSeq)
		}
		if r.clockFor != carolKey || r.turnFor != carolKey {
			t.Errorf("clock for %q, turn for %q: want carol", r.clockFor, r.turnFor)
		}
		if want := r.now().Add(r.cfg.TurnTimeout); !r.deadline.Equal(want) {
			t.Errorf("deadline %v, want a full clock %v", r.deadline, want)
		}
	})
	bobSeat := seatOf(tb.h.snap(tb.carol).Table, tb.h.keyOf(tb.bob)).Index
	for _, got := range rec.all()[from:] {
		if got.snap.Table.ToAct == bobSeat {
			t.Errorf("a snapshot to %s shows the turn of bob", got.key)
		}
		if got.key == bobKey && got.snap.Alert != "" {
			t.Errorf("bob got the alert %q", got.snap.Alert)
		}
	}
}

// Only the owner sees the pre-move. Other snapshots, the seats and the log
// do not change when a player stores one, and the fire shows only the
// normal action line.
func TestPreMoveNotVisibleToOthers(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	others := []*Session{tb.alice, tb.carol, tb.dave}
	before := map[*Session]Snapshot{}
	for _, s := range others {
		before[s] = tb.h.snap(s)
	}
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	if got := tb.h.snap(tb.bob).Me.PreMove; got != PreMoveCallAny {
		t.Fatalf("bob: Me.PreMove %d", got)
	}
	for _, s := range others {
		got := tb.h.snap(s)
		if got.Me.PreMove != PreMoveNone {
			t.Errorf("%s: Me.PreMove %d", s.name, got.Me.PreMove)
		}
		if !reflect.DeepEqual(got.Table, before[s].Table) {
			t.Errorf("%s: the table view changed when bob stored a pre-move", s.name)
		}
		if !reflect.DeepEqual(got.Log, before[s].Log) {
			t.Errorf("%s: the log changed when bob stored a pre-move: %q", s.name, got.Log)
		}
	}
	n := len(tb.h.snap(tb.carol).Log)
	must(t, tb.alice.Act(raise(60)))
	lines := tb.h.snap(tb.carol).Log[n:]
	want := []string{"alice raises to 60", "bob calls 50"}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("log lines %q, want %q", lines, want)
	}
	for _, s := range tb.all() {
		for _, l := range tb.h.snap(s).Log {
			if strings.Contains(strings.ToLower(l), "pre-move") {
				t.Errorf("%s: log line %q names the pre-move", s.name, l)
			}
		}
	}
}
