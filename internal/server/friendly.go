package server

import "fmt"

// Batch 18: the friendly game. The host switches the table to a friendly
// game in the table settings (TableSettings.Friendly). In a friendly game
// nothing counts: the players play with play chips, and no hand changes a
// bank, a buy-in count, a stat or settle-up. See DESIGN.md "Batch 18:
// friendly game".

// playLedger is the play ledger of one account in a friendly game. It has
// the same shape as the money fields of account: the play bank, the
// number of free buy-ins and the play chips that the room gave. It is in
// memory only.
type playLedger struct {
	Bank        int64
	BuyIns      int
	BoughtChips int64
}

// chipBook is the ledger that a sit, a rebuy, a top-up and a stand-up use.
// In a real game it is the account. In a friendly game it is the play
// ledger, so these paths have one code for the two modes.
type chipBook interface {
	// bank returns the chips in the bank.
	bank() int64
	// take moves the chips of p out of the bank and records the purchase.
	take(p chipPlan)
	// deposit adds chips to the bank.
	deposit(chips int64)
}

func (a *account) bank() int64         { return a.Bank }
func (a *account) deposit(chips int64) { a.Bank += chips }

func (l *playLedger) bank() int64         { return l.Bank }
func (l *playLedger) deposit(chips int64) { l.Bank += chips }

// take moves the chips of p out of the play bank. The room gives the rest
// for free. A gift of more than zero chips counts as one play buy-in.
func (l *playLedger) take(p chipPlan) {
	l.Bank -= p.fromBank
	if p.bought > 0 {
		l.BuyIns++
		l.BoughtChips += p.bought
	}
}

// net is the play result: play bank plus the play stack minus the play
// chips that the room gave.
func (l *playLedger) net(stack int64) int64 { return l.Bank + stack - l.BoughtChips }

// add adds the counts of o to l.
func (l *playLedger) add(o playLedger) {
	l.Bank += o.Bank
	l.BuyIns += o.BuyIns
	l.BoughtChips += o.BoughtChips
}

// book returns the ledger of key for the live mode: the play ledger in a
// friendly game, else the account. It makes the account when it is
// missing, in both modes, so that the leaderboard has a row for key.
func (r *Room) book(key, name string) chipBook {
	a := r.account(key, name)
	if !r.friendly {
		return a
	}
	return r.playOf(key)
}

// playOf returns the play ledger of key and makes it when it is missing.
func (r *Room) playOf(key string) *playLedger {
	l := r.play[key]
	if l == nil {
		l = &playLedger{}
		r.play[key] = l
	}
	return l
}

// settings returns the live table settings.
func (r *Room) settings() TableSettings {
	ts := settingsOf(r.cfg)
	ts.Friendly = r.friendly
	return ts
}

// stakes returns ts without the mode: the blinds and the buy-in only.
func stakes(ts TableSettings) TableSettings {
	ts.Friendly = false
	return ts
}

// setFriendly changes the mode of the table. resitAll ran before, so no
// player sits, and the stacks went to the ledger of the old mode. The end
// of a friendly game deletes every play ledger.
func (r *Room) setFriendly(on bool) {
	r.friendly = on
	clear(r.play)
}

// movePlay gives the play ledger of the key from to the key to (LinkPIN).
// The counts add up, so the play chips of the player stay theirs and the
// play nets still sum to zero.
func (r *Room) movePlay(from, to string) {
	l := r.play[from]
	if l == nil {
		return
	}
	delete(r.play, from)
	r.playOf(to).add(*l)
}

// buyInText is the buy-in of ts for a log line: "2,000 chips (₹400)". A
// friendly game has play chips, so the text has no money then: "2,000
// chips".
func buyInText(ts TableSettings, cpu int64, currency string) string {
	s := chipText(ts.BuyIn) + " chips"
	if !ts.Friendly {
		s += " (" + moneyText(chipsToMoney(ts.BuyIn, cpu), currency) + ")"
	}
	return s
}

// friendlyLine is the log line of a change that starts or ends a friendly
// game. It names the stakes too when they changed. stood is true when the
// change stood up at least one player.
//
//	dhruv started a friendly game: play chips, nothing counts. Everyone sits again.
//	dhruv ended the friendly game. Real money counts again. Everyone sits again.
func friendlyLine(name string, old, ts TableSettings, stood bool, cpu int64, currency string) string {
	at := ""
	if stakes(ts) != stakes(old) {
		at = fmt.Sprintf(" at %s/%s, buy-in %s", chipText(ts.SmallBlind), chipText(ts.BigBlind), buyInText(ts, cpu, currency))
	}
	var s string
	if ts.Friendly {
		s = name + " started a friendly game" + at + ": play chips, nothing counts."
	} else {
		s = name + " ended the friendly game. Real money counts again" + at + "."
	}
	if stood {
		s += " Everyone sits again."
	}
	return s
}
