package server

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch-17 tests: a change of the stakes stands up every seated player, and
// the room holds their seats (Me.Resit, Session.ReleaseSeat).

var newStakes = TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 2000}

// chipTotals returns, on the Run goroutine, the bank plus the stack of each
// account, and the sum over all accounts.
func chipTotals(h *harness) (map[string]int64, int64) {
	h.t.Helper()
	per := map[string]int64{}
	var sum int64
	h.inRun(func(r *Room) {
		onTable := r.tableChips()
		for key, a := range r.st.Accounts {
			per[key] = a.Bank + onTable[key]
			sum += per[key]
		}
	})
	return per, sum
}

// seatedIn returns the number of players in a seat of v.
func seatedIn(v engine.View) int {
	n := 0
	for _, sv := range v.Seats {
		if !sv.Empty {
			n++
		}
	}
	return n
}

// boughtChips returns the BoughtChips of each account.
func boughtChips(h *harness) map[string]int64 {
	h.t.Helper()
	out := map[string]int64{}
	h.inRun(func(r *Room) {
		for key, a := range r.st.Accounts {
			out[key] = a.BoughtChips
		}
	})
	return out
}

// wantHold fails when the snapshot of s does not show a held seat with
// the change of by to ts.
func wantHold(t *testing.T, h *harness, s *Session, seat int, by string, ts TableSettings) {
	t.Helper()
	n := h.snap(s).Me.Resit
	if n == nil {
		t.Fatalf("%s: Me.Resit is nil, want the held seat %d", s.name, seat)
	}
	if n.Seat != seat || n.By != by || n.Settings != ts {
		t.Errorf("%s: Me.Resit = %+v, want seat %d by %s with %+v", s.name, *n, seat, by, ts)
	}
}

// wantNoHold fails when the snapshot of s shows a held seat.
func wantNoHold(t *testing.T, h *harness, s *Session) {
	t.Helper()
	if n := h.snap(s).Me.Resit; n != nil {
		t.Errorf("%s: Me.Resit = %+v, want nil", s.name, *n)
	}
}

// threeAfterHand seats alice, bob and carol, plays one hand, and makes
// carol sit out. The next-hand timer runs.
func threeAfterHand(t *testing.T, h *harness) (alice, bob, carol *Session) {
	t.Helper()
	alice = h.connect("key:alice", "alice")
	bob = h.connect("key:bob", "bob")
	carol = h.connect("key:carol", "carol")
	for _, p := range []*Session{alice, bob, carol} {
		must(t, p.Sit(-1))
	}
	h.advance(h.r.cfg.NextHandDelay)
	if !h.snap(alice).Table.InHand {
		t.Fatal("the hand did not start")
	}
	actor, _ := h.toAct(alice, bob, carol)
	must(t, actor.Act(engine.Action{Type: engine.Fold}))
	h.playPassive(alice, bob, carol)
	must(t, carol.SitOut(true))
	if h.snap(alice).NextHandAt.IsZero() {
		t.Fatal("no next hand is scheduled")
	}
	return alice, bob, carol
}

func TestStakesChangeStandsUpEveryone(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob, carol := threeAfterHand(t, h)
	players := []*Session{alice, bob, carol}
	seats, stacks, banks := map[string]int{}, map[string]int64{}, map[string]int64{}
	v := h.snap(alice).Table
	for _, p := range players {
		sv := seatOf(v, p.key)
		seats[p.key], stacks[p.key] = sv.Index, sv.Stack
		banks[p.key] = h.snap(p).Me.Bank
	}
	perBefore, sumBefore := chipTotals(h)
	boughtBefore := boughtChips(h)
	leaderBefore := h.snap(alice).Leaderboard
	settleBefore := h.snap(alice).Settle

	must(t, host.SetTableSettings(newStakes))

	snap := h.snap(alice)
	if n := seatedIn(snap.Table); n != 0 {
		t.Errorf("%d players are seated after the change, want 0", n)
	}
	for _, p := range players {
		ps := h.snap(p)
		if got, want := ps.Me.Bank, banks[p.key]+stacks[p.key]; got != want {
			t.Errorf("%s bank = %d, want %d (bank %d + stack %d)", p.name, got, want, banks[p.key], stacks[p.key])
		}
		if ps.Me.Seat != -1 {
			t.Errorf("%s Me.Seat = %d, want -1", p.name, ps.Me.Seat)
		}
		wantHold(t, h, p, seats[p.key], "dhruv", newStakes)
	}
	wantNoHold(t, h, host) // The host was not seated.

	// No chips are created or lost, and the stats do not move.
	perAfter, sumAfter := chipTotals(h)
	if sumAfter != sumBefore {
		t.Errorf("chips in banks and stacks: %d before, %d after", sumBefore, sumAfter)
	}
	for key, n := range perBefore {
		if perAfter[key] != n {
			t.Errorf("%s: %d chips before, %d after", key, n, perAfter[key])
		}
	}
	for key, n := range boughtChips(h) {
		if boughtBefore[key] != n {
			t.Errorf("%s bought %d chips before, %d after", key, boughtBefore[key], n)
		}
	}
	for _, row := range leaderBefore {
		after, _ := standing(snap, row.Name)
		if after.Net != row.Net || after.BuyIns != row.BuyIns {
			t.Errorf("%s standing %+v before, %+v after", row.Name, row, after)
		}
	}
	if len(snap.Settle.Transfers) != len(settleBefore.Transfers) {
		t.Fatalf("transfers %+v before, %+v after", settleBefore.Transfers, snap.Settle.Transfers)
	}
	for i, tr := range settleBefore.Transfers {
		if snap.Settle.Transfers[i] != tr {
			t.Errorf("transfer %+v before, %+v after", tr, snap.Settle.Transfers[i])
		}
	}

	// One log line for everyone, and no stand-up lines.
	want := "dhruv changed the stakes to 25/50, buy-in 2,000 chips (₹400). Everyone sits again."
	if n := logCount(snap, want); n != 1 {
		t.Errorf("%d lines %q, want 1; log %q", n, want, snap.Log)
	}
	if logHas(snap, "stands up") || logHas(snap, "dhruv set ") {
		t.Errorf("the log has other lines for the change: %q", snap.Log)
	}

	// The next hand does not start: nobody sits.
	if !snap.NextHandAt.IsZero() {
		t.Errorf("NextHandAt = %v after the change, want zero", snap.NextHandAt)
	}
	h.advance(time.Hour)
	if h.snap(alice).Table.InHand {
		t.Error("a hand started with nobody seated")
	}
}

func TestResitTakesHeldSeat(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(3))
	must(t, bob.Sit(5))
	must(t, host.SetTableSettings(newStakes))
	wantHold(t, h, alice, 3, "dhruv", newStakes)

	// Seat 0 is free, and -1 still takes the held seat 3.
	must(t, alice.SitWith(-1, SitBuyIn))
	snap := h.snap(alice)
	if snap.Me.Seat != 3 {
		t.Errorf("alice sat in seat %d, want the held seat 3", snap.Me.Seat)
	}
	if got := seatOf(snap.Table, alice.key).Stack; got != 2000 {
		t.Errorf("alice sat with %d, want the new buy-in 2000", got)
	}
	if snap.Me.Bank != 0 {
		t.Errorf("alice bank = %d, want 0 (1000 from the bank and a top-up of 1000)", snap.Me.Bank)
	}
	wantNoHold(t, h, alice)
	wantHold(t, h, bob, 5, "dhruv", newStakes)
	if !logHas(snap, "alice sits down with 2000") {
		t.Errorf("no sit line: %q", snap.Log)
	}
}

func TestHeldSeatRefusedToOthers(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	must(t, alice.Sit(0))
	must(t, host.SetTableSettings(newStakes))

	dave := h.connect("key:dave", "dave")
	if err := dave.SitWith(0, SitBuyIn); !errors.Is(err, engine.ErrSeatTaken) {
		t.Errorf("dave in the held seat 0: %v, want ErrSeatTaken", err)
	}
	if err := dave.Sit(0); !errors.Is(err, engine.ErrSeatTaken) {
		t.Errorf("dave Sit(0): %v, want ErrSeatTaken", err)
	}
	must(t, dave.Sit(-1))
	if got := h.snap(dave).Me.Seat; got != 1 {
		t.Errorf("dave sat in seat %d, want 1 (seat 0 is held)", got)
	}
	wantHold(t, h, alice, 0, "dhruv", newStakes)
	must(t, alice.Sit(-1))
	if got := h.snap(alice).Me.Seat; got != 0 {
		t.Errorf("alice sat in seat %d, want the held seat 0", got)
	}
}

func TestHeldSeatsFillTheTable(t *testing.T) {
	cfg := settingsConfig()
	cfg.Seats = 2
	h := newHarness(t, cfg, nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(-1))
	must(t, bob.Sit(-1))
	must(t, host.SetTableSettings(newStakes))
	carol := h.connect("key:carol", "carol")
	if err := carol.Sit(-1); !errors.Is(err, ErrTableFull) {
		t.Errorf("carol at a table of held seats: %v, want ErrTableFull", err)
	}
	if err := carol.SitWith(1, SitBuyIn); !errors.Is(err, engine.ErrSeatTaken) {
		t.Errorf("carol in seat 1: %v, want ErrSeatTaken", err)
	}
	must(t, bob.ReleaseSeat())
	must(t, carol.Sit(-1))
	if got := h.snap(carol).Me.Seat; got != 1 {
		t.Errorf("carol sat in seat %d, want the seat 1 that bob gave up", got)
	}
}

// TestHoldReleases checks each way that a hold ends. After it, another
// player can take the seat.
func TestHoldReleases(t *testing.T) {
	cases := []struct {
		name    string
		release func(t *testing.T, h *harness, alice, host *Session)
		closed  bool // the session of alice is closed
	}{
		{"ReleaseSeat", func(t *testing.T, h *harness, alice, _ *Session) { must(t, alice.ReleaseSeat()) }, false},
		{"Stand", func(t *testing.T, h *harness, alice, _ *Session) { must(t, alice.Stand()) }, false},
		{"Close", func(t *testing.T, h *harness, alice, _ *Session) { alice.Close() }, true},
		{"MarkSettled", func(t *testing.T, h *harness, _, host *Session) { must(t, host.MarkSettled()) }, false},
		{"sit elsewhere", func(t *testing.T, h *harness, alice, _ *Session) {
			must(t, alice.Sit(4))
			if got := h.snap(alice).Me.Seat; got != 4 {
				t.Fatalf("alice sat in seat %d, want 4", got)
			}
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, settingsConfig(), nil)
			host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
			alice := h.connect("key:alice", "alice")
			must(t, alice.Sit(2))
			must(t, host.SetTableSettings(newStakes))
			wantHold(t, h, alice, 2, "dhruv", newStakes)

			c.release(t, h, alice, host)
			if !c.closed {
				wantNoHold(t, h, alice)
			}
			h.inRun(func(r *Room) {
				if len(r.held) != 0 {
					t.Errorf("held seats after the release: %+v", r.held)
				}
			})
			dave := h.connect("key:dave", "dave")
			must(t, dave.Sit(2))
			if c.closed {
				return
			}
			// A second call is not an error.
			must(t, alice.ReleaseSeat())
		})
	}
}

// TestLinkPINEndsHold: a new key links to a PIN account that has a held
// seat. The PIN session of that account closes, so the hold ends.
func TestLinkPINEndsHold(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	must(t, h.r.CreatePINAccount("ann", "7395"))
	pin := h.connectWith("pin:ann", "ann", ConnectOptions{})
	must(t, pin.Sit(1))
	must(t, host.SetTableSettings(newStakes))
	wantHold(t, h, pin, 1, "dhruv", newStakes)
	key := h.connectWith(testFP("ann"), "ann-key", ConnectOptions{})
	must(t, key.LinkPIN("ann", "7395"))
	wantNoHold(t, h, key)
	h.inRun(func(r *Room) {
		if len(r.held) != 0 {
			t.Errorf("held seats after LinkPIN: %+v", r.held)
		}
	})
}

// TestDisconnectedPlayerGetsNoHold: a seated player without a session at
// the change stands up, but the room holds no seat, because nobody can
// answer.
func TestDisconnectedPlayerGetsNoHold(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(0))
	must(t, bob.Sit(1))
	// The session of bob ends, but the seat stays: the state of a session
	// that went away while the room kept the seat.
	h.inRun(func(r *Room) { r.dropSession(bob) })
	must(t, host.SetTableSettings(newStakes))
	h.inRun(func(r *Room) {
		if _, ok := r.held[bob.key]; ok {
			t.Error("the room holds a seat for bob, who has no session")
		}
		if r.seated(bob.key) {
			t.Error("bob is still seated")
		}
		if got := r.st.Accounts[bob.key].Bank; got != 1000 {
			t.Errorf("bob bank = %d, want 1000", got)
		}
	})
	wantHold(t, h, alice, 0, "dhruv", newStakes)
	dave := h.connect("key:dave", "dave")
	must(t, dave.Sit(1))
}

// TestSecondChangeUpdatesHold: a player who did not sit again keeps the
// hold, with the stakes of the second change. A player who sat again gets
// a new hold.
func TestSecondChangeUpdatesHold(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	admin2 := h.connectWith("key:erin", "erin", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(1))
	must(t, bob.Sit(3))
	must(t, host.SetTableSettings(newStakes))
	must(t, bob.Sit(-1))

	second := TableSettings{SmallBlind: 50, BigBlind: 100, BuyIn: 5000}
	must(t, admin2.SetTableSettings(second))
	wantHold(t, h, alice, 1, "erin", second)
	wantHold(t, h, bob, 3, "erin", second)
	if !logHas(h.snap(alice), "erin changed the stakes to 50/100, buy-in 5,000 chips (₹1,000). Everyone sits again.") {
		t.Errorf("log = %q", h.snap(alice).Log)
	}
	must(t, alice.SitWith(-1, SitBuyIn))
	if got := seatOf(h.snap(alice).Table, alice.key); got == nil || got.Index != 1 || got.Stack != 5000 {
		t.Errorf("alice seat after the second change = %+v, want seat 1 with 5000", got)
	}
}

// TestSameStakesDoNothing: the same values again stand nobody up.
func TestSameStakesDoNothing(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	must(t, alice.Sit(-1))
	must(t, host.SetTableSettings(settingsOf(h.r.Config())))
	snap := h.snap(alice)
	if sv := seatOf(snap.Table, alice.key); sv == nil || sv.Stack != 1000 {
		t.Errorf("alice after the same values: %+v, want seated with 1000", sv)
	}
	wantNoHold(t, h, alice)
	if logHas(snap, "changed the stakes") || logHas(snap, "dhruv set ") {
		t.Errorf("the same values wrote a log line: %q", snap.Log)
	}
}

// TestStakesChangeNobodySeated keeps the log line of each change when
// nobody sits.
func TestStakesChangeNobodySeated(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	must(t, host.SetTableSettings(newStakes))
	snap := h.snap(alice)
	if !logHas(snap, "dhruv set the buy-in to 2,000 chips (₹400) and the blinds to 25/50") {
		t.Errorf("log = %q", snap.Log)
	}
	if logHas(snap, "Everyone sits again") {
		t.Errorf("a change with nobody seated says that everyone sits again: %q", snap.Log)
	}
	wantNoHold(t, h, alice)
}

// TestNextHandWaitsForTwoAfterChange: the next-hand timer stops at the
// change, and a held seat does not count as seated.
func TestNextHandWaitsForTwoAfterChange(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	h.playPassive(alice, bob)
	if h.snap(alice).NextHandAt.IsZero() {
		t.Fatal("no next hand is scheduled")
	}
	must(t, host.SetTableSettings(newStakes))
	h.inRun(func(r *Room) {
		if !r.nextHandAt.IsZero() {
			t.Errorf("nextHandAt = %v after the change, want zero", r.nextHandAt)
		}
	})
	h.advance(h.r.cfg.NextHandDelay)
	if h.snap(alice).Table.InHand {
		t.Fatal("a hand started after the change with nobody seated")
	}

	// One player sits; the held seat of bob does not count.
	must(t, alice.Sit(-1))
	h.advance(time.Hour)
	snap := h.snap(alice)
	if snap.Table.InHand || !snap.NextHandAt.IsZero() {
		t.Fatalf("one seated player and one held seat: InHand %v NextHandAt %v", snap.Table.InHand, snap.NextHandAt)
	}
	h.inRun(func(r *Room) {
		if r.table.CanStartHand() {
			t.Error("CanStartHand with one seated player and one held seat")
		}
	})

	// The second player sits: the normal pause, then the hand.
	must(t, bob.Sit(-1))
	h.advance(h.r.cfg.NextHandDelay)
	v := h.snap(alice).Table
	if !v.InHand {
		t.Fatal("the hand did not start with 2 seated players")
	}
	if sb, bb := v.Seats[v.SmallBlindSeat].Bet, v.Seats[v.BigBlindSeat].Bet; sb != 25 || bb != 50 {
		t.Errorf("posted blinds = %d/%d, want 25/50", sb, bb)
	}
}

// TestNextHandTimerDoesNotDealToOne: a timer that is due after the change
// does not deal to the one player who sat again. A held seat is not a seat
// of the engine, and the engine refuses a deal to fewer than 2 eligible
// players. The test does not isolate the CanStartHand check in tick: the
// engine refuses the same deal, so that check alone cannot make it fail.
func TestNextHandTimerDoesNotDealToOne(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	h.playPassive(alice, bob)
	must(t, host.SetTableSettings(newStakes))
	must(t, alice.Sit(-1))
	before := h.snap(alice).Table.HandNumber
	// A due timer, as if the change came during the tick.
	h.inRun(func(r *Room) { r.nextHandAt = r.now() })
	h.advance(time.Second)
	if v := h.snap(alice).Table; v.InHand || v.HandNumber != before {
		t.Fatalf("a due timer dealt hand #%d to one seated player (InHand %v; hand #%d before)", v.HandNumber, v.InHand, before)
	}
}

// TestManualStartWaitsAfterChange: with ManualStart, the room waits for a
// Start again after the change.
func TestManualStartWaitsAfterChange(t *testing.T) {
	cfg := manualConfig()
	cfg.ChipsPerUnit = 5
	h := newHarness(t, cfg, stackedDeck(splitDeck))
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob := startManual(t, h)
	h.playPassive(alice, bob)
	must(t, host.SetTableSettings(newStakes))
	checkWaiting(t, h.snap(alice))
	must(t, alice.Sit(-1))
	must(t, bob.Sit(-1))
	h.advance(time.Hour)
	checkWaiting(t, h.snap(alice))
	must(t, alice.Start())
	h.advance(startDelayCap)
	if !h.snap(alice).Table.InHand {
		t.Fatal("the hand did not start after G")
	}
}

// TestSeatedAdminGetsHold: the admin who changes the stakes also stands up
// and gets the notice. Each notice is only in the snapshot of its owner.
func TestSeatedAdminGetsHold(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	dave := h.connect("key:dave", "dave")
	must(t, host.Sit(4))
	must(t, alice.Sit(2))
	must(t, host.SetTableSettings(newStakes))
	wantHold(t, h, host, 4, "dhruv", newStakes)
	wantHold(t, h, alice, 2, "dhruv", newStakes)
	wantNoHold(t, h, dave)
	if got := h.snap(host).Me.Bank; got != 1000 {
		t.Errorf("host bank = %d, want 1000", got)
	}
	// The snapshot of dave does not name a held seat anywhere.
	snap := h.snap(dave)
	for _, l := range snap.Log {
		if strings.Contains(l, "seat 4") || strings.Contains(l, "seat 2") {
			t.Errorf("a log line names a held seat: %q", l)
		}
	}
}
