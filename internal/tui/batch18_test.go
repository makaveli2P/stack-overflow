package tui

// Batch 18: the friendly game. The table settings box has a Friendly game
// switch. In a friendly game the screen names play chips and shows no
// money for them.

import (
	"strings"
	"testing"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// friendlyRoom is the settings room in a friendly game.
func friendlyRoom() server.Snapshot {
	s := settingsRoom()
	s.Settings.Friendly = true
	return s
}

// boxOf returns the lines of the view between the top and the bottom of
// the box with title.
func boxOf(t *testing.T, view, title string) string {
	t.Helper()
	lines := strings.Split(view, "\n")
	for i, l := range lines {
		if !strings.Contains(l, "╭─ "+title+" ") {
			continue
		}
		col := strings.Index(l, "╭─ "+title)
		var out []string
		for _, b := range lines[i:] {
			out = append(out, b)
			if strings.Contains(b, "╰") && strings.Index(b, "╰") == col {
				break
			}
		}
		return strings.Join(out, "\n")
	}
	t.Fatalf("no box %q in\n%s", title, view)
	return ""
}

// wantRow fails when no line of box has label and then value, with only
// spaces between them.
func wantRow(t *testing.T, box, label, value string) {
	t.Helper()
	for _, l := range strings.Split(box, "\n") {
		if _, rest, ok := strings.Cut(l, label); ok && strings.HasPrefix(strings.TrimLeft(rest, " "), value+" ") {
			return
		}
	}
	t.Errorf("the box has no row %q with %q\n%s", label, value, box)
}

func TestFriendlySwitchRow(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "up")
	if h.m.set.cursor != setFriendly {
		t.Fatalf("cursor = %d, want the friendly game switch", h.m.set.cursor)
	}
	box := boxOf(t, stripANSI(h.viewAt(80, 24)), "TABLE SETTINGS")
	for _, want := range []string{"chips = ₹200", "Tab on/off", "Esc cancel"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box lacks %q\n%s", want, box)
		}
	}
	wantRow(t, box, "Friendly game", "Off")
	// Digits, ⌫ and Ctrl+U do nothing on the switch.
	h.press("7", "backspace", "ctrl+u")
	wantSettings(t, h, 1000, 5, 10)
	if h.m.set.friendly {
		t.Fatal("a digit turned the switch on")
	}
	// Space does nothing on the switch.
	h.press(" ")
	if h.m.set.friendly {
		t.Fatal("Space turned the switch on")
	}
	// Tab, ← and → turn the switch on and off. Tab stays on the row.
	h.press("tab")
	if !h.m.set.friendly {
		t.Fatal("Tab did not turn the switch on")
	}
	if h.m.set.cursor != setFriendly {
		t.Fatalf("Tab moved the cursor to %d on the switch", h.m.set.cursor)
	}
	h.press("tab")
	if h.m.set.friendly {
		t.Fatal("Tab did not turn the switch off")
	}
	h.press("tab")
	view := stripANSI(h.viewAt(80, 24))
	box = boxOf(t, view, "TABLE SETTINGS")
	wantRow(t, box, "Friendly game", "On")
	for _, want := range []string{friendlyNote, "1,000  play chips"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box with the switch on lacks %q\n%s", want, box)
		}
	}
	if strings.Contains(box, "₹") {
		t.Errorf("the box shows money for play chips\n%s", box)
	}
	h.press("left")
	if h.m.set.friendly {
		t.Fatal("← did not turn the switch off")
	}
	h.press("right")
	if !h.m.set.friendly {
		t.Fatal("→ did not turn the switch on")
	}
	// ← and → do nothing on a number row.
	h.press("down", "left")
	if !h.m.set.friendly || h.m.set.cursor != setBuyIn {
		t.Fatalf("← on the buy-in: friendly %v, cursor %d", h.m.set.friendly, h.m.set.cursor)
	}
	h.wantCalls()
	h.press("enter")
	h.wantCalls("SetTableSettings(5,10,1000,friendly)")
}

// The box of a friendly game opens with the switch on. Off and Enter end
// the friendly game; the same values send no call.
func TestFriendlySwitchOff(t *testing.T) {
	h := newHarness(t, Fixture{Snap: friendlyRoom()})
	h.press("u")
	if !h.m.set.friendly {
		t.Fatal("the box of a friendly game opens with the switch off")
	}
	h.press("enter")
	h.wantCalls()
	if h.m.notice.text != settingsSame {
		t.Errorf("notice = %q, want %q", h.m.notice.text, settingsSame)
	}
	h.press("u", "up", "tab", "enter")
	h.wantCalls("SetTableSettings(5,10,1000)")
}

// A change of only the switch does not check the live stakes, as the room
// does not. A change of the stakes with the switch is checked.
func TestFriendlySwitchSkipsStakesCheck(t *testing.T) {
	s := settingsRoom()
	s.Settings = server.TableSettings{SmallBlind: 5, BigBlind: 200, BuyIn: 1000} // 5 big blinds
	h := newHarness(t, Fixture{Snap: s})
	h.press("u", "up", "tab", "enter")
	h.wantCalls("SetTableSettings(5,200,1000,friendly)")

	h = newHarness(t, Fixture{Snap: settingsRoom()})
	h.press("u", "50", "up", "tab", "enter")
	if h.m.set.err == "" || h.m.mode != modeStakes {
		t.Fatalf("a buy-in of 50 with the switch: err %q, mode %v", h.m.set.err, h.m.mode)
	}
	// The error, the note and the hints fit in the box at 80x24.
	box := boxOf(t, stripANSI(h.viewAt(80, 24)), "TABLE SETTINGS")
	for _, want := range []string{"✗ the buy-in must be 10 big blinds", friendlyNote, "Esc cancel"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box lacks %q\n%s", want, box)
		}
	}
	h.wantCalls()
}

func TestFriendlyHeaderMarker(t *testing.T) {
	f := fixture(t, "friendly: header")
	r := testRenderer()
	for _, w := range []int{188, 140, 100, 80, 60, 40, 30, 20, 12} {
		view := Render(f, r, w, 24)
		head := strings.Split(view, "\n")[0]
		plain := stripANSI(head)
		if !strings.Contains(plain, friendlyMark) {
			t.Errorf("w=%d: the header lacks %s: %q", w, friendlyMark, plain)
		}
		if got := len([]rune(plain)); got > w {
			t.Errorf("w=%d: the header is %d cells wide: %q", w, got, plain)
		}
		if w >= 80 && !strings.Contains(plain, "STACK OVERFLOW  "+friendlyMark+" · Blinds 5/10") {
			t.Errorf("w=%d: the marker does not come before the blinds: %q", w, plain)
		}
	}
	// A real game has no marker.
	real := f
	real.Snap.Settings.Friendly = false
	if head := stripANSI(strings.Split(Render(real, r, 100, 30), "\n")[0]); strings.Contains(head, friendlyMark) {
		t.Errorf("a real game shows the marker: %q", head)
	}
}

// No text shows money for play chips: the sit picker, the rebuy line, the
// status line and the header. The leaderboard names the play net.
func TestFriendlyNoMoneyForPlayChips(t *testing.T) {
	for _, c := range []struct {
		fixture string
		want    []string
	}{
		{"friendly: sit picker", []string{"1  Buy-in  1,000 · 2,450 stays in play bank", "2  Play bank  3,450", "play bank"}},
		{"friendly: sit picker, small play bank", []string{"300 from play bank + 700 free", "2  Play bank  300"}},
		{"friendly: busted, top-up", []string{"Buy back in for 1,000 (300 from play bank + 700 free)"}},
		{"friendly: header", nil},
		{"friendly: stakes changed box, on", []string{"buy-in 2,000 chips", "1  Buy-in  2,000 · play chips (free)"}},
	} {
		f := fixture(t, c.fixture)
		for _, sz := range [][2]int{{80, 24}, {100, 30}, {140, 40}} {
			v := stripANSI(Render(f, testRenderer(), sz[0], sz[1]))
			if strings.Contains(v, "₹") {
				t.Errorf("%s at %dx%d shows money\n%s", c.fixture, sz[0], sz[1], v)
			}
			for _, want := range c.want {
				if !strings.Contains(v, want) {
					t.Errorf("%s at %dx%d lacks %q\n%s", c.fixture, sz[0], sz[1], want, v)
				}
			}
		}
	}
	// A spectator with an empty play bank gets free play chips.
	s := friendlySpectator(0)
	h := newHarness(t, Fixture{Snap: s})
	if v := stripANSI(h.viewAt(100, 30)); !strings.Contains(v, "free play chips: 1,000") {
		t.Errorf("the status line lacks the free play chips\n%s", v)
	}
	h.press("s")
	h.wantCalls("SitWith(-1,buyin,friendly)")
	// The busted player with an empty play bank: free play chips.
	f := fixture(t, "friendly: busted, top-up")
	f.Snap.Me.Bank = 0
	h = newHarness(t, f)
	if v := stripANSI(h.viewAt(100, 30)); !strings.Contains(v, "Buy back in for 1,000 play chips (free)") || strings.Contains(v, "₹") {
		t.Errorf("the rebuy line with an empty play bank:\n%s", v)
	}
	// The leaderboard heads the column "Play net".
	h = newHarness(t, fixture(t, "friendly: header"))
	if lines := stripANSI(strings.Join(h.m.playerLines(40), "\n")); !strings.Contains(lines, "Play net") {
		t.Errorf("the leaderboard lacks the play net heading:\n%s", lines)
	}
}

func TestFriendlyResitText(t *testing.T) {
	v := stripANSI(Render(fixture(t, "friendly: stakes changed box, on"), testRenderer(), 80, 24))
	box := boxOf(t, v, friendlyTitle)
	for _, want := range []string{"dhruv changed the stakes:", "blinds 10/20 · buy-in 2,000 chips", friendlyResit} {
		if !strings.Contains(box, want) {
			t.Errorf("the box lacks %q\n%s", want, box)
		}
	}
	if strings.Contains(box, "₹") || strings.Contains(box, realMoneyResit) {
		t.Errorf("the friendly box shows money or the real money line\n%s", box)
	}

	v = stripANSI(Render(fixture(t, "friendly: stakes changed box, off"), testRenderer(), 80, 24))
	box = boxOf(t, v, realMoneyTitle)
	for _, want := range []string{"buy-in 2,000 chips (₹400)", realMoneyResit, "2  Whole bank  3,450"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box lacks %q\n%s", want, box)
		}
	}
	if strings.Contains(box, friendlyResit) {
		t.Errorf("the real money box says the game is friendly\n%s", box)
	}

	// A change of the stakes in a real game keeps the old title and text.
	v = stripANSI(Render(fixture(t, "stakes changed box"), testRenderer(), 80, 24))
	box = boxOf(t, v, resitTitle)
	if strings.Contains(box, friendlyResit) || strings.Contains(box, realMoneyResit) {
		t.Errorf("a real change shows a friendly line\n%s", box)
	}
	// At a narrow width each line is cut to the box.
	wantFits(t, "friendly resit", Render(fixture(t, "friendly: stakes changed box, on"), testRenderer(), 40, 18), 40, 18)
}

func TestFriendlyStatsLine(t *testing.T) {
	f := fixture(t, "friendly: stats")
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {60, 18}} {
		v := stripANSI(Render(f, testRenderer(), sz[0], sz[1]))
		if !strings.Contains(v, friendlyStatsLine) {
			t.Errorf("%dx%d: the stats lack %q\n%s", sz[0], sz[1], friendlyStatsLine, v)
		}
		// The stats keep the real money.
		if !strings.Contains(v, "₹") {
			t.Errorf("%dx%d: the stats lost the real money\n%s", sz[0], sz[1], v)
		}
	}
	for _, keys := range [][]string{{"d", "tab"}} {
		g := f
		g.Keys = keys
		if v := stripANSI(Render(g, testRenderer(), 80, 24)); !strings.Contains(v, friendlyStatsLine) {
			t.Errorf("keys %v: the fun tab lacks the line\n%s", keys, v)
		}
	}
	real := f
	real.Snap.Settings.Friendly = false
	if v := stripANSI(Render(real, testRenderer(), 80, 24)); strings.Contains(v, friendlyStatsLine) {
		t.Errorf("a real game shows the friendly line\n%s", v)
	}
}

// The settings box with the switch on fits at 80x24 and wider, with every
// row in view.
func TestFriendlySettingsBoxFits(t *testing.T) {
	for _, name := range []string{"friendly: settings box, switch on", "friendly: settings box in a friendly game"} {
		f := fixture(t, name)
		for _, sz := range batch17Sizes {
			v := Render(f, testRenderer(), sz[0], sz[1])
			wantFits(t, name, v, sz[0], sz[1])
			if sz[0] < 80 || sz[1] < 24 {
				continue
			}
			box := boxOf(t, stripANSI(v), "TABLE SETTINGS")
			for _, want := range []string{"Buy-in", "Small blind", "Big blind", "Friendly game", friendlyNote, "Enter save", "Esc cancel"} {
				if !strings.Contains(box, want) {
					t.Errorf("%s at %dx%d: the box lacks %q\n%s", name, sz[0], sz[1], want, box)
				}
			}
		}
	}
}

// The header never cuts the marker, at each width. At some widths the
// title and the marker fill the left part exactly: then the header has no
// info, and the marker is whole.
func TestFriendlyHeaderMarkerEveryWidth(t *testing.T) {
	r := testRenderer()
	for _, c := range []struct {
		name string
		minW int
	}{{"friendly: header", 12}, {"friendly: stats", 30}} {
		name, f := c.name, fixture(t, c.name)
		for w := c.minW; w <= 200; w++ {
			plain := stripANSI(strings.Split(Render(f, r, w, 24), "\n")[0])
			if !strings.Contains(plain, friendlyMark) || strings.Contains(plain, "FRIENDL…") {
				t.Errorf("%s w=%d: the header cuts %s: %q", name, w, friendlyMark, plain)
			}
			if got := len([]rune(plain)); got > w {
				t.Errorf("%s w=%d: the header is %d cells wide: %q", name, w, got, plain)
			}
		}
	}
}

// The sit sends the mode that the screen showed, so the room refuses it
// after the host changed the mode.
func TestFriendlySitSendsMode(t *testing.T) {
	h := newHarness(t, Fixture{Snap: friendlySpectator(3450)})
	h.press("s", "1")
	h.wantCalls("SitWith(-1,buyin,friendly)")

	real := friendlySpectator(3450)
	real.Settings.Friendly = false
	h = newHarness(t, Fixture{Snap: real})
	h.press("s", "2")
	h.wantCalls("SitWith(-1,bank)")
}

// When the host starts or ends a friendly game, an open sit picker closes
// with a notice about the new mode. It does not say that the bank is
// empty: the real bank did not change.
func TestFriendlyPickerClosesOnModeChange(t *testing.T) {
	real := friendlySpectator(5000)
	real.Settings.Friendly = false
	for _, c := range []struct {
		name     string
		from, to server.Snapshot
		want     string
	}{
		{"start", real, friendlySpectator(0), friendlyStartedNotice},
		{"start, play bank", real, friendlySpectator(2000), friendlyStartedNotice},
		{"end", friendlySpectator(3450), func() server.Snapshot { s := real; s.Me.Bank = 0; return s }(), friendlyEndedNotice},
	} {
		h := newHarness(t, Fixture{Snap: c.from})
		h.press("s")
		if h.m.mode != modeSit {
			t.Fatalf("%s: S did not open the picker", c.name)
		}
		h.snapshot(c.to)
		if h.m.mode != modeTable {
			t.Errorf("%s: mode = %v, want the table", c.name, h.m.mode)
		}
		v := stripANSI(h.viewAt(100, 30))
		if !strings.Contains(v, c.want) || strings.Contains(v, bankEmptyNotice) {
			t.Errorf("%s: want the notice %q and not %q\n%s", c.name, c.want, bankEmptyNotice, v)
		}
	}
	// The same mode with an empty bank keeps the old notice.
	h := newHarness(t, Fixture{Snap: friendlySpectator(3450)})
	h.press("s")
	h.snapshot(friendlySpectator(0))
	if v := stripANSI(h.viewAt(100, 30)); !strings.Contains(v, bankEmptyNotice) {
		t.Errorf("an empty play bank lacks the notice\n%s", v)
	}
}

// The profile box names the play bank in a friendly game, as the header
// does, so the player does not read it as the real bank.
func TestFriendlyProfilePlayBank(t *testing.T) {
	h := newHarness(t, Fixture{Snap: friendlySpectator(1000)})
	h.press("m")
	v := stripANSI(h.viewAt(100, 30))
	if !strings.Contains(v, "Play bank 1,000") {
		t.Errorf("the profile lacks the play bank row\n%s", v)
	}
	real := friendlySpectator(1000)
	real.Settings.Friendly = false
	h = newHarness(t, Fixture{Snap: real})
	h.press("m")
	v = stripANSI(h.viewAt(100, 30))
	if !strings.Contains(v, "Bank      1,000") || strings.Contains(v, "Play bank") {
		t.Errorf("the real profile lacks the bank row\n%s", v)
	}
}
