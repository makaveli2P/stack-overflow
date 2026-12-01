package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// Batch-17 tests: the sit picker for a held seat after a change of the
// stakes (Me.Resit), with the title "STAKES CHANGED".

// resitHarness is a harness on the room right after the change, seen by
// Priya, who has a held seat.
func resitHarness(t *testing.T) *harness {
	t.Helper()
	return newHarness(t, Fixture{Name: "resit", Snap: resitRoom("dhruv")})
}

// wantResitBox fails when the STAKES CHANGED box is not open.
func wantResitBox(t *testing.T, h *harness) {
	t.Helper()
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v, want the sit picker", h.m.mode)
	}
	v := stripANSI(h.viewAt(80, 24))
	for _, want := range []string{"╭─ STAKES CHANGED ─", "dhruv changed the stakes:", "blinds 10/20 · buy-in 2,000 chips (₹400)", "Esc watch"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the box lacks %q\n%s", want, v)
		}
	}
}

// withoutResit returns the room after the hold ended.
func withoutResit(s server.Snapshot) server.Snapshot {
	s.Me.Resit = nil
	return s
}

func TestResitBoxOpensByItself(t *testing.T) {
	h := resitHarness(t)
	wantResitBox(t, h)
	h.wantCalls()
	// The options are the options of the sit picker, with their details.
	v := stripANSI(h.viewAt(80, 24))
	for _, want := range []string{"1  Buy-in  2,000 · 1,450 stays in bank", "2  Whole bank  3,450"} {
		if !strings.Contains(v, want) {
			t.Errorf("the box lacks %q\n%s", want, v)
		}
	}
}

// 1, 2 and Enter sit with -1: the room puts the viewer in the held seat.
func TestResitKeysSit(t *testing.T) {
	for _, c := range []struct {
		keys []string
		want string
	}{
		{[]string{"1"}, "SitWith(-1,buyin)"},
		{[]string{"2"}, "SitWith(-1,bank)"},
		{[]string{"enter"}, "SitWith(-1,buyin)"},
		{[]string{"down", "enter"}, "SitWith(-1,bank)"},
	} {
		h := resitHarness(t)
		h.press(c.keys...)
		h.wantCalls(c.want)
		if h.m.mode != modeTable {
			t.Errorf("%v: mode = %v after the call, want the table", c.keys, h.m.mode)
		}
		// The old snapshot comes again before the seat: the box does not
		// open again for the answered notice.
		h.sendSnap(resitRoom("dhruv"))
		if h.m.mode != modeTable {
			t.Errorf("%v: the box opened again for the answered notice", c.keys)
		}
	}
}

// Esc gives the seat up and closes the box. The same notice does not open
// the box again; a new change does.
func TestResitEscReleases(t *testing.T) {
	h := resitHarness(t)
	h.press("esc")
	h.wantCalls("ReleaseSeat")
	if h.m.mode != modeTable {
		t.Fatalf("mode = %v after Esc, want the table", h.m.mode)
	}
	h.sendSnap(resitRoom("dhruv"))
	if h.m.mode != modeTable {
		t.Fatal("the box opened again for the same notice")
	}
	h.sendSnap(withoutResit(resitRoom("dhruv")))
	h.sendSnap(resitRoom("dhruv"))
	wantResitBox(t, h)
}

// A new change while the viewer still waits gives a new notice: the box
// opens again after Esc.
func TestResitNewNoticeOpensBox(t *testing.T) {
	h := resitHarness(t)
	h.sess.err = errors.New("the room is busy")
	h.press("esc")
	h.sess.err = nil
	s := resitRoom("erin")
	s.Me.Resit.Settings = server.TableSettings{SmallBlind: 50, BigBlind: 100, BuyIn: 5000}
	h.sendSnap(s)
	if h.m.mode != modeSit {
		t.Fatal("a new notice did not open the box")
	}
	if v := stripANSI(h.viewAt(80, 24)); !strings.Contains(v, "erin changed the stakes:") || !strings.Contains(v, "blinds 50/100") {
		t.Errorf("the box does not show the new notice\n%s", v)
	}
}

// S opens the box again while the room holds the seat, also with an
// empty bank.
func TestResitSReopens(t *testing.T) {
	h := resitHarness(t)
	h.sess.err = errors.New("the room is busy")
	h.press("esc")
	h.sess.err = nil
	if h.m.mode != modeTable {
		t.Fatalf("mode = %v, want the table", h.m.mode)
	}
	h.press("s")
	wantResitBox(t, h)

	s := resitRoom("dhruv")
	s.Me.Bank = 0
	h = newHarness(t, Fixture{Snap: s})
	h.press("esc")
	h.press("s")
	if h.m.mode != modeSit {
		t.Fatalf("S with an empty bank: mode = %v, want the box", h.m.mode)
	}
	h.wantCalls("ReleaseSeat")
}

// An error of the sit call opens the box again: the seat is still held.
func TestResitSitErrorReopens(t *testing.T) {
	h := resitHarness(t)
	h.sess.err = errors.New("seat is taken")
	h.press("1")
	h.wantCalls("SitWith(-1,buyin)")
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v after a failed sit, want the box", h.m.mode)
	}
	if !strings.Contains(h.m.notice.text, "seat is taken") {
		t.Errorf("notice = %q", h.m.notice.text)
	}
}

// The box closes when the hold ends from elsewhere, and when the viewer
// sits.
func TestResitBoxClosesWithHold(t *testing.T) {
	h := resitHarness(t)
	h.sendSnap(withoutResit(resitRoom("dhruv")))
	if h.m.mode != modeTable {
		t.Errorf("mode = %v after the hold ended, want the table", h.m.mode)
	}
	h = resitHarness(t)
	s := withoutResit(resitRoom("dhruv"))
	s.Table.Seats[2] = player(2, "Priya", 2000)
	s.Table.MySeat, s.Me.Seat = 2, 2
	h.sendSnap(s)
	if h.m.mode != modeTable {
		t.Errorf("mode = %v after the sit, want the table", h.m.mode)
	}
}

// An empty bank gives only the buy-in, and the box stays open.
func TestResitEmptyBank(t *testing.T) {
	s := resitRoom("dhruv")
	s.Me.Bank = 0
	h := newHarness(t, Fixture{Snap: s})
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v, want the box", h.m.mode)
	}
	v := stripANSI(h.viewAt(80, 24))
	if strings.Contains(v, "Whole bank") || !strings.Contains(v, "1 pick") {
		t.Errorf("the box with an empty bank\n%s", v)
	}
	// A next snapshot does not close the box for the empty bank.
	h.sendSnap(s)
	if h.m.mode != modeSit || h.m.notice.text == bankEmptyNotice {
		t.Errorf("mode %v notice %q after a snapshot, want the open box and no notice", h.m.mode, h.m.notice.text)
	}
	h.press("2")
	h.wantCalls()
	h.press("1")
	h.wantCalls("SitWith(-1,buyin)")
}

// When the hold ends from elsewhere (for example, the host marks the
// period settled) while the box with an empty bank is open, the box closes
// without the notice "Your bank is now empty": the bank was empty before.
func TestResitEmptyBankHoldEnds(t *testing.T) {
	s := resitRoom("dhruv")
	s.Me.Bank = 0
	h := newHarness(t, Fixture{Snap: s})
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v, want the box", h.m.mode)
	}
	h.sendSnap(withoutResit(s))
	if h.m.mode != modeTable || h.m.notice.text == bankEmptyNotice {
		t.Errorf("mode %v notice %q after the hold ended, want the table and no notice", h.m.mode, h.m.notice.text)
	}
}

// The box does not take the keys from the chat input. It opens when the
// chat closes, and the typed text stays until then.
func TestResitWaitsForChat(t *testing.T) {
	s := withoutResit(resitRoom("dhruv"))
	h := newHarness(t, Fixture{Snap: s})
	h.press("t", "h", "i")
	h.sendSnap(resitRoom("dhruv"))
	if h.m.mode != modeChat || string(h.m.chatBuf) != "hi" {
		t.Fatalf("mode = %v, chat %q: the box took the chat input", h.m.mode, string(h.m.chatBuf))
	}
	h.press("enter")
	h.wantCalls("Chat(hi)")
	wantResitBox(t, h)
}

// The box does not take the keys from the settings box of another admin.
// It opens when that box closes.
func TestResitWaitsForSettingsBox(t *testing.T) {
	s := withoutResit(resitRoom("dhruv"))
	s.Me.Admin = true
	h := newHarness(t, Fixture{Snap: s})
	h.press("u", "3")
	r := resitRoom("dhruv")
	r.Me.Admin = true
	h.sendSnap(r)
	if h.m.mode != modeStakes {
		t.Fatalf("mode = %v, the box took the settings box", h.m.mode)
	}
	h.press("esc")
	wantResitBox(t, h)
}

// The admin who changes the stakes from a seat: the settings box closes on
// success, and then the STAKES CHANGED box opens.
func TestResitAfterOwnSave(t *testing.T) {
	h := settingsHarness(t) // Devon, the host, sits in seat 0.
	h.press("u", "2000", "down", "10", "down", "20", "enter")
	h.wantCalls("SetTableSettings(10,20,2000)")
	if h.m.mode != modeTable {
		t.Fatalf("mode = %v after the save, want the table", h.m.mode)
	}
	s := resitRoom("Devon")
	s.Me = server.Me{Key: "key-Devon", Name: "Devon", Seat: -1, Bank: 2000, Admin: true, Host: true,
		Resit: &server.ResitNotice{By: "Devon", Settings: s.Settings, Seat: 0}}
	h.sendSnap(s)
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v, want the box", h.m.mode)
	}
	if v := stripANSI(h.viewAt(80, 24)); !strings.Contains(v, "Devon changed the stakes:") {
		t.Errorf("the box\n%s", v)
	}
}

// The snapshot can come before the answer of the save: the box opens
// when the settings box closes.
func TestResitSnapshotBeforeSaveAnswer(t *testing.T) {
	h := settingsHarness(t)
	h.press("u", "2000")
	// Enter without the answer: the call waits.
	_, cmd := h.m.Update(keyMsg("enter"))
	if !h.m.set.busy {
		t.Fatal("the box does not wait for the answer")
	}
	s := resitRoom("Devon")
	s.Me = server.Me{Key: "key-Devon", Name: "Devon", Seat: -1, Bank: 2000, Admin: true, Host: true,
		Resit: &server.ResitNotice{By: "Devon", Settings: s.Settings, Seat: 0}}
	h.sendSnap(s)
	if h.m.mode != modeStakes {
		t.Fatalf("mode = %v while the save runs, want the settings box", h.m.mode)
	}
	h.run(cmd)
	if h.m.mode != modeSit {
		t.Fatalf("mode = %v after the answer, want the STAKES CHANGED box", h.m.mode)
	}
}

// The box closes the help, so that the viewer sees it.
func TestResitClosesHelp(t *testing.T) {
	s := withoutResit(resitRoom("dhruv"))
	h := newHarness(t, Fixture{Snap: s})
	h.press("?")
	if !h.m.help {
		t.Fatal("no help")
	}
	h.sendSnap(resitRoom("dhruv"))
	if h.m.help || h.m.mode != modeSit {
		t.Errorf("help %v mode %v, want the box", h.m.help, h.m.mode)
	}
}

// The panic key works over the box.
func TestResitPanicF20(t *testing.T) {
	h := resitHarness(t)
	h.press("f20")
	h.wantCalls("Panic")
}

// Every STAKES CHANGED screen fits in every size, and at 80x24 and more
// the whole box shows.
func TestResitStatesFit(t *testing.T) {
	r := testRenderer()
	for _, f := range resitFixtures() {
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
			for _, want := range []string{"╭─ STAKES CHANGED ─", "changed the stakes:", "buy-in 2,000 chips (₹400)", "1  Buy-in  2,000", "Esc watch", "╰"} {
				if !strings.Contains(v, want) {
					t.Errorf("%s lacks %q\n%s", name, want, v)
				}
			}
			// The main footer line tells why the picker is open.
			foot := lineWith(v, "Stakes changed: sit again with")
			if foot == "" {
				t.Errorf("%s lacks the footer line %q\n%s", name, "Stakes changed: sit again with", v)
			}
			if strings.Contains(f.Name, "empty bank") && strings.Contains(foot, "Whole bank") {
				t.Errorf("%s: the footer line %q offers the whole bank of 0", name, foot)
			}
		}
	}
}

// The fixtures draw what their names say.
func TestResitFixtures(t *testing.T) {
	cases := []struct{ name, want string }{
		{"stakes changed box", "dhruv changed the stakes:"},
		{"stakes changed box, long admin name", "Bartholomew_ changed the stakes:"},
		{"stakes changed box, empty bank", "1 pick · ↑/↓ move · Enter sit · Esc watch"},
		{"stakes changed box, admin", "2  Whole bank  1,240"},
	}
	for _, c := range cases {
		v := stripANSI(Render(fixture(t, c.name), testRenderer(), 80, 24))
		if !strings.Contains(v, c.want) {
			t.Errorf("%s lacks %q\n%s", c.name, c.want, v)
		}
	}
}

// A narrow box puts the blinds and the buy-in on two lines.
func TestResitHeadingSplits(t *testing.T) {
	h := resitHarness(t)
	got := h.m.resitHeading(30)
	if len(got) != 3 {
		t.Fatalf("heading at 30 cells = %q, want 3 lines", got)
	}
	for _, l := range got {
		if w := len([]rune(stripANSI(l))); w > 30 {
			t.Errorf("line %q is %d cells", stripANSI(l), w)
		}
	}
	if one := h.m.resitHeading(60); len(one) != 2 {
		t.Errorf("heading at 60 cells = %q, want 2 lines", one)
	}
}
