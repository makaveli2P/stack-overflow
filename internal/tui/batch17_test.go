package tui

// Batch 17: between hands, an admin presses U to open the table settings
// box. The box changes the buy-in and the blinds with
// Session.SetTableSettings.

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/makaveli2p/stack-overflow/internal/engine"
	"github.com/makaveli2p/stack-overflow/internal/server"
)

// batch17Sizes are the terminal sizes of the batch 17 checks.
var batch17Sizes = [][2]int{{80, 24}, {60, 18}, {90, 26}, {100, 24}, {100, 30}, {120, 32}, {140, 40}, {188, 55}, {30, 8}}

// settingsHarness is a harness on the waiting room with the default
// settings, seen by the host.
func settingsHarness(t *testing.T) *harness {
	t.Helper()
	return newHarness(t, Fixture{Name: "settings", Snap: settingsRoom()})
}

// sendSnap gives the model a new snapshot.
func (h *harness) sendSnap(s server.Snapshot) {
	h.t.Helper()
	_, cmd := h.m.Update(snapshotMsg{s})
	_ = cmd // the commands wait for the next snapshot; do not run them
}

// wantSettings checks the values of the open box.
func wantSettings(t *testing.T, h *harness, buyIn, sb, bb int64) {
	t.Helper()
	if h.m.mode != modeStakes {
		t.Fatalf("mode = %v, want the settings box", h.m.mode)
	}
	got := h.m.set.settings()
	if want := (server.TableSettings{SmallBlind: sb, BigBlind: bb, BuyIn: buyIn}); got != want {
		t.Fatalf("box = %+v, want %+v", got, want)
	}
}

// ---- the key ----

func TestSettingsKeyOpensBoxForAdmin(t *testing.T) {
	for _, key := range []string{"u", "U"} {
		h := settingsHarness(t)
		h.press(key)
		wantSettings(t, h, 1000, 5, 10)
		v := stripANSI(h.viewAt(80, 24))
		for _, want := range []string{"TABLE SETTINGS", "Buy-in", "1,000", "chips = ₹200", "Small blind", "Big blind",
			"↑/↓ choose · 0-9 type · Enter save", "⌫ delete · Esc cancel"} {
			if !strings.Contains(v, want) {
				t.Errorf("%s: the box lacks %q\n%s", key, want, v)
			}
		}
		h.wantCalls()
	}
}

// For a player who is not an admin, U does nothing: no box, no notice and
// no call. The Host flag alone does not open the box either.
func TestSettingsKeyNotAdmin(t *testing.T) {
	for _, host := range []bool{false, true} {
		s := settingsRoom()
		s.Me.Admin, s.Me.Host = false, host
		h := newHarness(t, Fixture{Snap: s})
		h.press("u")
		if h.m.mode != modeTable || h.m.notice.text != "" {
			t.Errorf("host=%v: mode %v, notice %q", host, h.m.mode, h.m.notice.text)
		}
		if v := stripANSI(h.viewAt(100, 30)); strings.Contains(v, "TABLE SETTINGS") {
			t.Errorf("host=%v: the box shows\n%s", host, v)
		}
		h.wantCalls()
	}
}

// During a live hand, also during a run-out, U does not open the box and
// shows a notice.
func TestSettingsRefusedDuringHand(t *testing.T) {
	for _, name := range []string{"6 seats, flop", "heads-up preflop, my turn", "run-out, I folded"} {
		f := edited(t, name, func(s *server.Snapshot) { s.Me.Admin = true })
		h := newHarness(t, f)
		h.press("u")
		if h.m.mode == modeStakes {
			t.Errorf("%s: the box opened during a hand", name)
		}
		if h.m.notice.text != settingsHandNotice || !h.m.notice.err {
			t.Errorf("%s: notice = %+v", name, h.m.notice)
		}
		if v := stripANSI(h.viewAt(80, 24)); !strings.Contains(v, "✗ Settings: wait for the hand to end.") {
			t.Errorf("%s: no notice on screen\n%s", name, v)
		}
		h.wantCalls()
	}
}

// A hand that starts while the box is open closes the box, so that the
// action keys work again.
func TestSettingsBoxClosesWhenHandStarts(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2000")
	s := settingsRoom()
	s.Table.InHand = true
	h.sendSnap(s)
	if h.m.mode != modeTable || h.m.notice.text != settingsHandNotice {
		t.Fatalf("mode %v, notice %q", h.m.mode, h.m.notice.text)
	}
	h.press("enter")
	h.wantCalls()
}

// A hand starts while the call runs, and the room then refuses the call.
// The box closes with the hand notice, so that the action keys work on
// the turn of the admin.
func TestSettingsBoxClosesWhenCallFailsInHand(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2000")
	if _, cmd := h.m.Update(keyMsg("enter")); !h.m.set.busy || cmd == nil {
		t.Fatal("Enter started no call")
	}
	turn := edited(t, "heads-up preflop, my turn", func(s *server.Snapshot) { s.Me.Admin = true }).Snap
	h.sendSnap(turn)
	if h.m.mode != modeStakes {
		t.Fatalf("a running call let the box close: mode %v", h.m.mode)
	}
	h.m.Update(callDoneMsg{kind: callStakes, err: server.ErrHandLive, ok: settingsSaved})
	if h.m.mode != modeTable || h.m.set.busy {
		t.Fatalf("mode %v, busy %v after the refused call", h.m.mode, h.m.set.busy)
	}
	if h.m.notice.text != settingsHandNotice || !h.m.notice.err {
		t.Fatalf("notice %+v, want %q", h.m.notice, settingsHandNotice)
	}
	h.press("f")
	h.wantAction(engine.Action{Type: engine.Fold})
}

// The box closes when the viewer is no longer an admin.
func TestSettingsBoxClosesForNonAdmin(t *testing.T) {
	h := settingsHarness(t)
	h.press("u")
	s := settingsRoom()
	s.Me.Admin = false
	h.sendSnap(s)
	if h.m.mode != modeTable {
		t.Fatalf("mode %v, want the table", h.m.mode)
	}
}

// ---- typing and navigation ----

func TestSettingsTyping(t *testing.T) {
	h := settingsHarness(t)
	// The first digit replaces the prefilled value; the next digits append.
	h.press("u", "2", "0", "0", "0")
	wantSettings(t, h, 2000, 5, 10)
	// ↓ goes to the small blind; Tab to the big blind; ↓ to the friendly
	// game switch (batch 18); ↓ wraps to the buy-in.
	h.press("down", "1", "0", "tab", "2", "0", "down", "down")
	wantSettings(t, h, 2000, 10, 20)
	if h.m.set.cursor != setBuyIn {
		t.Fatalf("cursor = %d, want the buy-in", h.m.set.cursor)
	}
	// ↑ wraps to the friendly game switch, and ↑ again goes to the big
	// blind. ⌫ deletes the last digit of the prefilled value, and a digit
	// then appends.
	h.press("up", "up", "backspace", "5")
	wantSettings(t, h, 2000, 10, 25)
	// Shift+Tab goes up. Ctrl+H deletes a digit in the box: it is not the
	// panic key here. Ctrl+U clears the field.
	h.press("shift+tab", "ctrl+h")
	wantSettings(t, h, 2000, 1, 25)
	h.press("ctrl+u", "1", "5")
	wantSettings(t, h, 2000, 15, 25)
	// Other keys do nothing: they do not work as table keys behind the box.
	h.press("q", "f", "s", "?", "d", "p", "t", "x", "left")
	wantSettings(t, h, 2000, 15, 25)
	if h.m.help {
		t.Fatal("? opened the help behind the box")
	}
	h.wantCalls()
}

// Several digits in one message (fast typing over SSH, or a paste) type
// each digit.
func TestSettingsTypingSeveralRunes(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2500")
	wantSettings(t, h, 2500, 5, 10)
	h.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3,000"), Paste: true})
	wantSettings(t, h, 25003000, 5, 10)
}

// A field takes at most 9 digits.
func TestSettingsFieldLimit(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "12345678901")
	wantSettings(t, h, 123456789, 5, 10)
}

// The money of the buy-in changes as the host types.
func TestSettingsMoneyFollowsTyping(t *testing.T) {
	h := settingsHarness(t)
	h.press("u")
	for _, c := range []struct{ keys, want string }{{"2000", "2,000▏ chips = ₹400"}, {"5", "20,005▏ chips = ₹4,001"}} {
		h.press(c.keys)
		v := stripANSI(h.viewAt(100, 30))
		if !strings.Contains(strings.Join(strings.Fields(v), " "), c.want) {
			t.Errorf("after %q: want %q\n%s", c.keys, c.want, v)
		}
	}
	// A room with no currency shows no money.
	s := settingsRoom()
	s.Config.Currency, s.Settle.Currency = "", ""
	h = newHarness(t, Fixture{Snap: s})
	h.press("u")
	if v := stripANSI(h.viewAt(100, 30)); strings.Contains(v, "chips =") {
		t.Errorf("money without a currency\n%s", v)
	}
}

// ---- saving ----

// Enter sends the values of the box. Success closes the box.
func TestSettingsEnterSends(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2000", "down", "10", "down", "20", "enter")
	h.wantCalls("SetTableSettings(10,20,2000)")
	if h.m.mode != modeTable {
		t.Fatalf("mode %v after success", h.m.mode)
	}
	if h.m.notice.text != settingsSaved || h.m.notice.err {
		t.Fatalf("notice = %+v", h.m.notice)
	}
}

// The same values close the box with no call.
func TestSettingsSameValuesNoCall(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "1000", "enter")
	h.wantCalls()
	if h.m.mode != modeTable || h.m.notice.text != settingsSame {
		t.Fatalf("mode %v, notice %q", h.m.mode, h.m.notice.text)
	}
}

// Values that break a rule stay in the box with the reason of
// server.CheckTableSettings, and the TUI sends no call. A new digit
// removes the reason.
func TestSettingsLocalCheck(t *testing.T) {
	cases := []struct {
		keys []string
		want error
	}{
		{[]string{"50"}, server.ErrBuyInLow},          // 10 big blinds is 100
		{[]string{"1002"}, server.ErrBuyInUnit},       // 5 chips for ₹1
		{[]string{"20000000"}, server.ErrBuyInHigh},   // more than 10,000,000
		{[]string{"down", "0"}, server.ErrSmallBlind}, // a small blind of 0
		{[]string{"down", "20"}, server.ErrBigBlind},  // 20/10
		{[]string{"down", "down", "backspace"}, server.ErrBigBlind},
	}
	for _, c := range cases {
		h := settingsHarness(t)
		h.press("u")
		h.press(c.keys...)
		h.press("enter")
		h.wantCalls()
		if h.m.mode != modeStakes {
			t.Fatalf("%v: the box closed", c.keys)
		}
		if want := server.CheckTableSettings(h.m.set.settings(), 5); want == nil || !errors.Is(want, c.want) || h.m.set.err != want.Error() {
			t.Errorf("%v: box error %q, want %v", c.keys, h.m.set.err, c.want)
		}
		v := stripANSI(h.viewAt(80, 24))
		if !strings.Contains(v, "✗ the ") {
			t.Errorf("%v: no reason in the box\n%s", c.keys, v)
		}
		h.press("1")
		if h.m.set.err != "" {
			t.Errorf("%v: a digit kept the reason", c.keys)
		}
	}
}

// A server error stays in the open box, and not on the notice line. Esc
// then closes the box with no more calls.
func TestSettingsServerErrorStaysInBox(t *testing.T) {
	h := settingsHarness(t)
	h.sess.err = server.ErrHandLive
	h.press("u", "2000", "enter")
	h.wantCalls("SetTableSettings(5,10,2000)")
	if h.m.mode != modeStakes || h.m.set.busy {
		t.Fatalf("mode %v, busy %v", h.m.mode, h.m.set.busy)
	}
	if h.m.set.err != server.ErrHandLive.Error() || h.m.notice.text != "" {
		t.Fatalf("box error %q, notice %q", h.m.set.err, h.m.notice.text)
	}
	for _, sz := range batch17Sizes[:8] {
		v := stripANSI(h.viewAt(sz[0], sz[1]))
		if !strings.Contains(v, "✗ "+server.ErrHandLive.Error()) {
			t.Errorf("%v: no error in the box\n%s", sz, v)
		}
	}
	// The values stay, so the host can send them again.
	wantSettings(t, h, 2000, 5, 10)
	h.press("esc")
	if h.m.mode != modeTable {
		t.Fatalf("Esc kept the box")
	}
	h.wantCalls("SetTableSettings(5,10,2000)")
}

// A closed room gives the usual text.
func TestSettingsRoomClosedText(t *testing.T) {
	h := settingsHarness(t)
	h.sess.err = server.ErrRoomClosed
	h.press("u", "2000", "enter")
	if h.m.set.err != "the room is closed" {
		t.Fatalf("box error %q", h.m.set.err)
	}
}

// While the call runs, the box shows "Saving…" and takes no keys but Esc.
// When the viewer closes the box, the notice line shows the result.
func TestSettingsBusy(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2000")
	_, cmd := h.m.Update(keyMsg("enter"))
	if !h.m.set.busy || cmd == nil {
		t.Fatal("Enter started no call")
	}
	if v := stripANSI(h.viewAt(80, 24)); !strings.Contains(v, "Saving…") {
		t.Errorf("no Saving… line\n%s", v)
	}
	h.press("5", "down", "enter")
	wantSettings(t, h, 2000, 5, 10)
	// A hand that starts during the call does not close the box: the
	// answer of the call comes first.
	s := settingsRoom()
	s.Table.InHand = true
	h.sendSnap(s)
	if h.m.mode != modeStakes {
		t.Fatal("the box closed during the call")
	}
	h.sendSnap(settingsRoom())
	h.press("esc")
	if h.m.mode != modeTable {
		t.Fatal("Esc did not close the box")
	}
	h.m.Update(callDoneMsg{kind: callStakes, err: server.ErrHandLive, ok: settingsSaved})
	if h.m.notice.text != server.ErrHandLive.Error() || !h.m.notice.err || h.m.set.busy {
		t.Fatalf("notice = %+v, busy %v", h.m.notice, h.m.set.busy)
	}
}

// The box opens with the live values of the snapshot, also after a change.
func TestSettingsPrefillLive(t *testing.T) {
	s := settingsRoom()
	s.Settings = server.TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2000}
	s.Config.SmallBlind, s.Config.BigBlind, s.Config.StartingStack = 10, 20, 2000
	h := newHarness(t, Fixture{Snap: s})
	h.press("u")
	wantSettings(t, h, 2000, 10, 20)
	// Esc drops the typed values; U opens the box with the live values.
	h.press("5", "esc", "u")
	wantSettings(t, h, 2000, 10, 20)
	// An older snapshot with no Settings gives the config values.
	s.Settings = server.TableSettings{}
	h = newHarness(t, Fixture{Snap: s})
	h.press("u")
	wantSettings(t, h, 2000, 10, 20)
}

// The check uses the money rate of the open period.
func TestSettingsCheckUsesPeriodRate(t *testing.T) {
	s := settingsRoom()
	s.Settle.ChipsPerUnit = 3
	h := newHarness(t, Fixture{Snap: s})
	h.press("u", "1000", "0", "enter") // 10,000 is not a multiple of 3
	h.wantCalls()
	if !strings.Contains(h.m.set.err, server.ErrBuyInUnit.Error()) {
		t.Fatalf("box error %q", h.m.set.err)
	}
}

// The open period keeps a money rate that the live buy-in is not a
// multiple of. The rate rule applies only to a new buy-in, as in the room,
// so the admin can change only the blinds.
func TestSettingsBlindsOnlyAtOtherRate(t *testing.T) {
	s := settingsRoom()
	s.Settle.ChipsPerUnit = 3 // 1,000 is not a multiple of 3
	h := newHarness(t, Fixture{Snap: s})
	h.press("u", "down", "10", "down", "20", "enter")
	if h.m.set.err != "" {
		t.Fatalf("box error %q", h.m.set.err)
	}
	h.wantCalls("SetTableSettings(10,20,1000)")
}

// ---- footer, hints and help ----

// The footer names U only for an admin, and only between hands.
func TestSettingsHint(t *testing.T) {
	cases := []struct {
		name  string
		snap  func() server.Snapshot
		admin bool
		want  bool
	}{
		{"admin, waiting", settingsRoom, true, true},
		{"not admin, waiting", settingsRoom, false, false},
		{"admin, in a hand", func() server.Snapshot { return fixture(t, "6 seats, flop").Snap }, true, false},
		{"admin, between hands", func() server.Snapshot { return fxSettingsBetween().Snap }, true, true},
	}
	for _, c := range cases {
		s := c.snap()
		s.Me.Admin = c.admin
		h := newHarness(t, Fixture{Snap: s})
		v := stripANSI(h.viewAt(188, 55))
		if got := strings.Contains(v, "U settings"); got != c.want {
			t.Errorf("%s: hint U = %v, want %v\n%s", c.name, got, c.want, v)
		}
	}
	// At 80 columns the U hint leaves the line first; ? help stays.
	h := settingsHarness(t)
	v := stripANSI(h.viewAt(80, 24))
	if !strings.Contains(v, "? help") {
		t.Errorf("80x24 lacks ? help\n%s", v)
	}
}

// The footer while the box is open.
func TestSettingsFooter(t *testing.T) {
	h := settingsHarness(t)
	h.press("u")
	for _, c := range []struct {
		w, h       int
		main, hint string
	}{
		{80, 24, "Table settings · the next hand uses them · seated players sit again", "↑/↓ choose · 0-9 type · Enter save · Esc cancel"},
		{60, 18, "Table settings · the next hand uses them", "↑/↓ choose · 0-9 type · Enter save · Esc cancel"},
		{30, 8, "Table settings", "Enter save · Esc cancel"},
	} {
		lines := strings.Split(stripANSI(h.viewAt(c.w, c.h)), "\n")
		if got := strings.TrimRight(lines[len(lines)-2], " "); got != c.main {
			t.Errorf("%dx%d main = %q, want %q", c.w, c.h, got, c.main)
		}
		if got := strings.TrimRight(lines[len(lines)-1], " "); got != c.hint {
			t.Errorf("%dx%d hints = %q, want %q", c.w, c.h, got, c.hint)
		}
	}
}

// The help of an admin names U on the row of D; the help of other players
// does not. The help still fits in 80x24.
func TestSettingsHelp(t *testing.T) {
	cases := []struct {
		name        string
		admin, host bool
		row         string
	}{
		{"host", true, true, "D / U       stats · fun · settle up · host (Tab, Enter) / table settings"},
		{"admin", true, false, "D / U       stats · fun · settle up (Tab, Enter) / table settings"},
		{"player", false, false, "D           stats · fun · settle up (Tab, Enter)"},
	}
	for _, c := range cases {
		for _, base := range []func() server.Snapshot{settingsRoom, func() server.Snapshot { return fixture(t, "heads-up").Snap }} {
			s := base()
			s.Me.Admin, s.Me.Host = c.admin, c.host
			for _, sz := range append([][2]int{{80, 24}}, batch8Sizes...) {
				h := newHarness(t, Fixture{Snap: s})
				h.press("?")
				view := h.viewAt(sz[0], sz[1])
				wantFits(t, c.name+" help", view, sz[0], sz[1])
				if sz[1] < 24 {
					continue
				}
				v := stripANSI(view)
				for _, want := range []string{"Keys", c.row, "Q / Ctrl+C", "╰"} {
					if !strings.Contains(v, want) {
						t.Errorf("%s help at %v lacks %q\n%s", c.name, sz, want, v)
					}
				}
				if !c.admin && strings.Contains(v, "table settings") {
					t.Errorf("%s help at %v names the table settings", c.name, sz)
				}
			}
		}
	}
}

// U under the help closes the help and opens the box.
func TestSettingsKeyUnderHelp(t *testing.T) {
	h := settingsHarness(t)
	h.press("?", "u")
	if h.m.help {
		t.Fatal("the help stays open")
	}
	wantSettings(t, h, 1000, 5, 10)
}

// ---- every screen fits ----

// Every batch 17 screen fits in every size, with an exact line count, and
// at 80x24 and more the whole box shows.
func TestBatch17StatesFit(t *testing.T) {
	r := testRenderer()
	for _, f := range batch17Fixtures() {
		for _, sz := range batch17Sizes {
			view := Render(f, r, sz[0], sz[1])
			name := fmt.Sprintf("%s at %v", f.Name, sz)
			wantFits(t, name, view, sz[0], sz[1])
			if n := len(strings.Split(view, "\n")); n != sz[1] {
				t.Errorf("%s: %d lines", name, n)
			}
			if sz[0] < 80 || sz[1] < 24 {
				continue
			}
			v := stripANSI(view)
			for _, want := range []string{"╭─ TABLE SETTINGS ─", "Big blind", "Esc ", "╰"} {
				if !strings.Contains(v, want) {
					t.Errorf("%s lacks %q\n%s", name, want, v)
				}
			}
		}
	}
}

// The fixtures draw what their names say.
func TestBatch17Fixtures(t *testing.T) {
	cases := []struct{ name, want string }{
		{"settings box, defaults", "1,000 chips = ₹200"},
		{"settings box, typed values", "2,000 chips = ₹400"},
		{"settings box, error", "✗ the buy-in must be 10 big blinds or"},
		{"settings box, saving", "Saving…"},
		{"settings box, between hands", "Small blind 10▏"},
	}
	for _, c := range cases {
		v := stripANSI(Render(fixture(t, c.name), testRenderer(), 80, 24))
		if !strings.Contains(strings.Join(strings.Fields(v), " "), c.want) {
			t.Errorf("%s lacks %q\n%s", c.name, c.want, v)
		}
	}
}

// The panic key F20 still works in the box.
func TestSettingsPanicF20(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "f20")
	h.wantCalls("Panic")
}

// A spectator admin can open the box too: the room settings do not need a
// seat.
func TestSettingsSpectatorAdmin(t *testing.T) {
	s := settingsRoom()
	s.Table.MySeat, s.Me.Seat = -1, -1
	h := newHarness(t, Fixture{Snap: s})
	h.press("u")
	wantSettings(t, h, 1000, 5, 10)
}

// The engine action keys keep their meaning outside the box.
func TestSettingsKeyLeavesActions(t *testing.T) {
	f := edited(t, "heads-up", func(s *server.Snapshot) { s.Me.Admin = true })
	h := newHarness(t, f)
	h.press("u", "c")
	h.wantAction(engine.Action{Type: engine.Call})
}
