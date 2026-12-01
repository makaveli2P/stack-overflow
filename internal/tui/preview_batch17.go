package tui

import (
	"time"

	"github.com/makaveli2p/stack-overflow/internal/server"
)

// batch17Fixtures are the screens of batch 17: an admin presses U between
// hands to change the buy-in and the blinds. The room uses the defaults:
// a buy-in of 1,000 chips (₹200 at 5 chips for ₹1) and blinds 5/10.
func batch17Fixtures() []Fixture {
	return []Fixture{fxSettingsOpen(), fxSettingsTyped(), fxSettingsError(), fxSettingsSaving(), fxSettingsBetween()}
}

// settingsRoom is the waiting room with the default settings, seen by
// Devon, who is the host.
func settingsRoom() server.Snapshot {
	s := waitingRoom()
	withDefaultSettings(&s)
	return s
}

// withDefaultSettings sets the default stakes and money rate, and makes
// the viewer the host.
func withDefaultSettings(s *server.Snapshot) {
	s.Config.SmallBlind, s.Config.BigBlind, s.Config.StartingStack = 5, 10, 1000
	s.Config.ChipsPerUnit, s.Config.Currency = 5, "₹"
	s.Settle.ChipsPerUnit, s.Settle.Currency = 5, "₹"
	s.Settings = server.TableSettings{SmallBlind: 5, BigBlind: 10, BuyIn: 1000}
	s.Table.SmallBlind, s.Table.BigBlind = 5, 10
	s.Me.Admin, s.Me.Host = true, true
}

// fxSettingsOpen: U opens the box with the values in use.
func fxSettingsOpen() Fixture {
	return Fixture{Name: "settings box, defaults", Snap: settingsRoom(), Keys: []string{"u"}}
}

// fxSettingsTyped: the host types a buy-in of 2,000 (₹400) and blinds
// 10/20. The cursor is on the big blind.
func fxSettingsTyped() Fixture {
	return Fixture{Name: "settings box, typed values", Snap: settingsRoom(),
		Keys: []string{"u", "2000", "down", "10", "down", "20"}}
}

// fxSettingsError: a buy-in of 50 chips is less than 10 big blinds. The
// box stays open with the reason.
func fxSettingsError() Fixture {
	return Fixture{Name: "settings box, error", Snap: settingsRoom(), Keys: []string{"u", "50", "enter"}}
}

// fxSettingsSaving: Enter sent the call, and the box waits for the answer.
func fxSettingsSaving() Fixture {
	return Fixture{Name: "settings box, saving", Snap: settingsRoom(), Keys: []string{"u", "2000", "enter"}}
}

// fxSettingsBetween: the box between two hands of a running game.
func fxSettingsBetween() Fixture {
	s := baseSnap("Devon", table(6, player(0, "Devon", 1240), player(2, "Priya", 2310), player(4, "Sam", 450)), 0)
	withDefaultSettings(&s)
	s.NextHandAt = previewNow.Add(4 * time.Second)
	return Fixture{Name: "settings box, between hands", Snap: s, Keys: []string{"u", "down", "10"}}
}

// resitFixtures are the screens of a change of the stakes: the room stood
// up every seated player and holds their seats (Me.Resit). The sit picker
// opens by itself with the title "STAKES CHANGED".
func resitFixtures() []Fixture {
	return []Fixture{fxResit(), fxResitLongName(), fxResitEmptyBank(), fxResitAdmin()}
}

// resitRoom is the room right after dhruv changed the stakes to 10/20 with
// a buy-in of 2,000 chips (₹400). Nobody sits. Priya had seat 2 and has
// 3,450 chips in the bank.
func resitRoom(by string) server.Snapshot {
	s := baseSnap("Priya", table(6), -1)
	ts := server.TableSettings{SmallBlind: 10, BigBlind: 20, BuyIn: 2000}
	s.Config.SmallBlind, s.Config.BigBlind, s.Config.StartingStack = ts.SmallBlind, ts.BigBlind, ts.BuyIn
	s.Config.ChipsPerUnit, s.Config.Currency = 5, "₹"
	s.Settle.ChipsPerUnit, s.Settle.Currency = 5, "₹"
	s.Settings = ts
	s.Table.SmallBlind, s.Table.BigBlind = ts.SmallBlind, ts.BigBlind
	s.Spectators = []string{"Devon", "Priya", "Sam", by}
	s.Log = append(s.Log, "Uncalled 40 returned to Devon", "Devon wins 60 from the main pot",
		by+" changed the stakes to 10/20, buy-in 2,000 chips (₹400). Everyone sits again.")
	s.Me.Bank = 3450
	s.Me.Resit = &server.ResitNotice{By: by, Settings: ts, Seat: 2}
	return s
}

// fxResit: the box opens by itself for Priya.
func fxResit() Fixture {
	return Fixture{Name: "stakes changed box", Snap: resitRoom("dhruv")}
}

// fxResitLongName: an admin name of 12 characters, the longest name.
func fxResitLongName() Fixture {
	return Fixture{Name: "stakes changed box, long admin name", Snap: resitRoom("Bartholomew_")}
}

// fxResitEmptyBank: Priya was busted, so the bank is empty. The box has
// only the buy-in.
func fxResitEmptyBank() Fixture {
	s := resitRoom("dhruv")
	s.Me.Bank = 0
	return Fixture{Name: "stakes changed box, empty bank", Snap: s}
}

// fxResitAdmin: dhruv, the admin, was seated too. The box opens after the
// settings box closes.
func fxResitAdmin() Fixture {
	s := resitRoom("dhruv")
	s.Me.Key, s.Me.Name, s.Me.Admin, s.Me.Host = "key-dhruv", "dhruv", true, true
	s.Me.Bank = 1240
	return Fixture{Name: "stakes changed box, admin", Snap: s}
}
