package engine

import "testing"

// Batch-17 tests: Table.SetBlinds.

func TestSetBlindsAppliesFromNextHand(t *testing.T) {
	tb := newTestTable(t, 5, 10, 3, []int64{1000, 1000, 1000})
	must(t, tb.StartHand())
	mustFail(t, tb.SetBlinds(10, 20), ErrHandRunning)
	if v := tb.View(""); v.SmallBlind != 5 || v.BigBlind != 10 {
		t.Fatalf("blinds after a refused change = %d/%d, want 5/10", v.SmallBlind, v.BigBlind)
	}
	for tb.InHand() {
		id, _ := tb.ToAct()
		must(t, tb.Act(id, Action{Type: Fold}))
	}
	if got := tb.View("").Result.BigBlind; got != 10 {
		t.Fatalf("Result.BigBlind of the first hand = %d, want 10", got)
	}

	must(t, tb.SetBlinds(10, 20))
	v := tb.View("")
	if v.SmallBlind != 10 || v.BigBlind != 20 {
		t.Errorf("View blinds after the change = %d/%d, want 10/20", v.SmallBlind, v.BigBlind)
	}
	if v.Result.BigBlind != 10 {
		t.Errorf("the ended hand changed its big blind to %d", v.Result.BigBlind)
	}

	must(t, tb.StartHand())
	v = tb.View("")
	if sb, bb := v.Seats[v.SmallBlindSeat].Bet, v.Seats[v.BigBlindSeat].Bet; sb != 10 || bb != 20 {
		t.Errorf("posted blinds = %d/%d, want 10/20", sb, bb)
	}
	if v.CurrentBet != 20 || v.MinRaiseTo != 40 {
		t.Errorf("current bet %d, min raise to %d; want 20 and 40", v.CurrentBet, v.MinRaiseTo)
	}
}

func TestSetBlindsRefusesBadValues(t *testing.T) {
	tb := newTestTable(t, 5, 10, 2, []int64{1000, 1000})
	mustFail(t, tb.SetBlinds(0, 10), ErrBadConfig)
	mustFail(t, tb.SetBlinds(-1, 10), ErrBadConfig)
	mustFail(t, tb.SetBlinds(20, 10), ErrBadConfig)
	if v := tb.View(""); v.SmallBlind != 5 || v.BigBlind != 10 {
		t.Errorf("blinds after refused changes = %d/%d, want 5/10", v.SmallBlind, v.BigBlind)
	}
	must(t, tb.SetBlinds(7, 7)) // a big blind the same as the small blind is legal
}

func TestSetBlindsRefusedDuringRunout(t *testing.T) {
	tb := newRunoutTable(t, true, 5, 10, 2, []int64{100, 100})
	must(t, tb.StartHand())
	for !tb.RunoutPending() {
		id, ok := tb.ToAct()
		if !ok {
			t.Fatal("no run-out")
		}
		must(t, tb.Act(id, Action{Type: AllIn}))
	}
	mustFail(t, tb.SetBlinds(10, 20), ErrHandRunning)
}
