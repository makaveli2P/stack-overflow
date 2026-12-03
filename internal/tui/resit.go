package tui

// Batch 17: a change of the stakes stands up every seated player, and the
// room holds their seats (server Me.Resit). The sit picker then opens by
// itself with the title "STAKES CHANGED" and the new stakes. 1 and 2 sit
// in the held seat; Esc gives the seat up (Session.ReleaseSeat).

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// resitTitle is the title of the sit picker while the room holds a seat
// for the viewer. A change to a friendly game or back to real money has
// its own title (batch 18, see resitTitleOf).
const resitTitle = "STAKES CHANGED"

// The titles and notes of the picker for a change of the mode (batch 18).
const (
	friendlyTitle  = "FRIENDLY GAME"
	realMoneyTitle = "REAL MONEY"
	friendlyResit  = "Friendly game: play chips, nothing counts."
	realMoneyResit = "Real money counts again."
)

// resitTitleOf returns the title of the picker for the held seat n.
func resitTitleOf(n *server.ResitNotice) string {
	switch {
	case n == nil:
		return resitTitle
	case n.Settings.Friendly:
		return friendlyTitle
	case n.EndedFriendly:
		return realMoneyTitle
	}
	return resitTitle
}

// syncResit opens the sit picker when the room holds a seat for the viewer
// and the viewer did not answer the notice yet. Update calls it after each
// message, so the picker also opens when another box or a text input
// closes: it never takes the keys from a text input or another box. When
// the hold ends, a picker that opened for it closes.
func (m *model) syncResit() {
	n := m.snap.Me.Resit
	if n == nil {
		m.resitSeen = nil
		if m.mode == modeSit && m.pick.resit && !m.pick.busy {
			m.mode = modeTable
		}
		return
	}
	if m.resitSeen != nil && *m.resitSeen == *n {
		return
	}
	if !m.haveSnap || m.gone || m.panic.on || m.mode != modeTable {
		return
	}
	if _, seated := m.mySeat(); seated {
		return
	}
	m.openResit()
}

// openResit opens the sit picker for a held seat. The help closes, so that
// the viewer sees the picker.
func (m *model) openResit() {
	m.mode, m.pick, m.help = modeSit, sitPicker{resit: true, friendly: m.friendly()}, false
}

// answerResit marks the notice of the held seat as answered: the viewer
// sat down or chose to watch, so the picker does not open again for it.
// A new change of the stakes gives a new notice.
func (m *model) answerResit() {
	if n := m.snap.Me.Resit; n != nil {
		seen := *n
		m.resitSeen = &seen
	}
}

// releaseSeat closes the picker and gives up the held seat: the viewer
// watches.
func (m *model) releaseSeat() tea.Cmd {
	m.mode = modeTable
	m.answerResit()
	if m.pick.busy {
		// A sit call runs; its result decides. On an error the picker
		// opens again (see callDone).
		return nil
	}
	s := m.sess
	return call(callPlain, s.ReleaseSeat)
}

// resitHeading returns the lines at the top of the picker for a held
// seat, each at most w cells wide: "dhruv changed the stakes:" and
// "blinds 10/20 · buy-in 2,000 chips (₹400)". A narrow box gets the
// blinds and the buy-in on two lines. For a friendly game the buy-in has
// no money, and a last line says that nothing counts. After the end of a
// friendly game, a last line says that real money counts again.
func (m *model) resitHeading(w int) []string {
	st := m.st
	n := m.snap.Me.Resit
	if n == nil {
		return nil
	}
	ts := n.Settings
	blinds := "blinds " + chips(ts.SmallBlind) + "/" + chips(ts.BigBlind)
	buyIn := "buy-in " + chips(ts.BuyIn) + " chips"
	if cash := m.settingsMoney(ts.BuyIn); cash != "" && !ts.Friendly {
		buyIn += " (" + cash + ")"
	}
	lines := []string{st.me.Render(n.By) + st.text.Render(" changed the stakes:")}
	if one := blinds + " · " + buyIn; ansi.StringWidth(one) <= w {
		lines = append(lines, st.text.Render(one))
	} else {
		lines = append(lines, st.text.Render(blinds), st.text.Render(buyIn))
	}
	switch {
	case ts.Friendly:
		lines = append(lines, st.info.Render(friendlyResit))
	case n.EndedFriendly:
		lines = append(lines, st.info.Render(realMoneyResit))
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return lines
}
