package tui

// Batch 17: the table settings box. Between hands, an admin presses U to
// change the buy-in and the blinds (Session.SetTableSettings). The next
// buy-in, rebuy and top-up use the new buy-in, and the next hand posts the
// new blinds.

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// keySettings opens the table settings box. U is a plain letter that is
// free on the table screen, and it is far from the action keys F, C, R, B
// and A. Ctrl+S and Ctrl+Q are terminal flow control, so they are not
// safe.
const keySettings = "u"

// Notices of the table settings box.
const (
	settingsHandNotice = "Settings: wait for the hand to end."
	settingsSaved      = "Table settings changed."
	settingsSame       = "No change to the table settings."
)

// maxSetting is the largest number that a field of the box takes: 9
// digits. It is more than server.MaxBuyIn, so that the server rule, and
// not the field, refuses a buy-in that is too high.
const maxSetting = 999_999_999

// The fields of the box, in the order of the rows. The first numStakes
// fields are numbers. The last row is the friendly game switch (batch 18).
const (
	setBuyIn = iota
	setSmallBlind
	setBigBlind
	setFriendly
	numSettings
	numStakes = setFriendly
)

// settingsLabels are the row labels, by field.
var settingsLabels = [numSettings]string{setBuyIn: "Buy-in", setSmallBlind: "Small blind", setBigBlind: "Big blind", setFriendly: "Friendly game"}

// settingsLabelW is the width of the label column of the box.
const settingsLabelW = 13

// friendlyNote is the line under the Friendly game row while the switch is
// on.
const friendlyNote = "play chips · no money or stats count"

// settingsForm is the state of the table settings box.
type settingsForm struct {
	vals     [numStakes]int64
	friendly bool // the friendly game switch (batch 18)
	cursor   int  // the highlighted field
	typing   bool // the last key changed the field, so the next digit appends
	busy     bool // a SetTableSettings call is running
	err      string
}

// settings returns the values of the box.
func (f *settingsForm) settings() server.TableSettings {
	return server.TableSettings{SmallBlind: f.vals[setSmallBlind], BigBlind: f.vals[setBigBlind], BuyIn: f.vals[setBuyIn],
		Friendly: f.friendly}
}

// onSwitch reports whether the cursor is on the friendly game switch.
func (f *settingsForm) onSwitch() bool { return f.cursor == setFriendly }

// toggle turns the friendly game switch on or off.
func (f *settingsForm) toggle() {
	f.friendly = !f.friendly
	f.typing, f.err = false, ""
}

// move highlights the field step rows down, and wraps at the ends. The
// next digit then starts a new number.
func (f *settingsForm) move(step int) {
	f.cursor = (f.cursor + step + numSettings) % numSettings
	f.typing = false
}

// digit appends a typed digit, or starts a new number after other keys.
// On the switch, a digit does nothing.
func (f *settingsForm) digit(d int64) {
	if f.onSwitch() {
		return
	}
	v := &f.vals[f.cursor]
	if !f.typing {
		*v, f.typing = 0, true
	}
	if *v*10+d <= maxSetting {
		*v = *v*10 + d
	}
	f.err = ""
}

// backspace deletes the last digit, also of a prefilled number.
func (f *settingsForm) backspace() {
	if f.onSwitch() {
		return
	}
	f.vals[f.cursor] /= 10
	f.typing, f.err = true, ""
}

// clear deletes the whole number of the field.
func (f *settingsForm) clear() {
	if f.onSwitch() {
		return
	}
	f.vals[f.cursor] = 0
	f.typing, f.err = true, ""
}

// liveSettings returns the table settings in use. Snapshot.Settings holds
// them; an older server sends only the config values.
func (m *model) liveSettings() server.TableSettings {
	if ts := m.snap.Settings; ts.BuyIn > 0 {
		return ts
	}
	c := m.snap.Config
	return server.TableSettings{SmallBlind: c.SmallBlind, BigBlind: c.BigBlind, BuyIn: c.StartingStack}
}

// friendly reports whether the table plays a friendly game (batch 18): the
// chips are play chips, so no text shows their money.
func (m *model) friendly() bool { return m.snap.Settings.Friendly }

// canSettings reports whether U opens the box now: the viewer is an admin
// and no hand is live.
func (m *model) canSettings() bool {
	return m.snap.Me.Admin && !m.snap.Table.InHand
}

// openSettings opens the box with the values in use. For a viewer who is
// not an admin, U does nothing. During a hand the box does not open,
// because the room changes the settings only between hands.
func (m *model) openSettings() tea.Cmd {
	if !m.snap.Me.Admin {
		return nil
	}
	if m.snap.Table.InHand {
		m.flash(settingsHandNotice, true)
		return nil
	}
	ts := m.liveSettings()
	m.set = settingsForm{}
	m.set.vals[setBuyIn], m.set.vals[setSmallBlind], m.set.vals[setBigBlind] = ts.BuyIn, ts.SmallBlind, ts.BigBlind
	m.set.friendly = ts.Friendly
	m.mode, m.help = modeStakes, false
	return nil
}

// settingsKey handles the box. Digits type, ↑/↓ (or Tab) choose a field,
// ⌫ deletes a digit, Ctrl+U clears the field, Enter saves and Esc closes
// the box. On the Friendly game row, Tab, ← and → turn the switch on or
// off (Tab does not go to the next row there), and digits do nothing. Other keys do nothing, so that they cannot
// work as table keys behind the box.
func (m *model) settingsKey(k tea.KeyMsg) tea.Cmd {
	f := &m.set
	key := k.String()
	if key == "esc" {
		m.mode = modeTable
		return nil
	}
	if f.busy {
		return nil
	}
	switch key {
	case "up", "shift+tab":
		f.move(-1)
	case "down":
		f.move(1)
	case "tab":
		// On the Friendly game row, Tab turns the switch on or off. On
		// the other rows, Tab goes to the next row.
		if f.onSwitch() {
			f.toggle()
		} else {
			f.move(1)
		}
	case "enter":
		return m.saveSettings()
	case "left", "right":
		if f.onSwitch() {
			f.toggle()
		}
	case "backspace":
		f.backspace()
	case "ctrl+u":
		f.clear()
	default:
		if k.Type != tea.KeyRunes {
			return nil
		}
		// A paste gives several runes in one message.
		for _, r := range k.Runes {
			if r >= '0' && r <= '9' {
				f.digit(int64(r - '0'))
			}
		}
	}
	return nil
}

// saveSettings sends the values of the box. The same values close the box
// with no call. Values that break a rule of server.CheckTableSettings stay
// in the box with the reason; the room checks them again.
func (m *model) saveSettings() tea.Cmd {
	f := &m.set
	ts := f.settings()
	if ts == m.liveSettings() {
		m.mode = modeTable
		m.flash(settingsSame, false)
		return nil
	}
	// The room checks the money rate only for a new buy-in, and it does
	// not check the live stakes when only the friendly game switch
	// changes (see Session.SetTableSettings). The box does the same.
	live := m.liveSettings()
	cpu := m.perUnit()
	if ts.BuyIn == live.BuyIn {
		cpu = 1
	}
	stakes := ts
	stakes.Friendly = live.Friendly
	if stakes != live {
		if err := server.CheckTableSettings(ts, cpu); err != nil {
			f.err = err.Error()
			return nil
		}
	}
	f.busy, f.err = true, ""
	s := m.sess
	return callOK(callStakes, settingsSaved, func() error { return s.SetTableSettings(ts) })
}

// settingsDone handles the result of SetTableSettings. Success closes the
// box. An error stays in the open box, and settingsDone then returns true:
// the notice line does not show it again. When the viewer closed the box
// during the call, the notice line shows the result. When a hand started
// during the call, an error closes the box with the hand notice, because
// the viewer needs the action keys (syncSettings kept the box open only
// for the call).
func (m *model) settingsDone(err error) bool {
	m.set.busy = false
	if m.mode != modeStakes {
		return false
	}
	if err != nil && m.snap.Table.InHand {
		m.mode = modeTable
		m.flash(settingsHandNotice, true)
		return true
	}
	if err != nil {
		m.set.err = errText(err)
		return true
	}
	m.mode = modeTable
	return false
}

// syncSettings keeps the box valid for a new snapshot. The box closes
// when the viewer is no longer an admin, and when a hand starts: the box
// takes the keys, and the viewer may need the action keys. A running call
// keeps the box open until its result arrives.
func (m *model) syncSettings() {
	if m.mode != modeStakes {
		return
	}
	switch {
	case !m.snap.Me.Admin:
		m.mode = modeTable
	case m.snap.Table.InHand && !m.set.busy:
		m.mode = modeTable
		m.flash(settingsHandNotice, true)
	}
}

// ---- drawing ----

// settingsMoney returns the money of a buy-in, for example "₹400", or ""
// when the room has no currency. The caller leaves it out for play chips
// (batch 18).
func (m *model) settingsMoney(buyIn int64) string {
	c := m.currency()
	if c == "" {
		return ""
	}
	return money(toMoney(buyIn, m.perUnit()), c)
}

// onOff is the text of the friendly game switch.
func onOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// settingsBox draws the box. It is at most w cells wide.
func (m *model) settingsBox(w int) string {
	st := m.st
	f := m.set
	var rows []string
	wide := 0
	for i := range numSettings {
		var shown string
		if i == setFriendly {
			shown = onOff(f.friendly)
		} else {
			shown = chips(f.vals[i])
		}
		cursor, label := "  ", st.text.Render(padRight(settingsLabels[i], settingsLabelW))
		value := st.bold.Render(fmt.Sprintf(" %12s ", shown))
		if i == f.cursor {
			if f.typing && !f.busy && i != setFriendly {
				shown += "▏"
				if f.vals[i] == 0 {
					shown = "▏"
				}
			}
			cursor, label = st.cursor.Render("▸ "), st.gold.Render(padRight(settingsLabels[i], settingsLabelW))
			value = st.inputBox.Bold(true).Render(fmt.Sprintf(" %12s ", shown))
		}
		row := cursor + label + value
		if i == setBuyIn {
			// The value follows the switch in the box: play chips have
			// no money.
			switch cash := m.settingsMoney(f.vals[i]); {
			case f.friendly:
				row += st.dim.Render(" play chips")
			case cash != "":
				row += st.dim.Render(" chips = ") + st.text.Render(cash)
			default:
				row += st.dim.Render(" chips")
			}
		}
		rows = append(rows, row)
		wide = max(wide, ansi.StringWidth(row))
		if i == setFriendly && f.friendly {
			note := "    " + st.dim.Render(friendlyNote)
			rows = append(rows, note)
			wide = max(wide, ansi.StringWidth(note))
		}
	}
	hints := []string{
		m.hintText([]hint{{"↑/↓", "choose"}, {"0-9", "type"}, {"Enter", "save"}}),
		m.hintText([]hint{{"⌫", "delete"}, {"Esc", "cancel"}}),
	}
	if f.onSwitch() {
		hints = []string{
			m.hintText([]hint{{"↑/↓", "choose"}, {"Tab", "on/off"}, {"Enter", "save"}}),
			m.hintText([]hint{{"Esc", "cancel"}}),
		}
	}
	if f.busy {
		hints = []string{st.dim.Render("Saving…"), m.hintText([]hint{{"Esc", "close"}})}
	}
	for _, h := range hints {
		wide = max(wide, ansi.StringWidth(h))
	}
	bw := min(max(wide, 42)+4, w)
	lines := append([]string{""}, rows...)
	lines = append(lines, "")
	if f.err != "" {
		// The reason can be longer than the box: it goes on more lines.
		text := ansi.Wordwrap("✗ "+f.err, max(bw-6, 1), "")
		for i, l := range strings.Split(text, "\n") {
			if i > 0 {
				l = "  " + l
			}
			lines = append(lines, st.err.Render(l))
		}
	}
	lines = append(lines, hints...)
	return m.titledBox("TABLE SETTINGS", lines, bw, colGold)
}

// settingsLine is the main footer line while the box is open. A narrow
// line gets a shorter text.
func (m *model) settingsLine(w int) string {
	st := m.st
	head := "Table settings"
	for _, tail := range []string{" · the next hand uses them · seated players sit again", " · the next hand uses them"} {
		if ansi.StringWidth(head+tail) <= w {
			return st.gold.Render(head) + st.dim.Render(tail)
		}
	}
	return st.gold.Render(head)
}
