package tui

import (
	"time"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// batch18Fixtures are the screens of batch 18: the host switches the table
// to a friendly game in the table settings box. In a friendly game the
// players play with free play chips, and nothing counts.
func batch18Fixtures() []Fixture {
	return []Fixture{
		fxFriendlySettingsOn(), fxFriendlySettingsSwitch(), fxFriendlyHeader(), fxFriendlyHeaderBusted(),
		fxFriendlySitPicker(), fxFriendlySitPickerTopUp(), fxFriendlyResitOn(), fxFriendlyResitOff(), fxFriendlyStats(),
	}
}

// withFriendly makes s a snapshot of a friendly game.
func withFriendly(s *server.Snapshot) {
	s.Settings.Friendly = true
}

// fxFriendlySettingsOn: the host moves to the Friendly game row and turns
// the switch on. The buy-in shows "play chips" in place of the money.
func fxFriendlySettingsOn() Fixture {
	return Fixture{Name: "friendly: settings box, switch on", Snap: settingsRoom(), Keys: []string{"u", "up", "tab"}}
}

// fxFriendlySettingsSwitch: the box of a friendly game opens with the
// switch on. The cursor is on the buy-in.
func fxFriendlySettingsSwitch() Fixture {
	s := settingsRoom()
	withFriendly(&s)
	return Fixture{Name: "friendly: settings box in a friendly game", Snap: s, Keys: []string{"u"}}
}

// friendlyTable is a running friendly game between hands, seen by Devon.
// The leaderboard shows the play ledger.
func friendlyTable() server.Snapshot {
	s := baseSnap("Devon", table(6, player(0, "Devon", 1240), player(2, "Priya", 2310), player(4, "Sam", 450)), 0)
	withDefaultSettings(&s)
	withFriendly(&s)
	s.Me.Admin, s.Me.Host = false, false
	s.Spectators = []string{"Omar"}
	s.NextHandAt = previewNow.Add(4 * time.Second)
	s.Log = append(s.Log, "dhruv started a friendly game: play chips, nothing counts. Everyone sits again.")
	return s
}

// fxFriendlyHeader: the header shows FRIENDLY before the blinds.
func fxFriendlyHeader() Fixture {
	return Fixture{Name: "friendly: header", Snap: friendlyTable()}
}

// fxFriendlyHeaderBusted: a busted player in a friendly game. The rebuy
// gives free play chips, with no money.
func fxFriendlyHeaderBusted() Fixture {
	s := friendlyTable()
	s.Table.Seats = append(s.Table.Seats[:0:0], s.Table.Seats...)
	s.Table.Seats[0].Stack, s.Table.Seats[0].Busted = 0, true
	s.Me.Bank = 300
	return Fixture{Name: "friendly: busted, top-up", Snap: s}
}

// friendlySpectator is Omar, who watches a friendly game with a play
// bank of 3,450.
func friendlySpectator(bank int64) server.Snapshot {
	s := friendlyTable()
	s.Table.MySeat = -1
	s.Me = server.Me{Key: "key-Omar", Name: "Omar", Seat: -1, Bank: bank}
	s.Leaderboard = append(s.Leaderboard, server.Standing{Name: "Omar", Net: 2450, BuyIns: 1, Online: true})
	return s
}

// fxFriendlySitPicker: S opens the picker. The options name the play
// bank and the free play chips.
func fxFriendlySitPicker() Fixture {
	return Fixture{Name: "friendly: sit picker", Snap: friendlySpectator(3450), Keys: []string{"s"}}
}

// fxFriendlySitPickerTopUp: a play bank smaller than a buy-in. The rest
// of the buy-in is free.
func fxFriendlySitPickerTopUp() Fixture {
	return Fixture{Name: "friendly: sit picker, small play bank", Snap: friendlySpectator(300), Keys: []string{"s"}}
}

// fxFriendlyResitOn: dhruv started a friendly game, and Priya sits again
// with play chips.
func fxFriendlyResitOn() Fixture {
	s := resitRoom("dhruv")
	ts := s.Settings
	ts.Friendly = true
	s.Settings = ts
	s.Me.Resit = &server.ResitNotice{By: "dhruv", Settings: ts, Seat: 2}
	s.Me.Bank = 0
	s.Log[len(s.Log)-1] = "dhruv started a friendly game at 10/20, buy-in 2,000 chips: play chips, nothing counts. Everyone sits again."
	return Fixture{Name: "friendly: stakes changed box, on", Snap: s}
}

// fxFriendlyResitOff: dhruv ended the friendly game. Priya sits again
// with real money.
func fxFriendlyResitOff() Fixture {
	s := resitRoom("dhruv")
	s.Me.Resit.EndedFriendly = true
	s.Log[len(s.Log)-1] = "dhruv ended the friendly game. Real money counts again. Everyone sits again."
	return Fixture{Name: "friendly: stakes changed box, off", Snap: s}
}

// fxFriendlyStats: the stats screen keeps the real values, with a line
// that the hands of the friendly game do not count.
func fxFriendlyStats() Fixture {
	f := dashSnap()
	withFriendly(&f)
	return Fixture{Name: "friendly: stats", Snap: f, Keys: []string{"d"}}
}
