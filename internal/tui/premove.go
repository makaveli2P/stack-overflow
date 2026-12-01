package tui

import (
	"errors"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// Batch 16: before the turn comes, F stores the pre-move Check/Fold and C
// (or K) stores Call any. The room keeps the choice (Me.PreMove) and plays
// it at the start of the turn. The same key again cancels the choice, and
// the other key changes it. On the viewer's own turn, F and C act as
// before.

// canPreMove reports whether F and C store a pre-move now: a live hand
// with no run-out, another player must act, and the viewer holds live
// cards, has not folded and is not all-in.
func (m *model) canPreMove() bool {
	t := m.snap.Table
	me, ok := m.mySeat()
	if !ok || !t.InHand || t.Runout || t.Legal != nil {
		return false
	}
	if t.ToAct < 0 || t.ToAct >= len(t.Seats) || t.ToAct == t.MySeat {
		return false
	}
	return me.InHand && me.HasCards && !me.Folded && !me.AllIn && me.Stack > 0
}

// preMove sends the pre-move of key F (PreMoveCheckFold) or C
// (PreMoveCallAny). When the viewer already holds that kind, it sends
// PreMoveNone, so that the same key again cancels the choice. The held
// kind is the last kind that the TUI sent, until a snapshot can show the
// answer (myPreMove). So a fast second press cancels, also before the
// snapshot of the first press comes.
func (m *model) preMove(k server.PreMove) tea.Cmd {
	if m.myPreMove() == k {
		k = server.PreMoveNone
	}
	return m.pm.send(m.sess, k)
}

// myPreMove is the pre-move that the viewer holds: the last kind that the
// TUI sent while the answer is not in a snapshot, else Me.PreMove.
func (m *model) myPreMove() server.PreMove {
	if m.pm.held {
		return m.pm.kind
	}
	return m.snap.Me.PreMove
}

// preMoveSend records the SetPreMove calls of the TUI. Each call runs off
// the update loop, and the loop can start two calls before the first one
// ends (two F or C presses in one key message). The calls go through one
// line in the order of the presses.
type preMoveSend struct {
	kind server.PreMove // the kind of the last call
	held bool           // kind is newer than Me.PreMove
	open int            // calls with no answer yet
	seq  uint64         // the number of the last call
	line *preMoveLine
}

// preMoveLine puts the SetPreMove calls in order. last is the number of
// the newest call that went to the room.
type preMoveLine struct {
	mu   sync.Mutex
	last uint64
}

// send returns the command that calls SetPreMove(k). A call that finds a
// newer call already done does not go to the room: the newer kind is the
// last choice of the viewer.
func (p *preMoveSend) send(s session, k server.PreMove) tea.Cmd {
	if p.line == nil {
		p.line = &preMoveLine{}
	}
	p.seq++
	p.kind, p.held = k, true
	p.open++
	line, seq := p.line, p.seq
	return call(callPreMove, func() error {
		line.mu.Lock()
		defer line.mu.Unlock()
		if seq < line.last {
			return nil
		}
		line.last = seq
		return s.SetPreMove(k)
	})
}

// answer records the end of one SetPreMove call. When the last open call
// fails, the room did not change the pre-move, and Me.PreMove is correct
// again.
func (p *preMoveSend) answer(err error) {
	p.open = max(p.open-1, 0)
	if err != nil && p.open == 0 {
		p.held = false
	}
}

// snapshot records a new snapshot. When no call is open, the room sent
// the snapshot after the answer, so Me.PreMove is correct again.
func (p *preMoveSend) snapshot() {
	if p.open == 0 {
		p.held = false
	}
}

// preMoveDone handles the answer to SetPreMove. The turn can come before
// the room gets the key. Then the room refuses the pre-move, and the
// action bar is the answer: no notice shows.
func (m *model) preMoveDone(err error) bool {
	return errors.Is(err, server.ErrCannotPreMove) && m.snap.Table.Legal != nil
}

// preMoveKey returns the key that cancels the stored pre-move, and the
// name of that pre-move. It returns "" when no pre-move shows.
func (m *model) preMoveKey() (key, name string) {
	if !m.canPreMove() {
		return "", ""
	}
	switch m.myPreMove() {
	case server.PreMoveCheckFold:
		return "F", "Check/Fold"
	case server.PreMoveCallAny:
		return "C", "Call any"
	}
	return "", ""
}

// preMoveOwe returns the chips that the viewer must put in now to call:
// the same sum as the engine's CallAmount, which caps the call at the
// stack. Legal is nil when it is not the viewer's turn, so the sum comes
// from the table view.
func (m *model) preMoveOwe() (owe int64, allIn bool) {
	t := m.snap.Table
	me, ok := m.mySeat()
	if !ok {
		return 0, false
	}
	owe = min(t.CurrentBet-me.Bet, me.Stack)
	return owe, owe > 0 && owe >= me.Stack
}

// preMoveSeatLabel is the line on the viewer's own seat for the stored
// pre-move: "check/fold" or "call any". It is "" when no pre-move shows.
func (m *model) preMoveSeatLabel() string {
	_, name := m.preMoveKey()
	return strings.ToLower(name)
}

// waitingPreMove is the status line while the viewer waits with a stored
// pre-move, for example "Waiting for Priya · 9s · Pre-move: Call any
// (40 now) · C again cancels". who and left are the waiting part
// ("Priya", " · 9s"). A narrow line gets a shorter form; the last form
// keeps only the pre-move and its key.
func (m *model) waitingPreMove(who, left string, w int) string {
	st := m.st
	key, name := m.preMoveKey()
	now, short := "", ""
	if key == "C" {
		if owe, allIn := m.preMoveOwe(); owe > 0 {
			now, short = " ("+chips(owe)+" now)", " ("+chips(owe)+")"
			if allIn {
				now, short = " ("+chips(owe)+" now, all-in)", " (all-in)"
			}
		}
	}
	type form struct {
		wait      bool   // show "Waiting for <who><left> · "
		lead, amt string // "Pre-move: Call any", " (40 now)"
		tail      string // " again cancels"
	}
	forms := []form{
		{true, "Pre-move: " + name, now, " again cancels"},
		{true, "Pre-move: " + name, now, " cancels"},
		{true, name, short, " cancels"},
		{true, name, "", " cancels"},
		{false, "Pre-move: " + name, now, " cancels"},
		{false, name, short, " cancels"},
		{false, name, "", " cancels"},
	}
	waitText := "Waiting for " + who + left + " · "
	f := forms[len(forms)-1]
	for _, try := range forms {
		n := ansi.StringWidth(try.lead + try.amt + " · " + key + try.tail)
		if try.wait {
			n += ansi.StringWidth(waitText)
		}
		if n <= w {
			f = try
			break
		}
	}
	s := ""
	if f.wait {
		s = st.dim.Render("Waiting for ") + st.gold.Render(who) + st.dim.Render(left+" · ")
	}
	return s + st.text.Render(f.lead) + st.dim.Render(f.amt+" · ") + st.gold.Render(key) + st.dim.Render(f.tail)
}
