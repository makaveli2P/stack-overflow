package tui

// Batch 16: before the turn comes, F stores the pre-move Check/Fold and C
// (or K) stores Call any. The same key again cancels, the other key
// changes the choice. On the viewer's own turn F and C act as before.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/makaveli2p/stack-overflow/internal/engine"
	"github.com/makaveli2p/stack-overflow/internal/server"
)

// batch16Sizes are the terminal sizes of the batch 16 checks.
var batch16Sizes = [][2]int{{80, 24}, {60, 18}, {90, 26}, {100, 30}, {120, 32}, {140, 40}, {188, 55}, {30, 8}}

// bodyText returns the view without the footer lines.
func bodyText(t *testing.T, view string, w, h int) string {
	t.Helper()
	n := 2
	if w >= fullW && h >= fullH {
		n = 3
	}
	lines := strings.Split(stripANSI(view), "\n")
	if len(lines) != h {
		t.Fatalf("view has %d lines, want %d", len(lines), h)
	}
	return strings.Join(lines[:h-n], "\n")
}

// ---- keys ----

// Out of turn, F and C (and K, in either case) store, cancel and change
// the pre-move. The TUI sends PreMoveNone for the same key again.
func TestPreMoveKeys(t *testing.T) {
	cases := []struct {
		fixture, key, want string
	}{
		{"6 seats, flop", "f", "SetPreMove(1)"},
		{"6 seats, flop", "F", "SetPreMove(1)"},
		{"6 seats, flop", "c", "SetPreMove(2)"},
		{"6 seats, flop", "C", "SetPreMove(2)"},
		{"6 seats, flop", "k", "SetPreMove(2)"},
		{"6 seats, flop", "K", "SetPreMove(2)"},
		{"pre-move call any, flop", "c", "SetPreMove(0)"},
		{"pre-move call any, flop", "k", "SetPreMove(0)"},
		{"pre-move call any, flop", "f", "SetPreMove(1)"},
		{"pre-move check/fold, flop", "f", "SetPreMove(0)"},
		{"pre-move check/fold, flop", "c", "SetPreMove(2)"},
		{"pre-move call any, short stack", "c", "SetPreMove(0)"},
	}
	for _, c := range cases {
		h := newHarness(t, fixture(t, c.fixture))
		h.press(c.key)
		h.wantCalls(c.want)
		if h.m.notice.text != "" {
			t.Errorf("%s %s: notice %q", c.fixture, c.key, h.m.notice.text)
		}
	}
}

// A fast second press of the same key cancels the pre-move, also before
// the snapshot of the first press comes. The TUI keeps the kind that it
// sent until a snapshot can show the answer.
func TestPreMoveFastToggle(t *testing.T) {
	// Two runes in one key message: the second rune sees the first.
	h := newHarness(t, fixture(t, "6 seats, flop"))
	_, cmd := h.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("cc")})
	h.run(cmd)
	h.wantCalls("SetPreMove(2)", "SetPreMove(0)")

	// Two presses before the next snapshot, and a switch.
	h = newHarness(t, fixture(t, "6 seats, flop"))
	h.press("c", "c", "f", "c")
	h.wantCalls("SetPreMove(2)", "SetPreMove(0)", "SetPreMove(1)", "SetPreMove(2)")
	if got := h.m.preMoveSeatLabel(); got != "call any" {
		t.Errorf("seat label before the snapshot = %q, want %q", got, "call any")
	}

	// The snapshot after the answers is the truth again: the room cleared
	// the pre-move, so C stores it again.
	h.snapshot(fixture(t, "6 seats, flop").Snap)
	h.press("c")
	h.wantCalls("SetPreMove(2)", "SetPreMove(0)", "SetPreMove(1)", "SetPreMove(2)", "SetPreMove(2)")

	// A snapshot that comes while a call is open does not hide the kind
	// that the TUI sent.
	h = newHarness(t, fixture(t, "6 seats, flop"))
	_, cmd = h.m.Update(keyMsg("c"))
	h.snapshot(fixture(t, "6 seats, flop").Snap)
	h.run(cmd)
	h.press("c")
	h.wantCalls("SetPreMove(2)", "SetPreMove(0)")

	// A refused call leaves Me.PreMove as the truth.
	h = newHarness(t, fixture(t, "pre-move call any, flop"))
	h.sess.err = server.ErrCannotPreMove
	h.press("f")
	h.sess.err = nil
	h.press("c")
	h.wantCalls("SetPreMove(1)", "SetPreMove(0)")
}

// The calls of one key message can run in any order. A call that finds a
// newer call already done does not go to the room, so the last press wins.
func TestPreMoveCallsInOrder(t *testing.T) {
	h := newHarness(t, fixture(t, "6 seats, flop"))
	_, cmd := h.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("cc")})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("cmd = %T, want a batch of 2", cmd())
	}
	h.run(batch[1])
	h.run(batch[0])
	h.wantCalls("SetPreMove(0)")
}

// The TUI sends no pre-move when the room cannot store one. Each case
// keeps the old answer to the key.
func TestPreMoveNotSent(t *testing.T) {
	stale := func(s *server.Snapshot) { s.Me.PreMove = server.PreMoveCallAny }
	cases := []struct {
		name   string
		f      Fixture
		notice string
	}{
		{"no hand", edited(t, "6 seats, flop", func(s *server.Snapshot) {
			s.Table.InHand, s.Table.ToAct, s.Deadline = false, -1, time.Time{}
		}), "not your turn"},
		{"run-out", edited(t, "6 seats, flop", func(s *server.Snapshot) { s.Table.Runout = true }), runoutNotice},
		{"run-out, stored", edited(t, "pre-move call any, flop", func(s *server.Snapshot) { s.Table.Runout = true }), runoutNotice},
		{"folded", fixture(t, "folded in the hand, may store"), "not your turn"},
		{"all-in", edited(t, "6 seats, flop", func(s *server.Snapshot) {
			me := &s.Table.Seats[s.Table.MySeat]
			me.AllIn, me.Stack = true, 0
		}), "not your turn"},
		{"spectator", fixture(t, "spectator"), "not your turn"},
		{"my seat to act, no Legal", edited(t, "6 seats, flop", func(s *server.Snapshot) {
			s.Table.ToAct = s.Table.MySeat
			stale(s)
		}), "not your turn"},
		{"nobody to act", edited(t, "6 seats, flop", func(s *server.Snapshot) {
			s.Table.ToAct, s.Deadline = -1, time.Time{}
		}), "not your turn"},
	}
	for _, c := range cases {
		for _, key := range []string{"f", "c", "k"} {
			h := newHarness(t, c.f)
			h.press(key)
			h.wantCalls()
			if !strings.Contains(h.m.notice.text, c.notice) {
				t.Errorf("%s %s: notice = %q, want %q", c.name, key, h.m.notice.text, c.notice)
			}
		}
	}
}

// On the viewer's own turn F folds and C checks or calls, as before; a
// stale Me.PreMove changes nothing.
func TestPreMoveMyTurnUnchanged(t *testing.T) {
	stale := func(s *server.Snapshot) { s.Me.PreMove = server.PreMoveCallAny }
	for _, f := range []Fixture{fixture(t, "heads-up"), edited(t, "heads-up", stale)} {
		h := newHarness(t, f)
		h.press("c")
		h.wantAction(engine.Action{Type: engine.Call})
		h = newHarness(t, f)
		h.press("f")
		h.wantAction(engine.Action{Type: engine.Fold})
		v := stripANSI(h.viewAt(140, 40))
		if strings.Contains(v, "Pre-move") || strings.Contains(v, "call any") {
			t.Errorf("my turn shows a pre-move\n%s", v)
		}
	}
}

// The turn can come before the room gets the key. The room refuses the
// pre-move; the action bar is the answer, so no notice shows. Out of
// turn, the refusal shows on the notice line.
func TestPreMoveRefusedAfterTurn(t *testing.T) {
	h := newHarness(t, fixture(t, "6 seats, flop"))
	h.sess.err = server.ErrCannotPreMove
	_, cmd := h.m.Update(keyMsg("c"))
	turn := edited(t, "6 seats, flop", func(s *server.Snapshot) {
		s.Table.ToAct = s.Table.MySeat
		s.Table.Legal = &engine.Legal{Fold: true, Call: true, CallAmount: 80, Raise: true, MinTo: 160, MaxTo: 1460, AllIn: true, AllInTo: 1460}
	})
	h.snapshot(turn.Snap)
	h.run(cmd)
	h.wantCalls("SetPreMove(2)")
	if h.m.notice.text != "" {
		t.Errorf("notice = %q, want none", h.m.notice.text)
	}

	h = newHarness(t, fixture(t, "6 seats, flop"))
	h.sess.err = server.ErrCannotPreMove
	h.press("c")
	if !h.m.notice.err || !strings.Contains(h.m.notice.text, "pre-move") {
		t.Errorf("notice = %+v, want the refusal", h.m.notice)
	}
}

// ---- footer ----

// The status line names the person to act, the clock, the pre-move, the
// chips to call now and the key that cancels it. 80 columns hold the
// whole text.
func TestPreMoveFooter(t *testing.T) {
	cases := []struct{ fixture, want string }{
		{"pre-move call any, flop", "Waiting for Priya · 9s · Pre-move: Call any (80 now) · C again cancels"},
		{"pre-move check/fold, flop", "Waiting for Priya · 9s · Pre-move: Check/Fold · F again cancels"},
		{"pre-move call any, short stack", "Waiting for Priya · 9s · Pre-move: Call any (50 now, all-in) · C again cancels"},
		{"pre-move call any, long name", "Waiting for Maximilianus · 9s · Pre-move: Call any (80 now) · C again cancels"},
	}
	for _, c := range cases {
		for _, sz := range [][2]int{{80, 24}, {140, 40}, {188, 55}} {
			h := newHarness(t, fixture(t, c.fixture))
			got := strings.TrimRight(footerLine(t, h.viewAt(sz[0], sz[1]), sz[0], sz[1], 0), " ")
			if got != c.want {
				t.Errorf("%s at %v:\n got %q\nwant %q", c.fixture, sz, got, c.want)
			}
		}
	}
	// No pre-move: the old line.
	h := newHarness(t, fixture(t, "6 seats, flop"))
	if got := strings.TrimRight(footerLine(t, h.viewAt(80, 24), 80, 24, 0), " "); got != "Waiting for Priya · 9s" {
		t.Errorf("no pre-move: %q", got)
	}
}

// A narrow line gets a shorter form. No form wraps or overflows, and each
// form keeps the pre-move and its key.
func TestPreMoveFooterShortForms(t *testing.T) {
	for _, name := range []string{"pre-move call any, long name", "pre-move check/fold, flop", "pre-move call any, short stack"} {
		h := newHarness(t, fixture(t, name))
		key, label := "C", "Call any"
		if strings.Contains(name, "check/fold") {
			key, label = "F", "Check/Fold"
		}
		prev := 0
		for w := 100; w >= 20; w-- {
			line := ansi.Strip(h.m.waitingPreMove(h.m.snap.Table.Seats[0].Name, " · 9s", w))
			n := ansi.StringWidth(line)
			if n > w && w >= 24 {
				t.Errorf("%s at %d: %d cells: %q", name, w, n, line)
			}
			if !strings.Contains(line, label) || !strings.Contains(line, " · "+key+" ") {
				t.Errorf("%s at %d: %q lacks the pre-move or its key", name, w, line)
			}
			if prev != 0 && n > prev {
				t.Errorf("%s at %d: the form grew to %d cells: %q", name, w, n, line)
			}
			prev = n
		}
		// At 60 columns the whole screen still fits.
		v := h.viewAt(60, 18)
		wantFits(t, name, v, 60, 18)
		if got := footerLine(t, v, 60, 18, 0); !strings.Contains(got, label) || !strings.Contains(got, key+" cancels") {
			t.Errorf("%s at 60x18: %q", name, got)
		}
	}
}

// ---- hints ----

// In the hand and before the turn, the hints offer F check/fold and C call
// any first. Other states do not show them.
func TestPreMoveHints(t *testing.T) {
	for _, name := range []string{"6 seats, flop", "pre-move call any, flop", "pre-move check/fold, flop"} {
		for _, sz := range [][2]int{{80, 24}, {140, 40}} {
			h := newHarness(t, fixture(t, name))
			got := hintsAt(t, h.viewAt(sz[0], sz[1]), sz[0], sz[1])
			if !strings.HasPrefix(got, "F check/fold · C call any · ") {
				t.Errorf("%s at %v: hints %q", name, sz, got)
			}
			if !strings.Contains(got, "? help") {
				t.Errorf("%s at %v: hints %q lack ? help", name, sz, got)
			}
		}
	}
	for _, name := range []string{"heads-up", "folded in the hand, may store", "spectator", "run-out, I folded", "run-out, heads-up"} {
		h := newHarness(t, fixture(t, name))
		if got := hintsAt(t, h.viewAt(140, 40), 140, 40); strings.Contains(got, "call any") || strings.Contains(got, "check/fold") {
			t.Errorf("%s: hints %q", name, got)
		}
	}
}

// The hints F check/fold and C call any are a pair. A narrow footer shows
// both or neither, never one of them.
func TestPreMoveHintsPair(t *testing.T) {
	sizes := append([][2]int{{50, 16}, {55, 16}, {65, 20}, {70, 20}}, batch16Sizes...)
	for _, name := range []string{"6 seats, flop", "pre-move call any, flop", "pre-move check/fold, flop", "pre-move call any, long name"} {
		for _, sz := range sizes {
			h := newHarness(t, fixture(t, name))
			got := hintsAt(t, h.viewAt(sz[0], sz[1]), sz[0], sz[1])
			f, c := strings.Contains(got, "F check/fold"), strings.Contains(got, "C call any")
			if f != c {
				t.Errorf("%s at %v: hints %q show one half of the pair", name, sz, got)
			}
		}
	}
	h := newHarness(t, fixture(t, "pre-move call any, long name"))
	if got := hintsAt(t, h.viewAt(60, 18), 60, 18); strings.Contains(got, "check/fold") {
		t.Errorf("60x18: hints %q, want no pair (the line is too narrow)", got)
	}
}

// ---- own seat ----

// In full mode the own seat shows one line for the stored pre-move. No
// pre-move, no line.
func TestPreMoveSeatLine(t *testing.T) {
	cases := []struct{ fixture, want, not string }{
		{"pre-move call any, flop", "call any", "check/fold"},
		{"pre-move check/fold, flop", "check/fold", "call any"},
		{"6 seats, flop", "", "call any"},
	}
	for _, c := range cases {
		for _, sz := range [][2]int{{140, 40}, {188, 55}} {
			h := newHarness(t, fixture(t, c.fixture))
			body := bodyText(t, h.viewAt(sz[0], sz[1]), sz[0], sz[1])
			if c.want != "" && !strings.Contains(body, c.want) {
				t.Errorf("%s at %v: no %q on the seat\n%s", c.fixture, sz, c.want, body)
			}
			if strings.Contains(body, c.not) || strings.Contains(body, "check/fold") && c.want != "check/fold" {
				t.Errorf("%s at %v: %q on the table\n%s", c.fixture, sz, c.not, body)
			}
			if !strings.Contains(body, "Hand #") {
				t.Errorf("%s at %v: the hand number left the seat\n%s", c.fixture, sz, body)
			}
		}
	}
}

// ---- help ----

// The help folds the pre-moves into the F and C rows, so 80x24 still
// shows the whole list.
func TestPreMoveHelpFits(t *testing.T) {
	for _, name := range []string{"pre-move call any, flop", "6 seats, flop", "heads-up", "waiting to start, seated"} {
		for _, sz := range append([][2]int{{80, 24}}, batch8Sizes...) {
			h := newHarness(t, fixture(t, name))
			h.press("?")
			v := h.viewAt(sz[0], sz[1])
			wantFits(t, name+" help", v, sz[0], sz[1])
			s := stripANSI(v)
			for _, want := range []string{"Keys", "fold · before your turn: check/fold", "check or call · before your turn: call any", "Q / Ctrl+C", "╰"} {
				if sz[1] >= 24 && !strings.Contains(s, want) {
					t.Errorf("%s help at %v lacks %q\n%s", name, sz, want, s)
				}
			}
		}
	}
}

// ---- every screen fits ----

// Every batch 16 screen fits in every size, with an exact line count.
func TestBatch16StatesFit(t *testing.T) {
	keys := [][]string{nil, {"?"}, {"tab"}}
	for _, f := range batch16Fixtures() {
		for _, k := range keys {
			for _, sz := range batch16Sizes {
				h := newHarness(t, f)
				h.press(k...)
				view := h.viewAt(sz[0], sz[1])
				name := fmt.Sprintf("%s %v", f.Name, k)
				wantFits(t, name, view, sz[0], sz[1])
				if n := len(strings.Split(view, "\n")); n != sz[1] {
					t.Errorf("%s at %v: %d lines", name, sz, n)
				}
			}
		}
	}
}
