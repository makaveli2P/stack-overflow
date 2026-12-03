package server

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/log"
)

// Batch 17: the host changes the table settings (the blinds and the buy-in)
// between hands. See Session.SetTableSettings.

// settingsOf returns the table settings of cfg.
func settingsOf(cfg Config) TableSettings {
	return TableSettings{SmallBlind: cfg.SmallBlind, BigBlind: cfg.BigBlind, BuyIn: cfg.StartingStack}
}

// withSettings returns cfg with the table settings ts.
func withSettings(cfg Config, ts TableSettings) Config {
	cfg.SmallBlind, cfg.BigBlind, cfg.StartingStack = ts.SmallBlind, ts.BigBlind, ts.BuyIn
	return cfg
}

func checkTableSettings(ts TableSettings, chipsPerUnit int64) error {
	cpu := max(chipsPerUnit, 1)
	switch {
	case ts.SmallBlind < 1:
		return ErrSmallBlind
	case ts.BigBlind < ts.SmallBlind:
		return ErrBigBlind
	case ts.BigBlind > MaxBuyIn/MinBuyInBigBlinds:
		return ErrBlindsHigh
	case ts.BuyIn > MaxBuyIn:
		return ErrBuyInHigh
	case ts.BuyIn < 0 || ts.BuyIn/MinBuyInBigBlinds < ts.BigBlind:
		// BuyIn/10 < BigBlind is BuyIn < 10*BigBlind without an overflow.
		return fmt.Errorf("%w: use %s chips or more", ErrBuyInLow, chipText(MinBuyInBigBlinds*ts.BigBlind))
	case ts.BuyIn%cpu != 0:
		return fmt.Errorf("%w: use a multiple of %s chips", ErrBuyInUnit, chipText(cpu))
	}
	return nil
}

func (s *Session) setTableSettings(ts TableSettings) error {
	return s.call(func(r *Room) error {
		if !r.isAdmin(s) {
			return ErrNotAdmin
		}
		if r.table.InHand() {
			return ErrHandLive
		}
		old := r.settings()
		if ts == old {
			return nil
		}
		// A change of only the mode keeps the live stakes, so the room
		// does not check them again.
		if stakes(ts) != stakes(old) {
			if err := checkTableSettings(ts, unitRate(ts, old, r.cfg.ChipsPerUnit)); err != nil {
				return err
			}
			if err := r.table.SetBlinds(ts.SmallBlind, ts.BigBlind); err != nil {
				return err
			}
		}
		// The new settings are in memory only: the next start uses
		// the flags again.
		r.cfg = withSettings(r.cfg, ts)
		// Every seated player sits again at the new stakes. No hand is
		// live, so each stack goes back to the bank of the old mode: a
		// real stack to the real bank, a play stack to the play bank.
		// Only then does the mode change.
		stood := r.resitAll(s.name, old, ts)
		if ts.Friendly != old.Friendly {
			r.setFriendly(ts.Friendly)
		}
		switch {
		case ts.Friendly != old.Friendly:
			r.log.add(friendlyLine(s.name, old, ts, stood > 0, r.cfg.ChipsPerUnit, r.cfg.Currency))
		case stood > 0:
			r.log.add(resitLine(s.name, ts, r.cfg.ChipsPerUnit, r.cfg.Currency))
		default:
			r.log.add(settingsLine(s.name, old, ts, r.cfg.ChipsPerUnit, r.cfg.Currency))
		}
		hostLog(log.InfoLevel, "table settings changed", "by", s.name,
			"sb", ts.SmallBlind, "bb", ts.BigBlind, "buy_in", ts.BuyIn, "friendly", ts.Friendly, "stood_up", stood)
		r.save()
		r.settle()
		return nil
	})
}

// unitRate is the money rate for the check of ts against the live settings
// old. The ErrBuyInUnit rule applies only to a new buy-in: it returns 1
// when the buy-in does not change. The open period can keep a money rate
// that the live buy-in is not a multiple of (the state file kept an old
// rate, or a settle took the rate of the flags). The admin must then still
// be able to change only the blinds.
func unitRate(ts, old TableSettings, cpu int64) int64 {
	if ts.BuyIn == old.BuyIn {
		return 1
	}
	return cpu
}

// settingsLine is the log line of a change from old to ts. It names only
// what changed: "dhruv set the buy-in to 2,000 chips (₹400) and the blinds
// to 10/20". In a friendly game the buy-in has no money (see buyInText).
func settingsLine(name string, old, ts TableSettings, cpu int64, currency string) string {
	var parts []string
	if ts.BuyIn != old.BuyIn {
		parts = append(parts, "the buy-in to "+buyInText(ts, cpu, currency))
	}
	if ts.SmallBlind != old.SmallBlind || ts.BigBlind != old.BigBlind {
		parts = append(parts, fmt.Sprintf("the blinds to %s/%s", chipText(ts.SmallBlind), chipText(ts.BigBlind)))
	}
	return name + " set " + strings.Join(parts, " and ")
}

// chipText writes n with commas in groups of three: 12,345.
func chipText(n int64) string {
	if n < 0 {
		return "-" + chipText(-n)
	}
	return digitGroups(strconv.FormatInt(n, 10), false)
}

// moneyText writes m with the currency symbol, as the TUI does: "₹400",
// "₹1,23,456.50". The rupee uses Indian grouping.
func moneyText(m Money, currency string) string {
	if m < 0 {
		return "-" + moneyText(-m, currency)
	}
	s := currency + digitGroups(strconv.FormatInt(int64(m)/100, 10), currency == "₹")
	if cents := int64(m) % 100; cents != 0 {
		s += fmt.Sprintf(".%02d", cents)
	}
	return s
}

// digitGroups puts commas into a string of digits: groups of three, or the
// Indian groups (the last three, then twos) when indian is true.
func digitGroups(d string, indian bool) string {
	if len(d) <= 3 {
		return d
	}
	head, tail := d[:len(d)-3], d[len(d)-3:]
	size := 3
	if indian {
		size = 2
	}
	var parts []string
	for len(head) > size {
		parts = append([]string{head[len(head)-size:]}, parts...)
		head = head[:len(head)-size]
	}
	return strings.Join(append(append([]string{head}, parts...), tail), ",")
}
