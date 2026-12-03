package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// sitPicker is the state of the buy-in picker. S opens it when the bank
// holds chips. It also opens by itself when the room holds a seat for the
// viewer after a change of the stakes (batch 17, see syncResit).
type sitPicker struct {
	cursor int  // the highlighted option
	busy   bool // a SitWithMode call is running
	resit  bool // the picker opened for a held seat (Me.Resit)
	// friendly is the mode of the table when the picker opened (batch
	// 18). Me.Bank is the bank of that mode.
	friendly bool
}

// sitOption is one row of the buy-in picker.
type sitOption struct {
	key    string // the key that picks the option at once
	label  string
	amount int64  // the chips that go to the table
	detail string // where the chips come from, or ""
	choice server.SitChoice
}

// sitOptions returns the two rows of the picker: a buy-in of
// StartingStack, and the whole bank. For a held seat with an empty bank
// (Me.Resit), the picker has only the buy-in: "Whole bank 0" would buy a
// full StartingStack too. In a friendly game (batch 18) Me.Bank is the
// play bank, and the second row is "Play bank".
func (m *model) sitOptions() []sitOption {
	bank, stack := m.snap.Me.Bank, m.snap.Config.StartingStack
	whole := "Whole bank"
	if m.friendly() {
		whole = "Play bank"
	}
	opts := []sitOption{
		{key: "1", label: "Buy-in", amount: stack, detail: m.buyInDetail(bank, stack), choice: server.SitBuyIn},
		{key: "2", label: whole, amount: bank, choice: server.SitWholeBank},
	}
	if m.snap.Me.Resit != nil && bank <= 0 {
		opts = opts[:1]
	}
	return opts
}

// buyInDetail tells where the chips of one buy-in come from. A bank that
// covers the buy-in keeps the rest: "1,450 stays in bank". A smaller bank
// goes to the table, and the player buys the difference:
// "300 from bank + 700 top-up ₹350". An empty bank gives "". In a
// friendly game the chips are free play chips: "play chips (free)",
// "1,450 stays in play bank" and "300 from play bank + 700 free".
func (m *model) buyInDetail(bank, stack int64) string {
	switch {
	case bank <= 0 && m.friendly():
		return "play chips (free)"
	case bank <= 0:
		return ""
	case bank >= stack && m.friendly():
		return chips(bank-stack) + " stays in play bank"
	case bank >= stack:
		return chips(bank-stack) + " stays in bank"
	}
	return m.topUpText(bank, stack)
}

// topUpText is the split of a buy-in that the bank covers only in part:
// "300 from bank + 700 top-up ₹350". The money is the price of the
// top-up chips. In a friendly game the top-up is free and has no money:
// "300 from play bank + 700 free".
func (m *model) topUpText(bank, stack int64) string {
	buy := stack - bank
	if m.friendly() {
		return chips(bank) + " from play bank + " + chips(buy) + " free"
	}
	return chips(bank) + " from bank + " + chips(buy) + " top-up " + money(toMoney(buy, m.perUnit()), m.currency())
}

// rebuyText is the label of the B key for a busted player. The rebuy
// takes the chips from the bank first. A shared frame (m.public) shows
// only the amount: "from bank" and the top-up tell the viewer's bank. In
// a friendly game the label names the play bank or the free play chips.
func (m *model) rebuyText() (label, detail string) {
	bank, stack := m.snap.Me.Bank, m.snap.Config.StartingStack
	label = "Buy back in for " + chips(stack)
	switch {
	case m.public:
		// The label only: no "from bank" and no top-up.
	case m.friendly() && bank >= stack:
		label += " from play bank"
	case m.friendly() && bank <= 0:
		label += " play chips (free)"
	case bank >= stack:
		label += " from bank"
	case bank > 0:
		detail = m.topUpText(bank, stack)
	}
	return label, detail
}

// syncPicker keeps the picker valid for a new snapshot. The picker
// closes when the viewer has a seat. It also closes when the bank becomes
// empty (for example, the host marks the period settled), because the
// picker is only for a bank > 0: with an empty bank, "Whole bank 0" would
// buy a full StartingStack. S then sits at once with a buy-in. When the
// host starts or ends a friendly game (batch 18), the picker closes with
// a notice about the new mode, and not with the notice of an empty bank:
// Me.Bank then is the bank of the other mode, and the real bank did not
// change. A picker for a held seat stays open: the room sends a new
// Me.Resit with the new mode. A running SitWithMode call keeps the picker
// open until its result arrives.
func (m *model) syncPicker() {
	if m.mode != modeSit {
		return
	}
	if _, seated := m.mySeat(); seated {
		m.mode = modeTable
		return
	}
	if m.pick.resit && m.snap.Me.Resit == nil && !m.pick.busy {
		// The hold ended from elsewhere (for example, the host marked the
		// period settled). The picker opened for the hold, so it closes
		// without the notice: an empty bank was empty before.
		m.mode = modeTable
		return
	}
	if !m.pick.resit && !m.pick.busy && m.pick.friendly != m.friendly() {
		m.mode = modeTable
		if m.friendly() {
			m.flash(friendlyStartedNotice, false)
		} else {
			m.flash(friendlyEndedNotice, false)
		}
		return
	}
	if m.snap.Me.Bank <= 0 && !m.pick.busy && m.snap.Me.Resit == nil {
		m.mode = modeTable
		m.flash(bankEmptyNotice, false)
	}
}

// The notices that tell the viewer why the picker closed.
const (
	bankEmptyNotice       = "Your bank is now empty. Press S to buy in."
	friendlyStartedNotice = "The host started a friendly game. Press S to sit with play chips."
	friendlyEndedNotice   = "The host ended the friendly game. Press S to sit with real money."
)

// sitKey handles the buy-in picker. 1 and 2 sit at once, ↑/↓ move the
// highlight, Enter picks it and Esc closes the picker. For a held seat,
// Esc also gives the seat up (the viewer watches). Other keys do nothing,
// so that they cannot work as table keys (1-3 show cards, Q quits, D
// opens the stats) behind the picker.
func (m *model) sitKey(key string) tea.Cmd {
	n := len(m.sitOptions())
	switch key {
	case "esc":
		if m.snap.Me.Resit != nil {
			return m.releaseSeat()
		}
		m.mode = modeTable
		return nil
	}
	if m.pick.busy {
		return nil
	}
	switch key {
	case "up", "shift+tab":
		m.pick.cursor = (m.pick.cursor + n - 1) % n
	case "down", "tab":
		m.pick.cursor = (m.pick.cursor + 1) % n
	case "enter":
		return m.pickSit(m.pick.cursor)
	case "1", "2":
		return m.pickSit(int(key[0] - '1'))
	}
	return nil
}

// pickSit sits down with option i of the picker.
func (m *model) pickSit(i int) tea.Cmd {
	opts := m.sitOptions()
	if i < 0 || i >= len(opts) {
		return nil
	}
	m.pick.cursor, m.pick.busy = i, true
	m.answerResit() // -1 takes the held seat.
	s, c, friendly := m.sess, opts[i].choice, m.friendly()
	return call(callSit, func() error { return s.SitWithMode(-1, c, friendly) })
}

// ---- drawing ----

// pickerBox draws the picker. It is at most w cells wide.
func (m *model) pickerBox(w int) string {
	st := m.st
	opts := m.sitOptions()
	rows := make([][2]string, len(opts))
	wide := 0
	for i, o := range opts {
		cursor, label := "  ", st.text.Render(o.label)
		if i == m.pick.cursor {
			cursor, label = st.cursor.Render("▸ "), st.gold.Render(o.label)
		}
		rows[i][0] = cursor + st.gold.Render(o.key) + "  " + label + "  " + st.bold.Render(chips(o.amount))
		if o.detail != "" {
			rows[i][1] = st.dim.Render(o.detail)
		}
		wide = max(wide, ansi.StringWidth(rows[i][0])+3+ansi.StringWidth(rows[i][1]))
	}
	resit := m.snap.Me.Resit != nil
	hintLine := m.hintText(m.sitHints(resit))
	if m.pick.busy {
		hintLine = st.dim.Render("Sitting down…")
	}
	inner := max(wide, ansi.StringWidth(hintLine), 30)
	var head []string
	if resit {
		head = m.resitHeading(max(w-4, 1))
		for _, l := range head {
			inner = max(inner, ansi.StringWidth(l))
		}
	}
	bw := min(inner+4, w)
	// A detail that does not fit next to the amount goes on its own line
	// under the label.
	split := wide > bw-4
	lines := []string{""}
	title := "SIT DOWN WITH"
	if resit {
		lines, title = append(head, ""), resitTitleOf(m.snap.Me.Resit)
	}
	for _, r := range rows {
		switch {
		case r[1] == "":
			lines = append(lines, r[0])
		case split:
			lines = append(lines, r[0], strings.Repeat(" ", 5)+r[1])
		default:
			lines = append(lines, r[0]+st.faint.Render(" · ")+r[1])
		}
	}
	lines = append(lines, "", hintLine)
	return m.titledBox(title, lines, bw, colGold)
}

// sitLine is the main footer line while the picker is open: "Sit down
// with 1 Buy-in 1,000  2 Whole bank 3,450". For a held seat it starts
// with "Stakes changed: sit again with".
func (m *model) sitLine() string {
	label := "Sit down with"
	if m.snap.Me.Resit != nil {
		label = "Stakes changed: sit again with"
	}
	line := m.st.gold.Render(label)
	for i, o := range m.sitOptions() {
		sep := " "
		if i > 0 {
			sep = "  "
		}
		line += sep + m.btn(o.key, o.label+" "+chips(o.amount))
	}
	return line
}

// sitHints are the key hints in the picker. For a held seat, Esc watches,
// and an empty bank gives only option 1.
func (m *model) sitHints(resit bool) []hint {
	pick, esc := "1/2", "cancel"
	if len(m.sitOptions()) == 1 {
		pick = "1"
	}
	if resit {
		esc = "watch"
	}
	return []hint{{pick, "pick"}, {"↑/↓", "move"}, {"Enter", "sit"}, {"Esc", esc}}
}

// ansiReset ends every SGR style.
const ansiReset = "\x1b[0m"

// overlay draws box in the middle of the first areaW columns of block,
// which is h lines high. The block shows around the box.
func overlay(block, box string, areaW, h int) string {
	bg := strings.Split(fixHeight(block, h), "\n")
	fg := strings.Split(box, "\n")
	bw := lipgloss.Width(box)
	x := max((areaW-bw)/2, 0)
	y := max((h-len(fg))/2, 0)
	for i, l := range fg {
		if y+i >= len(bg) {
			break
		}
		row := bg[y+i]
		left := padRight(ansi.Truncate(row, x, ""), x)
		if strings.Contains(left, "\x1b") {
			// A cut style must not colour the box.
			left += ansiReset
		}
		right := ansi.TruncateLeft(row, x+bw, "")
		bg[y+i] = left + padRight(l, bw) + right
	}
	return strings.Join(bg, "\n")
}
