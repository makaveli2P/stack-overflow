package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch-17 tests: the table settings of the host (Session.SetTableSettings).

// settingsConfig is testConfig with the money rate of the real server:
// 5 chips are ₹1.
func settingsConfig() Config {
	cfg := testConfig()
	cfg.ChipsPerUnit = 5
	cfg.Currency = "₹"
	return cfg
}

// liveSettings returns the table settings that the snapshot of s shows, and
// fails when Snapshot.Settings, Snapshot.Config and the table view do not
// agree.
func liveSettings(t *testing.T, h *harness, s *Session) TableSettings {
	t.Helper()
	snap := h.snap(s)
	ts := snap.Settings
	if c := snap.Config; c.SmallBlind != ts.SmallBlind || c.BigBlind != ts.BigBlind || c.StartingStack != ts.BuyIn {
		t.Errorf("Snapshot.Config %d/%d buy-in %d does not match Snapshot.Settings %+v",
			c.SmallBlind, c.BigBlind, c.StartingStack, ts)
	}
	if v := snap.Table; v.SmallBlind != ts.SmallBlind || v.BigBlind != ts.BigBlind {
		t.Errorf("table view blinds %d/%d do not match Snapshot.Settings %+v", v.SmallBlind, v.BigBlind, ts)
	}
	return ts
}

func TestSetTableSettingsAdminOnly(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	bob := h.connect("key:bob", "bob")
	want := TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 1000}
	if err := bob.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}); !errors.Is(err, ErrNotAdmin) {
		t.Errorf("non-admin: %v, want ErrNotAdmin", err)
	}
	if got := liveSettings(t, h, bob); got != want {
		t.Errorf("settings after a refused change = %+v, want %+v", got, want)
	}
	if logHas(h.snap(bob), " set the ") {
		t.Error("a refused change wrote a log line")
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}))
	if got := liveSettings(t, h, bob); got != (TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}) {
		t.Errorf("bob sees %+v after the host change", got)
	}
}

func TestSetTableSettingsRefusedDuringHand(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	if err := host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}); !errors.Is(err, ErrHandLive) {
		t.Fatalf("during a hand: %v, want ErrHandLive", err)
	}
	if got := liveSettings(t, h, alice); got.BigBlind != 20 || got.BuyIn != 1000 {
		t.Errorf("settings after a refused change = %+v", got)
	}
	h.playPassive(alice, bob)
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}))
}

func TestSetTableSettingsRefusedDuringRunout(t *testing.T) {
	cfg := runoutConfig()
	cfg.ChipsPerUnit = 5
	h := newHarness(t, cfg, stackedDeck(splitDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice, _ := allInHeadsUp(t, h)
	if !h.snap(alice).Table.Runout {
		t.Fatal("no paused run-out")
	}
	if err := host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 5000}); !errors.Is(err, ErrHandLive) {
		t.Errorf("during a run-out: %v, want ErrHandLive", err)
	}
}

func TestSetTableSettingsValidation(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	for _, c := range []struct {
		ts   TableSettings
		want error
		text string // a part of the message, or ""
	}{
		{TableSettings{SmallBlind: 0, BigBlind: 10, BuyIn: 1000}, ErrSmallBlind, ""},
		{TableSettings{SmallBlind: -5, BigBlind: 10, BuyIn: 1000}, ErrSmallBlind, ""},
		{TableSettings{SmallBlind: 20, BigBlind: 10, BuyIn: 1000}, ErrBigBlind, ""},
		{TableSettings{SmallBlind: 5, BigBlind: 1_000_001, BuyIn: MaxBuyIn}, ErrBlindsHigh, ""},
		{TableSettings{SmallBlind: 5, BigBlind: 1 << 62, BuyIn: MaxBuyIn}, ErrBlindsHigh, ""},
		{TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: MaxBuyIn + 5}, ErrBuyInHigh, ""},
		{TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 195}, ErrBuyInLow, "use 200 chips or more"},
		{TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 0}, ErrBuyInLow, ""},
		{TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: -1000}, ErrBuyInLow, ""},
		{TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 1002}, ErrBuyInUnit, "use a multiple of 5 chips"},
	} {
		err := host.SetTableSettings(c.ts)
		if !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.ts, err, c.want)
			continue
		}
		if !strings.Contains(err.Error(), c.text) {
			t.Errorf("%+v: message %q does not contain %q", c.ts, err, c.text)
		}
		if err := CheckTableSettings(c.ts, 5); !errors.Is(err, c.want) {
			t.Errorf("CheckTableSettings(%+v): %v, want %v", c.ts, err, c.want)
		}
	}
	if got := liveSettings(t, h, host); got != (TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 1000}) {
		t.Errorf("refused changes changed the settings to %+v", got)
	}
	// The edges of each rule are legal.
	for _, ts := range []TableSettings{
		{SmallBlind: 1, BigBlind: 1, BuyIn: 10},
		{SmallBlind: 20, BigBlind: 20, BuyIn: 200},
		{SmallBlind: 5, BigBlind: 1_000_000, BuyIn: MaxBuyIn},
	} {
		if err := host.SetTableSettings(ts); err != nil {
			t.Errorf("%+v: %v", ts, err)
		}
	}
	// A rate of 1 chip for each unit takes any buy-in; <= 0 means 1.
	for _, cpu := range []int64{1, 0, -3} {
		if err := CheckTableSettings(TableSettings{SmallBlind: 1, BigBlind: 3, BuyIn: 31}, cpu); err != nil {
			t.Errorf("rate %d: %v", cpu, err)
		}
	}
}

// TestSetTableSettingsNextBuyIns checks that the next buy-in, rebuy and
// top-up use the new buy-in. The change stands up alice and bob, and each
// sits again with SitBuyIn: the bank pays 1000 and the player buys 1500.
func TestSetTableSettingsNextBuyIns(t *testing.T) {
	h := newHarness(t, settingsConfig(), stackedDeck(bustDeck))
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.Sit(-1))
	must(t, bob.Sit(-1))

	must(t, host.SetTableSettings(TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2500}))
	for _, p := range []*Session{alice, bob} {
		snap := h.snap(p)
		if seatOf(snap.Table, p.key) != nil || snap.Me.Bank != 1000 {
			t.Fatalf("%s after the change: seat %+v bank %d, want no seat and a bank of 1000",
				p.name, seatOf(snap.Table, p.key), snap.Me.Bank)
		}
		// Top-up: the bank pays 1000, and the player buys 1500.
		must(t, p.SitWith(-1, SitBuyIn))
		snap = h.snap(p)
		if got := seatOf(snap.Table, p.key).Stack; got != 2500 {
			t.Errorf("%s stack after the top-up = %d, want 2500", p.name, got)
		}
		if snap.Me.Bank != 0 {
			t.Errorf("%s bank after the top-up = %d, want 0", p.name, snap.Me.Bank)
		}
		if st, _ := standing(snap, p.name); st.BuyIns != 2 || st.Net != 0 {
			t.Errorf("%s standing = %+v, want 2 buy-ins and net 0", p.name, st)
		}
	}

	h.advance(h.r.cfg.NextHandDelay)
	if !h.snap(alice).Table.InHand {
		t.Fatal("the hand did not start")
	}
	actor, other := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.AllIn}))
	must(t, other.Act(engine.Action{Type: engine.Call}))
	snap := h.snap(alice)
	if snap.Table.InHand {
		t.Fatal("the all-in hand did not end")
	}
	busted, winner := alice, bob
	if seatOf(snap.Table, bob.key).Stack == 0 {
		busted, winner = bob, alice
	}
	if seatOf(snap.Table, busted.key).Stack != 0 || seatOf(snap.Table, winner.key).Stack != 5000 {
		t.Fatalf("stacks after the all-in: %+v", snap.Table.Seats)
	}

	// Rebuy: the busted player gets the new buy-in.
	must(t, busted.Rebuy())
	snap = h.snap(busted)
	if got := seatOf(snap.Table, busted.key).Stack; got != 2500 {
		t.Errorf("stack after the rebuy = %d, want 2500", got)
	}
	if st, _ := standing(snap, busted.name); st.BuyIns != 3 || st.Net != -2500 {
		t.Errorf("busted standing = %+v, want 3 buy-ins and net -2500", st)
	}
	if st, _ := standing(snap, winner.name); st.BuyIns != 2 || st.Net != 2500 {
		t.Errorf("winner standing = %+v, want 2 buy-ins and net +2500", st)
	}

	// A new player: Sit (whole bank, bank 0) and SitBuyIn buy the new buy-in.
	carol := h.connect("key:carol", "carol")
	must(t, carol.Sit(-1))
	if got := seatOf(h.snap(carol).Table, carol.key).Stack; got != 2500 {
		t.Errorf("carol sat with %d, want 2500", got)
	}
	dave := h.connect("key:dave", "dave")
	must(t, dave.SitWith(-1, SitBuyIn))
	if got := seatOf(h.snap(dave).Table, dave.key).Stack; got != 2500 {
		t.Errorf("dave sat with %d, want 2500", got)
	}
}

// TestSetTableSettingsBlindsNextHand checks that the next hand posts the new
// blinds, and that the log and every snapshot show the change.
func TestSetTableSettingsBlindsNextHand(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	alice, bob := startHeadsUp(t, h)
	h.playPassive(alice, bob)
	stacks := map[string]int64{}
	for _, p := range []*Session{alice, bob} {
		stacks[p.key] = seatOf(h.snap(alice).Table, p.key).Stack
	}

	want := TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 2000}
	must(t, host.SetTableSettings(want))
	for _, s := range []*Session{host, alice, bob} {
		if got := liveSettings(t, h, s); got != want {
			t.Errorf("%s sees %+v, want %+v", s.name, got, want)
		}
	}
	if !logHas(h.snap(alice), "dhruv changed the stakes to 25/50, buy-in 2,000 chips (₹400). Everyone sits again.") {
		t.Errorf("log = %q", h.snap(alice).Log)
	}
	// The change stood up alice and bob. Each sits again with the whole
	// bank, which holds the old stack.
	for _, p := range []*Session{alice, bob} {
		if got := h.snap(p).Me.Bank; got != stacks[p.key] {
			t.Errorf("%s bank = %d, want the old stack %d", p.name, got, stacks[p.key])
		}
		must(t, p.Sit(-1))
		if got := seatOf(h.snap(p).Table, p.key).Stack; got != stacks[p.key] {
			t.Errorf("%s sat again with %d, want %d", p.name, got, stacks[p.key])
		}
	}
	if rc := h.r.Config(); rc.SmallBlind != 10 || rc.BigBlind != 20 || rc.StartingStack != 1000 {
		t.Errorf("Room.Config changed: %d/%d buy-in %d", rc.SmallBlind, rc.BigBlind, rc.StartingStack)
	}

	h.advance(h.r.cfg.NextHandDelay)
	v := h.snap(alice).Table
	if !v.InHand {
		t.Fatal("the next hand did not start")
	}
	if sb, bb := v.Seats[v.SmallBlindSeat].Bet, v.Seats[v.BigBlindSeat].Bet; sb != 25 || bb != 50 {
		t.Errorf("posted blinds = %d/%d, want 25/50", sb, bb)
	}
	if !logHas(h.snap(alice), "posts small blind 25") || !logHas(h.snap(alice), "posts big blind 50") {
		t.Errorf("log does not show the new blinds: %q", h.snap(alice).Log)
	}
	h.playPassive(alice, bob)
	if got := h.snap(alice).Table.Result.BigBlind; got != 50 {
		t.Errorf("Result.BigBlind = %d, want 50", got)
	}
}

func TestSetTableSettingsLogNamesOnlyChanges(t *testing.T) {
	h := newHarness(t, settingsConfig(), nil)
	host := h.connectWith("key:dhruv", "dhruv", ConnectOptions{Admin: true})
	count := func() int {
		n := 0
		for _, l := range h.snap(host).Log {
			if strings.HasPrefix(l, "dhruv set ") {
				n++
			}
		}
		return n
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 1000}))
	if n := count(); n != 0 {
		t.Errorf("the same values wrote %d log lines", n)
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 100_000}))
	if log := h.snap(host).Log; log[len(log)-1] != "dhruv set the buy-in to 100,000 chips (₹20,000)" {
		t.Errorf("buy-in line = %q", log[len(log)-1])
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 1000, BigBlind: 2000, BuyIn: 100_000}))
	if log := h.snap(host).Log; log[len(log)-1] != "dhruv set the blinds to 1,000/2,000" {
		t.Errorf("blinds line = %q", log[len(log)-1])
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 500, BigBlind: 2000, BuyIn: 100_000}))
	if log := h.snap(host).Log; log[len(log)-1] != "dhruv set the blinds to 500/2,000" {
		t.Errorf("small blind line = %q", log[len(log)-1])
	}
	if n := count(); n != 3 {
		t.Errorf("%d log lines, want 3", n)
	}
}

// TestSettlementAcrossBuyInChange: alice buys in at 1000, the host changes
// the buy-in to 2000, and bob buys in at 2000. The change stands up alice,
// and alice sits again with the whole bank of 1000. Settle-up counts the
// chips that each player bought.
func TestSettlementAcrossBuyInChange(t *testing.T) {
	cfg := settingsConfig()
	h := newHarness(t, cfg, nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	alice := h.connect("key:alice", "alice")
	bob := h.connect("key:bob", "bob")
	must(t, alice.SitWith(-1, SitBuyIn))
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2000}))
	must(t, bob.SitWith(-1, SitBuyIn))
	must(t, alice.Sit(-1))
	snap := h.snap(alice)
	if a, b := seatOf(snap.Table, alice.key).Stack, seatOf(snap.Table, bob.key).Stack; a != 1000 || b != 2000 {
		t.Fatalf("stacks %d and %d, want 1000 and 2000", a, b)
	}
	if st, _ := standing(snap, "alice"); st.Net != 0 {
		t.Errorf("alice net before a hand = %d, want 0", st.Net)
	}
	if st, _ := standing(snap, "bob"); st.Net != 0 {
		t.Errorf("bob net before a hand = %d, want 0", st.Net)
	}
	h.inRun(func(r *Room) {
		if got := r.st.Accounts[alice.key].BoughtChips; got != 1000 {
			t.Errorf("alice bought %d chips, want 1000", got)
		}
		if got := r.st.Accounts[bob.key].BoughtChips; got != 2000 {
			t.Errorf("bob bought %d chips, want 2000", got)
		}
	})

	h.advance(cfg.NextHandDelay)
	if !h.snap(alice).Table.InHand {
		t.Fatal("hand did not start")
	}
	actor, other := h.toAct(alice, bob)
	must(t, actor.Act(engine.Action{Type: engine.Fold})) // heads-up: the small blind folds 10 chips
	snap = h.snap(alice)
	winnerNet := map[string]int64{}
	for _, p := range []*Session{alice, bob} {
		st, _ := standing(snap, p.name)
		winnerNet[p.name] = st.Net
	}
	if winnerNet[actor.name] != -10 || winnerNet[other.name] != 10 {
		t.Errorf("nets %v, want %s -10 and %s +10", winnerNet, actor.name, other.name)
	}
	s := snap.Settle
	if len(s.Transfers) != 1 {
		t.Fatalf("transfers %+v, want 1", s.Transfers)
	}
	tr := s.Transfers[0]
	if tr.From != actor.name || tr.To != other.name || tr.Amount != 200 { // 10 chips at 5 chips per rupee = ₹2.00
		t.Errorf("transfer %+v, want %s pays %s ₹2.00", tr, actor.name, other.name)
	}
	var sum Money
	for _, b := range s.Balances {
		sum += b.Money
	}
	if sum != 0 {
		t.Errorf("balances %+v do not cancel", s.Balances)
	}
}

// TestTableSettingsNotSaved: a change lasts until the server stops. The
// state file does not keep it, and a restart uses the Config values (the
// flags) again.
func TestTableSettingsNotSaved(t *testing.T) {
	cfg := settingsConfig()
	cfg.StatePath = filepath.Join(t.TempDir(), "state.json")
	h := newHarness(t, cfg, nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	want := TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 2000}
	must(t, host.SetTableSettings(want))
	if got := liveSettings(t, h, host); got != want {
		t.Errorf("live settings %+v, want %+v", got, want)
	}
	// The same values again write nothing.
	if err := os.WriteFile(cfg.StatePath, []byte("marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	must(t, host.SetTableSettings(want))
	if data, err := os.ReadFile(cfg.StatePath); err != nil || string(data) != "marker" {
		t.Errorf("the same values wrote the state file (err %v)", err)
	}
	if err := os.Remove(cfg.StatePath); err != nil {
		t.Fatal(err)
	}
	h.stop()
	data, err := os.ReadFile(cfg.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "table_settings") || strings.Contains(string(data), "small_blind") {
		t.Errorf("the state file keeps the table settings:\n%s", data)
	}

	// A restart uses the flags, not the change.
	h2 := newHarness(t, cfg, nil)
	if got := settingsOf(h2.r.Config()); got != settingsOf(cfg) {
		t.Errorf("Room.Config after a restart = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	s2 := h2.connect("key:alice", "alice")
	if got := liveSettings(t, h2, s2); got != settingsOf(cfg) {
		t.Errorf("snapshot after a restart = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	must(t, s2.Sit(-1))
	if got := seatOf(h2.snap(s2).Table, s2.key).Stack; got != cfg.StartingStack {
		t.Errorf("buy-in after a restart = %d, want the flag buy-in %d", got, cfg.StartingStack)
	}
}

// TestTableSettingsKeptRate covers an open period that keeps a money rate
// of the state file (3 chips for ₹1) while the flags say 5. The live buy-in
// of 1,000 chips is not a multiple of 3. The admin can still change only
// the blinds, and the same values again return nil. A new buy-in must be
// a multiple of the rate of the open period. A restart uses the flags
// again.
func TestTableSettingsKeptRate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	file := `{
  "version": 3,
  "next_id": 2,
  "hand_number": 7,
  "period": 1,
  "period_since": "2026-11-01T09:00:00Z",
  "accounts": {"p1": {"name": "alice", "named": true, "keys": ["SHA256:alice"], "created": "2026-11-01T09:00:00Z", "bank": 1500, "buy_ins": 1, "bought_chips": 999}},
  "chips_per_unit": 3,
  "currency": "₹"
}
`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := settingsConfig()
	cfg.StatePath = path
	if err := CheckTableSettings(settingsOf(cfg), cfg.ChipsPerUnit); err != nil {
		t.Fatalf("the flags fail at their own rate: %v", err)
	}
	h := newHarness(t, cfg, nil)
	host := h.connectWith("key:host", "host", ConnectOptions{Admin: true})
	if cpu := h.snap(host).Config.ChipsPerUnit; cpu != 3 {
		t.Fatalf("live rate %d, want the kept rate 3", cpu)
	}
	live := liveSettings(t, h, host)
	must(t, host.SetTableSettings(live))
	if logHas(h.snap(host), " set the ") {
		t.Error("the same values wrote a log line")
	}
	blinds := TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: live.BuyIn}
	if err := host.SetTableSettings(blinds); err != nil {
		t.Fatalf("a change of only the blinds: %v", err)
	}
	if got := liveSettings(t, h, host); got != blinds {
		t.Errorf("settings %+v, want %+v", got, blinds)
	}
	// The other rules still apply to a buy-in that does not change.
	if err := host.SetTableSettings(TableSettings{SmallBlind: 50, BigBlind: 200, BuyIn: live.BuyIn}); !errors.Is(err, ErrBuyInLow) {
		t.Errorf("blinds 50/200 with a buy-in of %d: %v, want ErrBuyInLow", live.BuyIn, err)
	}
	err := host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 1001})
	if !errors.Is(err, ErrBuyInUnit) || !strings.Contains(err.Error(), "use a multiple of 3 chips") {
		t.Errorf("a new buy-in of 1,001 at rate 3: %v, want ErrBuyInUnit with a step of 3", err)
	}
	must(t, host.SetTableSettings(TableSettings{SmallBlind: 25, BigBlind: 50, BuyIn: 999}))

	// A restart uses the flags again. The open period still keeps the
	// rate 3.
	h.stop()
	h = newHarness(t, cfg, nil)
	if got := settingsOf(h.r.Config()); got != settingsOf(cfg) {
		t.Errorf("Room.Config after a restart = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	if cpu := h.r.Config().ChipsPerUnit; cpu != 3 {
		t.Errorf("rate %d after a restart, want the kept rate 3", cpu)
	}
}

func TestOldStateFileWithoutSettingsLoads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	old := `{
  "version": 3,
  "next_id": 2,
  "hand_number": 7,
  "period": 1,
  "period_since": "2026-11-01T09:00:00Z",
  "accounts": {"p1": {"name": "alice", "named": true, "keys": ["SHA256:alice"], "created": "2026-11-01T09:00:00Z", "bank": 1500, "buy_ins": 1, "bought_chips": 1000}},
  "chips_per_unit": 5,
  "currency": "₹"
}
`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := settingsConfig()
	cfg.StatePath = path
	if _, _, err := ReadStats(cfg); err != nil {
		t.Fatalf("ReadStats of an old file: %v", err)
	}
	h := newHarness(t, cfg, nil)
	if got := settingsOf(h.r.Config()); got != settingsOf(cfg) {
		t.Errorf("settings from an old file = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	h.stop()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "table_settings") {
		t.Error("a room wrote table settings to the state file")
	}
}

// TestStateFileWithTableSettingsLoads: a test build of batch 17 saved the
// field table_settings. The room, the offline tools and the reset read
// such a file without an error. The room ignores the field and uses the
// flags, and the next save drops the field.
func TestStateFileWithTableSettingsLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	file := `{
  "version": 3,
  "next_id": 2,
  "hand_number": 7,
  "period": 1,
  "period_since": "2026-11-01T09:00:00Z",
  "accounts": {"p1": {"name": "alice", "named": true, "keys": ["SHA256:alice"], "created": "2026-11-01T09:00:00Z", "bank": 1500, "buy_ins": 1, "bought_chips": 1000}},
  "chips_per_unit": 5,
  "currency": "₹",
  "table_settings": {"small_blind": 25, "big_blind": 50, "buy_in": 2000}
}
`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := settingsConfig()
	cfg.StatePath = path
	if _, _, err := ReadStats(cfg); err != nil {
		t.Fatalf("ReadStats: %v", err)
	}
	if _, err := ListAccounts(cfg); err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	h := newHarness(t, cfg, nil)
	if got := settingsOf(h.r.Config()); got != settingsOf(cfg) {
		t.Errorf("Room.Config = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	bob := h.connect("key:bob", "bob")
	if got := liveSettings(t, h, bob); got != settingsOf(cfg) {
		t.Errorf("snapshot settings = %+v, want the flags %+v", got, settingsOf(cfg))
	}
	h.stop()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "table_settings") {
		t.Errorf("the next save keeps table_settings:\n%s", data)
	}
	if !strings.Contains(string(data), `"bank": 1500`) {
		t.Errorf("the next save lost the bank of alice:\n%s", data)
	}
	if _, err := ResetState(cfg); err != nil {
		t.Errorf("ResetState: %v", err)
	}
}

func TestSettingsLineMoney(t *testing.T) {
	old := TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1000}
	for _, c := range []struct {
		ts       TableSettings
		cpu      int64
		currency string
		want     string
	}{
		{TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 2000}, 5, "₹", "h set the buy-in to 2,000 chips (₹400)"},
		{TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1_234_500}, 5, "$", "h set the buy-in to 1,234,500 chips ($246,900)"},
		{TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1001}, 2, "₹", "h set the buy-in to 1,001 chips (₹500.50)"},
		{TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1_000_000}, 5, "₹", "h set the buy-in to 1,000,000 chips (₹2,00,000)"},
		{TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2000}, 5, "₹", "h set the buy-in to 2,000 chips (₹400) and the blinds to 10/20"},
	} {
		if got := settingsLine("h", old, c.ts, c.cpu, c.currency); got != c.want {
			t.Errorf("settingsLine(%+v) = %q, want %q", c.ts, got, c.want)
		}
	}
}
