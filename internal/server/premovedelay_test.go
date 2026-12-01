package server

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch 16, pre-move delay: with Config.PreMoveDelay > 0 the turn of a
// player with a pre-move starts as a normal turn, and the room plays the
// pre-move after the delay. The tests use the table of premove_test.go:
// alice acts first preflop, then bob (small blind), then carol (big
// blind).

const testPreMoveDelay = time.Second

// delayConfig is testConfig with the pre-move delay.
func delayConfig() Config {
	cfg := testConfig()
	cfg.PreMoveDelay = testPreMoveDelay
	return cfg
}

// preMoveTimer returns the delay timer of the room: the end time and the
// key of its player.
func (tb *table9) preMoveTimer() (at time.Time, key string) {
	tb.h.inRun(func(r *Room) { at, key = r.preMoveAt, r.preMoveFor })
	return at, key
}

// wantNoTimer fails when the delay timer runs.
func (tb *table9) wantNoTimer(t *testing.T, when string) {
	t.Helper()
	if at, key := tb.preMoveTimer(); !at.IsZero() || key != "" {
		t.Errorf("%s: the delay timer runs for %q until %v", when, key, at)
	}
}

// wantWaiting fails when s is not the player to act with the pre-move k
// that waits for the delay.
func (tb *table9) wantWaiting(t *testing.T, s *Session, name string, k PreMove) {
	t.Helper()
	snap := tb.h.snap(s)
	v := snap.Table
	if v.ToAct != v.MySeat || v.Legal == nil {
		t.Fatalf("%s: ToAct %d, MySeat %d, Legal %v: want the turn of %s", name, v.ToAct, v.MySeat, v.Legal, name)
	}
	if snap.Me.PreMove != k {
		t.Errorf("%s: Me.PreMove %d during the delay, want %d", name, snap.Me.PreMove, k)
	}
	if at, key := tb.preMoveTimer(); key != tb.h.keyOf(s) || at.IsZero() {
		t.Errorf("%s: the delay timer is for %q until %v", name, key, at)
	}
}

// The pre-move does not play before the delay ends. During the delay the
// turn is a normal turn for everyone: the others see the turn of bob, and
// the turn clock of bob runs. After the delay the pre-move plays one time,
// with the normal log line. Without a turn clock, the tick must still
// know the delay timer.
func TestPreMoveDelayWaitsThenPlays(t *testing.T) {
	for _, timeout := range []time.Duration{30 * time.Second, 0} {
		cfg := delayConfig()
		cfg.TurnTimeout = timeout
		tb := newPreTable(t, cfg, nil)
		bobKey := tb.h.keyOf(tb.bob)
		must(t, tb.bob.SetPreMove(PreMoveCallAny))
		must(t, tb.alice.Act(raise(60)))
		tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
		v := tb.h.snap(tb.carol).Table
		if v.ToAct != seatOf(v, bobKey).Index {
			t.Errorf("timeout %v: carol sees ToAct %d, want the turn of bob", timeout, v.ToAct)
		}
		tb.h.inRun(func(r *Room) {
			if r.turnFor != bobKey {
				t.Errorf("timeout %v: turn for %q, want bob", timeout, r.turnFor)
			}
			if timeout > 0 && (r.clockFor != bobKey || !r.deadline.Equal(r.now().Add(timeout))) {
				t.Errorf("timeout %v: clock for %q until %v, want a full clock for bob", timeout, r.clockFor, r.deadline)
			}
		})
		if err := tb.bob.SetPreMove(PreMoveCheckFold); !errors.Is(err, ErrCannotPreMove) {
			t.Errorf("timeout %v: a change during the delay: %v, want ErrCannotPreMove", timeout, err)
		}

		tb.h.advance(testPreMoveDelay - time.Millisecond)
		tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
		if logHas(tb.h.snap(tb.carol), "bob calls") {
			t.Fatalf("timeout %v: the pre-move played before the delay ended", timeout)
		}

		n := len(tb.h.snap(tb.carol).Log)
		tb.h.advance(time.Millisecond)
		snap := tb.h.snap(tb.carol)
		if got := snap.Log[n:]; len(got) != 1 || got[0] != "bob calls 50" {
			t.Errorf("timeout %v: log lines %q after the delay, want [\"bob calls 50\"]", timeout, got)
		}
		tb.wantTurn(t, tb.carol, "carol")
		tb.wantNoTimer(t, "after the play")
		if got := tb.h.snap(tb.bob).Me.PreMove; got != PreMoveNone {
			t.Errorf("timeout %v: bob: Me.PreMove %d after it played", timeout, got)
		}

		// One time only: a raise gives bob a normal turn, and the pre-move
		// does not play again.
		must(t, tb.carol.Act(raise(200)))
		must(t, tb.alice.Act(actCall))
		tb.wantTurn(t, tb.bob, "bob")
		tb.h.advance(2 * testPreMoveDelay)
		tb.wantTurn(t, tb.bob, "bob")
		if snap := tb.h.snap(tb.carol); strings.Count(strings.Join(snap.Log, "\n"), "bob calls") != 1 {
			t.Errorf("timeout %v: log %q, want one call of bob", timeout, snap.Log)
		}
	}
}

// The owner of the pre-move gets no turn alert at the start of the turn.
// A cancel during the delay gives no turn alert either.
func TestPreMoveDelayNoTurnAlert(t *testing.T) {
	rec := recordSnaps(t)
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	from := len(rec.all())
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	must(t, tb.bob.SetPreMove(PreMoveNone))
	tb.wantTurn(t, tb.bob, "bob")
	seen := 0
	for _, got := range rec.all()[from:] {
		if got.key != bobKey {
			continue
		}
		seen++
		if got.snap.Alert != "" {
			t.Errorf("bob got the alert %q", got.snap.Alert)
		}
	}
	if seen == 0 {
		t.Fatal("bob got no snapshot")
	}
	// Without a pre-move, the next turn of bob has the turn alert.
	must(t, tb.bob.Act(raise(200)))
	must(t, tb.carol.Act(actCall))
	must(t, tb.alice.Act(raise(600)))
	if a := tb.h.snap(tb.bob).Alert; a != "turn" {
		t.Errorf("bob: alert %q at a turn with no pre-move, want \"turn\"", a)
	}
}

// An own action during the delay wins. The room deletes the pre-move, so
// it does not play later in the street, also when a raise gives the
// player the turn again.
func TestPreMoveDelayOwnActionWins(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	must(t, tb.bob.Act(raise(200)))
	if got := tb.preMoveOf(bobKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d after the action of bob", got)
	}
	tb.wantNoTimer(t, "after the action of bob")
	must(t, tb.carol.Act(actFold))
	must(t, tb.alice.Act(raise(600)))
	tb.wantTurn(t, tb.bob, "bob")
	tb.wantNoTimer(t, "at the second turn of bob")
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.bob, "bob")
	snap := tb.h.snap(tb.carol)
	if !logHas(snap, "bob raises to 200") || logHas(snap, "bob calls") {
		t.Errorf("log %q, want the raise of bob and no call", snap.Log)
	}
}

// An own action deletes a stored pre-move also with no delay timer. Here
// the pre-move of alice is in the room at her turn (as after a refused
// play). After her raise and a re-raise, her next turn is normal.
func TestPreMoveOwnActionDeletes(t *testing.T) {
	tb := newPreTable(t, testConfig(), nil)
	aliceKey := tb.h.keyOf(tb.alice)
	tb.h.inRun(func(r *Room) {
		v := r.table.View("")
		r.preMoves[aliceKey] = preMove{kind: PreMoveCallAny, hand: v.HandNumber, street: v.Street}
	})
	must(t, tb.alice.Act(raise(60)))
	if got := tb.preMoveOf(aliceKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d after the action of alice", got)
	}
	must(t, tb.bob.Act(actFold))
	must(t, tb.carol.Act(raise(200)))
	tb.wantTurn(t, tb.alice, "alice")
	if logHas(tb.h.snap(tb.carol), "alice calls") {
		t.Error("the old pre-move of alice played after the re-raise")
	}
}

// A cancel during the delay makes the turn a normal turn with the clock
// that runs already. The pre-move does not play later.
func TestPreMoveDelayCancel(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	var deadline time.Time
	tb.h.inRun(func(r *Room) { deadline = r.deadline })
	tb.h.advance(testPreMoveDelay / 2)
	must(t, tb.bob.SetPreMove(PreMoveNone))
	tb.wantTurn(t, tb.bob, "bob")
	tb.wantNoTimer(t, "after the cancel")
	tb.h.inRun(func(r *Room) {
		if r.clockFor != bobKey || !r.deadline.Equal(deadline) {
			t.Errorf("clock for %q until %v, want the same clock for bob until %v", r.clockFor, r.deadline, deadline)
		}
	})
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.bob, "bob")
	if logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("the pre-move played after the cancel")
	}
}

// A disconnect during the delay: the away rule acts at once (a fold to
// the raise), and the pre-move does not play later.
func TestPreMoveDelayAway(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	tb.bob.Close()
	snap := tb.h.snap(tb.carol)
	if bob := seatOf(snap.Table, bobKey); !bob.Folded || bob.Bet != 10 {
		t.Errorf("away bob: folded %v, bet %d; want the fold at once", bob.Folded, bob.Bet)
	}
	tb.wantTurn(t, tb.carol, "carol")
	tb.wantNoTimer(t, "after the disconnect")
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.carol, "carol")
	if logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("the pre-move of the away player played")
	}
}

// A stand-up during the delay deletes the pre-move and stops the timer.
func TestPreMoveDelayStand(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	must(t, tb.bob.Stand())
	tb.wantNoTimer(t, "after the stand-up")
	if got := tb.preMoveOf(bobKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d after the stand-up", got)
	}
	tb.wantTurn(t, tb.carol, "carol")
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.carol, "carol")
	if logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("the pre-move played after the stand-up")
	}
}

// The end of the hand during the delay (the other players stand up)
// deletes the pre-move and stops the timer.
func TestPreMoveDelayHandEnd(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	must(t, tb.alice.Stand())
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	must(t, tb.carol.Stand())
	if tb.h.snap(tb.bob).Table.InHand {
		t.Fatal("the hand did not end")
	}
	tb.wantNoTimer(t, "after the hand")
	if n := tb.preMoveCount(); n != 0 {
		t.Errorf("%d pre-moves stay after the hand", n)
	}
	tb.h.advance(2 * testPreMoveDelay)
	if logHas(tb.h.snap(tb.bob), "bob calls") {
		t.Error("the pre-move played after the hand")
	}
}

// A pre-move of an old street (prunePreMoves) stops the timer. A timer of
// an old turn (another turnSeq) does not play the pre-move.
func TestPreMoveDelayOldStreetOrTurn(t *testing.T) {
	tb := newPreTable(t, delayConfig(), nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	tb.h.inRun(func(r *Room) {
		pm := r.preMoves[bobKey]
		pm.street = engine.Flop
		r.preMoves[bobKey] = pm
		r.settle()
	})
	tb.wantNoTimer(t, "after a new street")
	if got := tb.preMoveOf(bobKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d of an old street", got)
	}
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.bob, "bob")

	tb = newPreTable(t, delayConfig(), nil)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	tb.h.inRun(func(r *Room) { r.preMoveSeq-- })
	tb.h.advance(testPreMoveDelay)
	if logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("a timer of an old turn played the pre-move")
	}
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny) // The new turn starts its own delay.
	tb.h.advance(testPreMoveDelay)
	if !logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("the pre-move did not play after the delay of the new turn")
	}
}

// A turn clock that ends before the delay: the timeout acts (a fold to the
// raise, and the player sits out), and the pre-move does not also play.
func TestPreMoveDelayTimeoutFirst(t *testing.T) {
	cfg := delayConfig()
	cfg.TurnTimeout = time.Second
	cfg.PreMoveDelay = 2 * time.Second
	tb := newPreTable(t, cfg, nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	// One tick after both times: the timeout came first.
	tb.h.advance(cfg.PreMoveDelay)
	snap := tb.h.snap(tb.carol)
	bob := seatOf(snap.Table, bobKey)
	if !bob.Folded || bob.Bet != 10 || !bob.SittingOut {
		t.Errorf("bob: folded %v, bet %d, sitting out %v; want the timeout fold", bob.Folded, bob.Bet, bob.SittingOut)
	}
	if !logHas(snap, "bob timed out") || logHas(snap, "bob calls") {
		t.Errorf("log %q, want the timeout and no call", snap.Log)
	}
	tb.wantTurn(t, tb.carol, "carol")
	tb.wantNoTimer(t, "after the timeout")
}

// The pre-move delay ends before the turn clock, but one tick comes after
// both times (a slow tick). The earlier time wins: the pre-move plays, and
// the timeout does not act and does not sit the player out. The next
// player gets a full clock.
func TestPreMoveDelayEarlierThanTimeout(t *testing.T) {
	cfg := delayConfig()
	cfg.TurnTimeout = 2 * time.Second
	tb := newPreTable(t, cfg, nil)
	bobKey, carolKey := tb.h.keyOf(tb.bob), tb.h.keyOf(tb.carol)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	tb.h.advance(3 * time.Second) // after the delay (1s) and the clock (2s)
	snap := tb.h.snap(tb.carol)
	bob := seatOf(snap.Table, bobKey)
	if bob.Folded || bob.Bet != 60 || bob.SittingOut {
		t.Errorf("bob: folded %v, bet %d, sitting out %v; want the call of the pre-move", bob.Folded, bob.Bet, bob.SittingOut)
	}
	if !logHas(snap, "bob calls") || logHas(snap, "bob timed out") {
		t.Errorf("log %q, want the call and no timeout", snap.Log)
	}
	tb.wantTurn(t, tb.carol, "carol")
	tb.wantNoTimer(t, "after the play")
	tb.h.inRun(func(r *Room) {
		if r.clockFor != carolKey || !r.deadline.Equal(r.now().Add(cfg.TurnTimeout)) {
			t.Errorf("clock for %q until %v, want a full clock for carol", r.clockFor, r.deadline)
		}
	})
}

// A time extension during the delay is an own decision. The room deletes
// the pre-move and stops the timer, so the pre-move does not play. The
// extension is used, and the turn is a normal turn with the longer clock.
func TestPreMoveDelayExtend(t *testing.T) {
	cfg := delayConfig()
	cfg.Extensions, cfg.ExtensionTime = 2, 30*time.Second
	tb := newPreTable(t, cfg, nil)
	bobKey := tb.h.keyOf(tb.bob)
	must(t, tb.bob.SetPreMove(PreMoveCallAny))
	must(t, tb.alice.Act(raise(60)))
	tb.wantWaiting(t, tb.bob, "bob", PreMoveCallAny)
	var deadline time.Time
	tb.h.inRun(func(r *Room) { deadline = r.deadline })
	must(t, tb.bob.Extend())
	snap := tb.h.snap(tb.bob)
	if snap.Me.PreMove != PreMoveNone || snap.Me.ExtensionsLeft != 1 {
		t.Errorf("after Extend: Me.PreMove %d, ExtensionsLeft %d; want no pre-move and 1 left", snap.Me.PreMove, snap.Me.ExtensionsLeft)
	}
	if got := tb.preMoveOf(bobKey); got != PreMoveNone {
		t.Errorf("the room keeps the pre-move %d after Extend", got)
	}
	tb.wantNoTimer(t, "after Extend")
	tb.h.inRun(func(r *Room) {
		if want := deadline.Add(cfg.ExtensionTime); r.clockFor != bobKey || !r.deadline.Equal(want) {
			t.Errorf("clock for %q until %v, want bob until %v", r.clockFor, r.deadline, want)
		}
	})
	tb.h.advance(2 * testPreMoveDelay)
	tb.wantTurn(t, tb.bob, "bob")
	if logHas(tb.h.snap(tb.carol), "bob calls") {
		t.Error("the pre-move played after Extend")
	}
}

// NewRoom refuses a negative pre-move delay.
func TestPreMoveDelayNegative(t *testing.T) {
	cfg := testConfig()
	cfg.PreMoveDelay = -time.Second
	if _, err := newRoom(cfg); !errors.Is(err, engine.ErrBadConfig) {
		t.Errorf("NewRoom with PreMoveDelay -1s: %v, want ErrBadConfig", err)
	}
}
