package server

// Batch 18: the friendly game. TableSettings.Friendly switches the table
// to play chips, and nothing counts: no bank, buy-in count, stat, seated
// time or settle-up changes.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// setFriendly switches the mode of the table with the live stakes.
func setFriendly(t *testing.T, h *harness, admin *Session, on bool) {
	t.Helper()
	ts := h.snap(admin).Settings
	ts.Friendly = on
	must(t, admin.SetTableSettings(ts))
}

// playOf returns a copy of the play ledger of s, and false when s has none.
func (h *harness) playOf(s *Session) (playLedger, bool) {
	h.t.Helper()
	var out playLedger
	var ok bool
	h.inRun(func(r *Room) {
		if l := r.play[s.key]; l != nil {
			out, ok = *l, true
		}
	})
	return out, ok
}

// accountJSON returns every field of the account of key, as JSON. It is a
// deep copy, so a later change of a map or a pointer in the account does
// not change it.
func accountJSON(h *harness, key string) string {
	h.t.Helper()
	var out string
	h.inRun(func(r *Room) {
		data, err := json.Marshal(r.st.Accounts[key])
		if err != nil {
			h.t.Error(err)
		}
		out = string(data)
	})
	return out
}

// moneyFields are the real money fields of an account.
type moneyFields struct {
	Bank, BoughtChips int64
	BuyIns, Total     int
}

func moneyOf(h *harness, s *Session) moneyFields {
	h.t.Helper()
	a := h.acct(s)
	return moneyFields{Bank: a.Bank, BoughtChips: a.BoughtChips, BuyIns: a.BuyIns, Total: a.TotalBuyIns}
}

// allInHand plays one heads-up hand of bustDeck: the player to act goes
// all-in and the other calls, so one player busts at a showdown. It
// returns the winner and the busted player.
func allInHand(t *testing.T, h *harness, alice, bob *Session) (winner, busted *Session) {
	t.Helper()
	actor, other := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.AllIn}))
	must(t, other.Act(engine.Action{Type: engine.Call}))
	snap := h.snap(alice)
	if snap.Table.InHand {
		t.Fatal("the all-in hand did not end")
	}
	for _, p := range []*Session{alice, bob} {
		if seatOf(snap.Table, p.key).Stack == 0 {
			busted = p
		} else {
			winner = p
		}
	}
	if busted == nil {
		t.Fatalf("nobody busted: %+v", snap.Table.Result)
	}
	return winner, busted
}

// friendlyPair connects an admin and two players. The table is in a
// friendly game, and alice and bob sit with a free buy-in. The first hand
// waits for the next-hand timer.
func friendlyPair(t *testing.T, h *harness) (host, alice, bob *Session) {
	t.Helper()
	host = h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice = h.connect("key:alice", "alice")
	bob = h.connect("key:bob", "bob")
	setFriendly(t, h, host, true)
	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, bob.SitWith(-1, SitBuyIn))
	return host, alice, bob
}

func TestFriendlyAdminOnly(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	bob := h.connect("key:bob", "bob")
	ts := h.snap(bob).Settings
	ts.Friendly = true
	if err := bob.SetTableSettings(ts); !errors.Is(err, ErrNotAdmin) {
		t.Errorf("non-admin: %v, want ErrNotAdmin", err)
	}
	if h.snap(bob).Settings.Friendly {
		t.Error("a refused change started a friendly game")
	}
	must(t, host.SetTableSettings(ts))
	if got := h.snap(bob).Settings; got != ts {
		t.Errorf("bob sees %+v, want %+v", got, ts)
	}
}

func TestFriendlyRefusedDuringHand(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	ts := h.snap(host).Settings
	ts.Friendly = true
	if err := host.SetTableSettings(ts); !errors.Is(err, ErrHandLive) {
		t.Fatalf("during a hand: %v, want ErrHandLive", err)
	}
	if h.snap(alice).Settings.Friendly {
		t.Error("a refused change started a friendly game")
	}
	h.playPassive(alice, bob)
	must(t, host.SetTableSettings(ts))
	if !h.snap(alice).Settings.Friendly {
		t.Error("the change between hands did not start a friendly game")
	}
}

// A change of the mode stands everyone up with held seats, as a change of
// the stakes does. The real stacks go to the real banks.
func TestFriendlyStandsEveryoneUp(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob, carol := threeAfterHand(t, h)
	players := []*Session{alice, bob, carol}
	seats, want := map[string]int{}, map[string]int64{}
	v := h.snap(alice).Table
	for _, p := range players {
		sv := seatOf(v, p.key)
		seats[p.key] = sv.Index
		want[p.key] = h.acct(p).Bank + sv.Stack
	}
	_, sumBefore := chipTotals(h)

	setFriendly(t, h, host, true)
	ts := h.snap(host).Settings
	if !ts.Friendly {
		t.Fatal("Settings.Friendly is false after the change")
	}
	if n := seatedIn(h.snap(alice).Table); n != 0 {
		t.Errorf("%d players are seated after the change, want 0", n)
	}
	for _, p := range players {
		if got := h.acct(p).Bank; got != want[p.key] {
			t.Errorf("%s real bank = %d, want %d", p.name, got, want[p.key])
		}
		if got := h.snap(p).Me.Bank; got != 0 {
			t.Errorf("%s Me.Bank = %d, want the play bank 0", p.name, got)
		}
		wantHold(t, h, p, seats[p.key], "dhruv", ts)
		if n := h.snap(p).Me.Resit; n != nil && n.EndedFriendly {
			t.Errorf("%s: EndedFriendly is true at the start of a friendly game", p.name)
		}
	}
	_, sumAfter := chipTotals(h)
	if sumAfter != sumBefore {
		t.Errorf("real chips: %d before, %d after", sumBefore, sumAfter)
	}
	if !logHas(h.snap(alice), "dhruv started a friendly game: play chips, nothing counts. Everyone sits again.") {
		t.Errorf("no start line in the log:\n%s", strings.Join(h.snap(alice).Log, "\n"))
	}

	// The held seat takes the player back with free play chips.
	must(t, alice.SitWith(-1, SitWholeBank))
	if sv := seatOf(h.snap(alice).Table, alice.key); sv == nil || sv.Index != seats[alice.key] || sv.Stack != 1000 {
		t.Errorf("alice sits at %+v, want seat %d with 1000 play chips", sv, seats[alice.key])
	}
	if got := h.acct(alice).Bank; got != want[alice.key] {
		t.Errorf("alice real bank after a friendly sit = %d, want %d", got, want[alice.key])
	}

	// The end of the friendly game stands everyone up again, and the
	// notice says that real money counts again.
	setFriendly(t, h, host, false)
	if n := h.snap(alice).Me.Resit; n == nil || !n.EndedFriendly || n.Settings.Friendly {
		t.Errorf("alice Me.Resit = %+v, want EndedFriendly", n)
	}
	if n := h.snap(bob).Me.Resit; n == nil || !n.EndedFriendly {
		t.Errorf("bob Me.Resit = %+v, want EndedFriendly (a kept hold)", n)
	}
	// A next change in the real game keeps the note until the player sits.
	must(t, host.SetTableSettings(newStakes))
	if n := h.snap(bob).Me.Resit; n == nil || !n.EndedFriendly || n.Settings != newStakes {
		t.Errorf("bob Me.Resit after a next change = %+v, want EndedFriendly with %+v", n, newStakes)
	}
	if !logHas(h.snap(alice), "dhruv ended the friendly game. Real money counts again. Everyone sits again.") {
		t.Errorf("no end line in the log:\n%s", strings.Join(h.snap(alice).Log, "\n"))
	}
}

// In a friendly game, a sit, a rebuy and a top-up give free play chips.
// The real bank, BuyIns, BoughtChips and TotalBuyIns do not change.
func TestFriendlySitRebuyTopUpLeaveRealLedger(t *testing.T) {
	h := newHarness(t, settingsConfig(), stackedDeck(bustDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	h.giveBank(alice, 3000)
	setFriendly(t, h, host, true)
	realA, realB := moneyOf(h, alice), moneyOf(h, bob)

	// SitWholeBank with an empty play bank gives a free buy-in: not the
	// real bank of 3,000.
	must(t, alice.SitWith(-1, SitWholeBank))
	must(t, bob.SitWith(-1, SitBuyIn))
	for _, p := range []*Session{alice, bob} {
		if got := seatOf(h.snap(p).Table, p.key).Stack; got != 1000 {
			t.Errorf("%s stack = %d, want 1000 play chips", p.name, got)
		}
		if l, _ := h.playOf(p); l != (playLedger{BuyIns: 1, BoughtChips: 1000}) {
			t.Errorf("%s play ledger = %+v", p.name, l)
		}
	}
	h.advance(h.r.cfg.NextHandDelay)
	winner, busted := allInHand(t, h, alice, bob)

	// Rebuy: free play chips, the same amount as in a real game.
	must(t, busted.Rebuy())
	if got := seatOf(h.snap(busted).Table, busted.key).Stack; got != 1000 {
		t.Errorf("stack after a rebuy = %d, want 1000", got)
	}
	if l, _ := h.playOf(busted); l != (playLedger{BuyIns: 2, BoughtChips: 2000}) {
		t.Errorf("play ledger after a rebuy = %+v", l)
	}

	// Stand-up: the play stack goes to the play bank.
	must(t, winner.Stand())
	if l, _ := h.playOf(winner); l != (playLedger{Bank: 2000, BuyIns: 1, BoughtChips: 1000}) {
		t.Errorf("play ledger after a stand-up = %+v", l)
	}
	if got := h.snap(winner).Me.Bank; got != 2000 {
		t.Errorf("Me.Bank = %d, want the play bank 2000", got)
	}

	// Top-up: the bank first, then free chips for the rest.
	h.inRun(func(r *Room) { r.play[winner.key].Bank = 300 })
	must(t, winner.SitWith(-1, SitBuyIn))
	if got := seatOf(h.snap(winner).Table, winner.key).Stack; got != 1000 {
		t.Errorf("stack after a top-up = %d, want 1000", got)
	}
	if l, _ := h.playOf(winner); l != (playLedger{Bank: 0, BuyIns: 2, BoughtChips: 1700}) {
		t.Errorf("play ledger after a top-up = %+v", l)
	}

	if got := moneyOf(h, alice); got != realA {
		t.Errorf("alice real money %+v, want %+v", got, realA)
	}
	if got := moneyOf(h, bob); got != realB {
		t.Errorf("bob real money %+v, want %+v", got, realB)
	}
}

// The end of a friendly game deletes the play ledgers, and the next sit
// takes the real bank again.
func TestFriendlyOffClearsPlayLedger(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	h.giveBank(alice, 3000)
	setFriendly(t, h, host, true)
	must(t, alice.SitWith(-1, SitBuyIn))
	setFriendly(t, h, host, false) // alice stands up: 1000 to the play bank, then the ledger goes
	if l, ok := h.playOf(alice); ok {
		t.Errorf("play ledger after the end = %+v, want none", l)
	}
	h.inRun(func(r *Room) {
		if len(r.play) != 0 {
			t.Errorf("%d play ledgers stay after the end", len(r.play))
		}
	})
	if got := h.snap(alice).Me.Bank; got != 3000 {
		t.Errorf("Me.Bank = %d, want the real bank 3000", got)
	}
	must(t, alice.SitWith(-1, SitWholeBank))
	if got := seatOf(h.snap(alice).Table, alice.key).Stack; got != 3000 {
		t.Errorf("stack = %d, want the real bank 3000", got)
	}
	if got := moneyOf(h, alice); got != (moneyFields{Bank: 0, BoughtChips: 3000, BuyIns: 1, Total: 1}) {
		t.Errorf("real money after the sit = %+v", got)
	}
}

// A full friendly hand to a showdown changes no field of any account, and
// the time at the table does not count. The hand counter goes on.
func TestFriendlyHandChangesNoAccount(t *testing.T) {
	h := newHarness(t, settingsConfig(), stackedDeck(bustDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	// A real hand first, so that the stats are not all zero.
	alice, bob := startHeadsUp(t, h)
	actor, _ := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.Fold}))
	setFriendly(t, h, host, true)
	before := map[string]string{}
	for _, p := range []*Session{alice, bob, host} {
		before[p.key] = accountJSON(h, p.key)
	}
	var hand int
	h.inRun(func(r *Room) { hand = r.table.HandNumber() })

	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, bob.SitWith(-1, SitBuyIn))
	h.advance(h.r.cfg.NextHandDelay)
	h.advance(20 * time.Second) // seated time in a friendly game
	allInHand(t, h, alice, bob)
	h.advance(30 * time.Second)
	for _, p := range []*Session{alice, bob} {
		_ = p.Stand()
	}
	h.advance(5 * time.Second)

	for _, p := range []*Session{alice, bob, host} {
		if got := accountJSON(h, p.key); got != before[p.key] {
			t.Errorf("%s account changed in a friendly hand:\nbefore %s\nafter  %s", p.name, before[p.key], got)
		}
	}
	h.inRun(func(r *Room) {
		if got := r.table.HandNumber(); got != hand+1 {
			t.Errorf("hand number = %d, want %d", got, hand+1)
		}
	})
}

// The state file after a friendly hand holds only the real chips, also
// when the server stops with players at the table.
func TestFriendlyStateFileRealOnly(t *testing.T) {
	cfg := settingsConfig()
	cfg.StatePath = filepath.Join(t.TempDir(), "state.json")
	h := newHarness(t, cfg, stackedDeck(bustDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	actor, _ := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.Fold}))
	setFriendly(t, h, host, true)
	want := map[string]moneyFields{alice.key: moneyOf(h, alice), bob.key: moneyOf(h, bob)}

	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, bob.SitWith(-1, SitBuyIn))
	h.advance(h.r.cfg.NextHandDelay)
	allInHand(t, h, alice, bob)
	h.stop() // The players still sit with play chips.

	saved, err := loadLedger(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	for key, w := range want {
		a := saved[key]
		if a == nil {
			t.Fatalf("no saved account %s", key)
		}
		if got := (moneyFields{a.Bank, a.BoughtChips, a.BuyIns, a.TotalBuyIns}); got != w {
			t.Errorf("%s saved %+v, want the real %+v", key, got, w)
		}
	}

	h2 := newHarness(t, cfg, nil)
	a2 := h2.connect(alice.ident, "alice")
	snap := h2.snap(a2)
	if snap.Settings.Friendly {
		t.Error("a restart keeps the friendly game")
	}
	if snap.Me.Bank != want[alice.key].Bank {
		t.Errorf("bank after a restart = %d, want %d", snap.Me.Bank, want[alice.key].Bank)
	}
}

// A crash during a friendly hand loses the play chips and keeps the real
// banks exactly: the state file of the live hand has no play chip.
func TestFriendlyCrashKeepsRealBanks(t *testing.T) {
	dir := t.TempDir()
	cfg := settingsConfig()
	cfg.StatePath = filepath.Join(dir, "state.json")
	h := newHarness(t, cfg, nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	h.playPassive(alice, bob)
	setFriendly(t, h, host, true)
	want := map[string]moneyFields{alice.key: moneyOf(h, alice), bob.key: moneyOf(h, bob)}
	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, bob.SitWith(-1, SitBuyIn))
	h.advance(h.r.cfg.NextHandDelay)
	if !h.snap(alice).Table.InHand {
		t.Fatal("the friendly hand did not start")
	}
	actor, _ := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.Raise, Amount: 100}))
	h.inRun(func(r *Room) { r.save() }) // the last save before the crash

	// The crash: the room never saves again. A new server reads a copy of
	// the file.
	data, err := os.ReadFile(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	crash := cfg
	crash.StatePath = filepath.Join(dir, "crash", "state.json")
	if err := os.MkdirAll(filepath.Dir(crash.StatePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crash.StatePath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := loadLedger(crash.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	for key, w := range want {
		a := saved[key]
		if got := (moneyFields{a.Bank, a.BoughtChips, a.BuyIns, a.TotalBuyIns}); got != w {
			t.Errorf("%s saved %+v during a friendly hand, want the real %+v", key, got, w)
		}
	}
	h2 := newHarness(t, crash, nil)
	for _, p := range []*Session{alice, bob} {
		s2 := h2.connect(p.ident, p.name)
		snap := h2.snap(s2)
		if snap.Settings.Friendly || snap.Me.Bank != want[p.key].Bank || snap.Me.Seat != -1 {
			t.Errorf("%s after the crash: friendly %v, bank %d, seat %d; want a real bank of %d",
				p.name, snap.Settings.Friendly, snap.Me.Bank, snap.Me.Seat, want[p.key].Bank)
		}
	}
	h2.inRun(func(r *Room) {
		if len(r.play) != 0 {
			t.Errorf("%d play ledgers after the crash", len(r.play))
		}
	})
}

// statsNoFlags returns the stats rows without the online and seat flags.
func statsNoFlags(rows []PlayerStats) []PlayerStats {
	out := cloneStats(rows)
	for i := range out {
		out[i].Online, out[i].Playing = false, false
	}
	return out
}

// Settle-up and the stats rows show the real values in both modes.
func TestFriendlySettlementUnchanged(t *testing.T) {
	h := newHarness(t, settingsConfig(), stackedDeck(bustDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	actor, _ := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.Raise, Amount: 100}))
	next, _ := h.toAct(alice, bob)
	must(t, next.Act(engine.Action{Type: engine.Fold}))
	settle := h.snap(alice).Settle
	stats := statsNoFlags(h.snap(alice).Stats)
	if len(settle.Balances) == 0 {
		t.Fatal("the real hand left no balances: the test checks nothing")
	}

	setFriendly(t, h, host, true)
	check := func(when string) {
		t.Helper()
		snap := h.snap(alice)
		if !reflect.DeepEqual(snap.Settle, settle) {
			t.Errorf("%s: Settle = %+v, want %+v", when, snap.Settle, settle)
		}
		if got := statsNoFlags(snap.Stats); !reflect.DeepEqual(got, stats) {
			t.Errorf("%s: Stats = %+v, want %+v", when, got, stats)
		}
	}
	check("after the start")
	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, bob.SitWith(-1, SitBuyIn))
	h.nextHand(alice)
	check("during a friendly hand")
	allInHand(t, h, alice, bob)
	check("after a friendly hand")
	setFriendly(t, h, host, false)
	check("after the end")
}

// The leaderboard shows the play ledger in a friendly game, and the real
// nets after it.
func TestFriendlyLeaderboard(t *testing.T) {
	h := newHarness(t, settingsConfig(), stackedDeck(bustDeck))
	host, alice, bob := friendlyPair(t, h)
	h.advance(h.r.cfg.NextHandDelay)
	winner, busted := allInHand(t, h, alice, bob)
	snap := h.snap(alice)
	if st, _ := standing(snap, winner.name); st.Net != 1000 || st.BuyIns != 1 {
		t.Errorf("winner play standing = %+v, want net 1000 and 1 buy-in", st)
	}
	if st, _ := standing(snap, busted.name); st.Net != -1000 || st.BuyIns != 1 {
		t.Errorf("busted play standing = %+v, want net -1000 and 1 buy-in", st)
	}
	must(t, busted.Rebuy())
	if st, _ := standing(h.snap(alice), busted.name); st.Net != -1000 || st.BuyIns != 2 {
		t.Errorf("play standing after a rebuy = %+v, want net -1000 and 2 buy-ins", st)
	}

	setFriendly(t, h, host, false)
	snap = h.snap(alice)
	for _, p := range []*Session{alice, bob} {
		if st, _ := standing(snap, p.name); st.Net != 0 || st.BuyIns != 0 {
			t.Errorf("%s real standing = %+v, want net 0 and 0 buy-ins", p.name, st)
		}
	}
}

// Each start is a real game.
func TestFriendlyRestartIsReal(t *testing.T) {
	cfg := settingsConfig()
	cfg.StatePath = filepath.Join(t.TempDir(), "state.json")
	h := newHarness(t, cfg, nil)
	_, alice, _ := friendlyPair(t, h)
	h.stop()
	h2 := newHarness(t, cfg, nil)
	a2 := h2.connect(alice.ident, "alice")
	if h2.snap(a2).Settings.Friendly {
		t.Fatal("the friendly game survives a restart")
	}
	must(t, a2.SitWith(-1, SitBuyIn))
	if got := moneyOf(h2, a2); got != (moneyFields{BoughtChips: 1000, BuyIns: 1, Total: 1}) {
		t.Errorf("real money after a sit = %+v, want a real buy-in", got)
	}
}

// The same values again change nothing: no stand-up and no log line.
func TestFriendlySameValues(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host, alice, _ := friendlyPair(t, h)
	lines := len(h.snap(alice).Log)
	setFriendly(t, h, host, true)
	snap := h.snap(alice)
	if len(snap.Log) != lines {
		t.Errorf("the same values wrote a log line: %q", snap.Log[len(snap.Log)-1])
	}
	if snap.Me.Seat < 0 {
		t.Error("the same values stood alice up")
	}
}

// One call can change the mode and the stakes. The log line names both,
// and the stakes of a friendly game have no money.
func TestFriendlyWithStakes(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	must(t, alice.SitWith(-1, SitBuyIn))
	ts := newStakes
	ts.Friendly = true
	must(t, host.SetTableSettings(ts))
	snap := h.snap(alice)
	if snap.Settings != ts {
		t.Errorf("settings = %+v, want %+v", snap.Settings, ts)
	}
	wantHold(t, h, alice, 0, "dhruv", ts)
	if want := "dhruv started a friendly game at 25/50, buy-in 2,000 chips: play chips, nothing counts. Everyone sits again."; !logHas(snap, want) {
		t.Errorf("no line %q in the log:\n%s", want, strings.Join(snap.Log, "\n"))
	}
	must(t, alice.SitWith(-1, SitBuyIn))
	if got := seatOf(h.snap(alice).Table, alice.key).Stack; got != 2000 {
		t.Errorf("stack = %d, want the new buy-in of 2000 play chips", got)
	}

	// A change of the stakes in a friendly game: chips only, no money.
	ts.BuyIn = 3000
	must(t, host.SetTableSettings(ts))
	if want := "dhruv changed the stakes to 25/50, buy-in 3,000 chips. Everyone sits again."; !logHas(h.snap(alice), want) {
		t.Errorf("no line %q in the log:\n%s", want, strings.Join(h.snap(alice).Log, "\n"))
	}
	ts.Friendly, ts.BuyIn = false, 1000
	must(t, host.SetTableSettings(ts))
	if want := "dhruv ended the friendly game. Real money counts again at 25/50, buy-in 1,000 chips (₹200)."; !logHas(h.snap(alice), want) {
		t.Errorf("no line %q in the log:\n%s", want, strings.Join(h.snap(alice).Log, "\n"))
	}
}

func TestFriendlyLogLines(t *testing.T) {
	real := TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1000}
	fr := real
	fr.Friendly = true
	frStakes := TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2000, Friendly: true}
	for _, c := range []struct {
		old, ts TableSettings
		stood   bool
		want    string
	}{
		{real, fr, true, "dhruv started a friendly game: play chips, nothing counts. Everyone sits again."},
		{real, fr, false, "dhruv started a friendly game: play chips, nothing counts."},
		{fr, real, true, "dhruv ended the friendly game. Real money counts again. Everyone sits again."},
		{fr, real, false, "dhruv ended the friendly game. Real money counts again."},
		{real, frStakes, false, "dhruv started a friendly game at 10/20, buy-in 2,000 chips: play chips, nothing counts."},
		{frStakes, real, true, "dhruv ended the friendly game. Real money counts again at 5/10, buy-in 1,000 chips (₹200). Everyone sits again."},
	} {
		if got := friendlyLine("dhruv", c.old, c.ts, c.stood, 5, "₹"); got != c.want {
			t.Errorf("friendlyLine(%+v -> %+v, %v) = %q, want %q", c.old, c.ts, c.stood, got, c.want)
		}
	}
	if got, want := settingsLine("dhruv", fr, frStakes, 5, "₹"), "dhruv set the buy-in to 2,000 chips and the blinds to 10/20"; got != want {
		t.Errorf("settingsLine in a friendly game = %q, want %q", got, want)
	}
	if got, want := resitLine("dhruv", frStakes, 5, "₹"), "dhruv changed the stakes to 10/20, buy-in 2,000 chips. Everyone sits again."; got != want {
		t.Errorf("resitLine in a friendly game = %q, want %q", got, want)
	}

	// In the room: nobody sits, so the line has no "Everyone sits again".
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	setFriendly(t, h, host, true)
	setFriendly(t, h, host, false)
	log := h.snap(host).Log
	if n := len(log); n < 2 || log[n-2] != "dhruv started a friendly game: play chips, nothing counts." ||
		log[n-1] != "dhruv ended the friendly game. Real money counts again." {
		t.Errorf("log = %q", log)
	}
}

// LinkPIN adds the play ledger of the new key to the play ledger of the
// PIN account, as the rule in DESIGN.md says.
func TestFriendlyLinkPIN(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	must(t, h.r.CreatePINAccount("pa", "4826"))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	setFriendly(t, h, host, true)
	pa, err := h.r.ConnectWith("pin:pa", "pa", ConnectOptions{})
	must(t, err)
	must(t, pa.SitWith(-1, SitBuyIn))
	must(t, pa.Stand()) // pa: play bank 1000, 1 play buy-in
	pa.Close()

	laptop := h.connectWith("key:laptop", "laptop", ConnectOptions{Host: true})
	must(t, laptop.SitWith(-1, SitBuyIn))
	must(t, laptop.Stand()) // laptop: play bank 1000, 1 play buy-in
	oldKey := laptop.key
	if !h.snap(laptop).Me.CanLink {
		t.Fatal("a key with only friendly hands cannot link: its account must stay fresh")
	}
	must(t, laptop.LinkPIN("pa", "4826"))
	l, _ := h.playOf(laptop)
	if l != (playLedger{Bank: 2000, BuyIns: 2, BoughtChips: 2000}) {
		t.Errorf("play ledger of the PIN account = %+v, want the two ledgers added", l)
	}
	h.inRun(func(r *Room) {
		if r.play[oldKey] != nil {
			t.Error("the play ledger of the old key stays")
		}
	})
	if got := h.snap(laptop).Me.Bank; got != 2000 {
		t.Errorf("Me.Bank = %d, want the play bank 2000", got)
	}
}

// MarkSettled settles the real money only: the play ledger stays.
func TestFriendlyMarkSettledKeepsPlay(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host, alice, _ := friendlyPair(t, h)
	before, _ := h.playOf(alice)
	must(t, host.MarkSettled())
	l, _ := h.playOf(alice)
	if want := (playLedger{Bank: before.Bank + 1000, BuyIns: before.BuyIns, BoughtChips: before.BoughtChips}); l != want {
		t.Errorf("play ledger after a settle = %+v, want %+v (the stack went to the play bank)", l, want)
	}
	if !h.snap(alice).Settings.Friendly {
		t.Error("a settle ended the friendly game")
	}
}

// A sit that the client sent for one mode never lands in the other mode.
// The host can end a friendly game just before the sit arrives: then the
// player does not sit, and the real bank, the buy-ins and BoughtChips do
// not change.
func TestFriendlySitWithModeRefusesOtherMode(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	setFriendly(t, h, host, true)
	setFriendly(t, h, host, false) // the sit of alice comes after this change
	before := accountJSON(h, alice.key)
	for _, c := range []SitChoice{SitBuyIn, SitWholeBank} {
		if err := alice.SitWithMode(-1, c, true); !errors.Is(err, ErrModeChanged) {
			t.Errorf("choice %d: friendly sit in a real game: %v, want ErrModeChanged", c, err)
		}
	}
	if seatOf(h.snap(alice).Table, alice.key) != nil {
		t.Error("alice sits after a refused sit")
	}
	if got := accountJSON(h, alice.key); got != before {
		t.Errorf("the account changed:\n%s\nwant\n%s", got, before)
	}

	// The other way: a sit for a real game in a friendly game.
	setFriendly(t, h, host, true)
	if err := alice.SitWithMode(-1, SitBuyIn, false); !errors.Is(err, ErrModeChanged) {
		t.Errorf("real sit in a friendly game: %v, want ErrModeChanged", err)
	}
	if _, ok := h.playOf(alice); ok {
		t.Error("a refused sit made a play ledger")
	}

	// The same mode sits as SitWith does.
	must(t, alice.SitWithMode(-1, SitBuyIn, true))
	if got := seatOf(h.snap(alice).Table, alice.key).Stack; got != 1000 {
		t.Errorf("stack = %d, want 1000 play chips", got)
	}
	if err := alice.SitWithMode(-1, SitChoice(9), true); !errors.Is(err, errBadSitChoice) {
		t.Errorf("unknown choice: %v", err)
	}
}

// LinkPIN during a live friendly hand also moves the chips that the new key
// put in before it stood up. The PIN account then has a play net of 0 until
// the hand ends, and the play nets still sum to zero.
func TestFriendlyLinkPINAfterStandInHand(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	must(t, h.r.CreatePINAccount("pa", "4826"))
	_, alice, bob := friendlyPair(t, h)
	laptop := h.connectWith("key:laptop", "laptop", ConnectOptions{Host: true})
	must(t, laptop.SitWith(-1, SitBuyIn))
	h.advance(h.r.cfg.NextHandDelay)
	v := h.snap(laptop).Table
	if !v.InHand {
		t.Fatal("the hand did not start")
	}
	if seatOf(v, laptop.key).Committed == 0 {
		// laptop has no blind, so it is on the button and acts first.
		if actor, _ := h.toAct(laptop, alice, bob); actor != laptop {
			t.Fatal("laptop has no blind but does not act first")
		}
		must(t, laptop.Act(engine.Action{Type: engine.Call}))
	}
	must(t, laptop.Stand())
	oldKey := laptop.key
	if !h.snap(laptop).Table.InHand {
		t.Fatal("the hand ended when laptop stood up")
	}
	must(t, laptop.LinkPIN("pa", "4826"))

	snap := h.snap(laptop)
	if !snap.Table.InHand {
		t.Fatal("the hand ended before the check")
	}
	if st, ok := standing(snap, "pa"); !ok || st.Net != 0 {
		t.Errorf("pa standing during the hand = %+v (found %v), want net 0", st, ok)
	}
	var sum int64
	for _, st := range snap.Leaderboard {
		sum += st.Net
	}
	if sum != 0 {
		t.Errorf("play nets sum to %d during the hand, want 0", sum)
	}
	h.inRun(func(r *Room) {
		if c, ok := r.leftInHand[oldKey]; ok {
			t.Errorf("leftInHand keeps %d chips under the old key", c)
		}
		if r.leftInHand[laptop.key] == 0 {
			t.Error("leftInHand has no chips under the PIN account")
		}
	})
}
