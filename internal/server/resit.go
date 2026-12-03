package server

import (
	"fmt"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch 17: a change of the stakes stands up every seated player, and the
// room holds the seat of each connected player until that player sits
// again or gives the seat up. See Session.SetTableSettings and Me.Resit.

// heldSeat is a seat that the room keeps for one player after a change of
// the stakes. It is in memory only.
type heldSeat struct {
	seat     int           // the seat that the player had
	by       string        // the name of the admin who changed the stakes
	settings TableSettings // the new stakes
	// endedFriendly is true when a change after the stand-up ended a
	// friendly game (batch 18, ResitNotice.EndedFriendly).
	endedFriendly bool
}

// resitAll stands up every seated player after a change of the stakes to
// ts by the admin by. It runs only between hands, so no chips are in a
// pot: each stack goes back to the bank of its player. The room holds the
// seat of each player who has a session. A hold from an earlier change
// stays, with the new stakes. It returns the number of players that stood
// up. The room writes its own log line, so the stand-up lines of the
// engine do not go to the log. old are the settings before the change.
// The caller changes the mode after resitAll, so each stack goes to the
// ledger of the old mode (see Room.book).
func (r *Room) resitAll(by string, old, ts TableSettings) int {
	ended := old.Friendly && !ts.Friendly
	for key, h := range r.held {
		h.by, h.settings = by, ts
		// The note stays until the player sits, also after a next change
		// in the real game. A new friendly game ends it.
		h.endedFriendly = !ts.Friendly && (h.endedFriendly || ended)
		r.held[key] = h
	}
	r.drainEvents()
	n := 0
	for _, sv := range r.table.View("").Seats {
		if sv.Empty {
			continue
		}
		if err := r.standUp(sv.PlayerID, sv.Name); err != nil {
			continue
		}
		n++
		if r.sessions[sv.PlayerID] != nil {
			r.held[sv.PlayerID] = heldSeat{seat: sv.Index, by: by, settings: ts, endedFriendly: ended}
		}
	}
	r.table.DrainEvents()
	return n
}

// resitLine is the log line of a change of the stakes that stood up the
// seated players: "dhruv changed the stakes to 10/20, buy-in 2,000 chips
// (₹400). Everyone sits again."
// In a friendly game the buy-in has no money (see buyInText).
func resitLine(name string, ts TableSettings, cpu int64, currency string) string {
	return fmt.Sprintf("%s changed the stakes to %s/%s, buy-in %s. Everyone sits again.",
		name, chipText(ts.SmallBlind), chipText(ts.BigBlind), buyInText(ts, cpu, currency))
}

// heldBy reports whether the room holds seat for a player other than key.
func (r *Room) heldBy(seat int, key string) bool {
	for k, h := range r.held {
		if h.seat == seat && k != key {
			return true
		}
	}
	return false
}

// seatEmpty reports whether seat exists and nobody sits in it.
func (r *Room) seatEmpty(seat int) bool {
	seats := r.table.View("").Seats
	return seat >= 0 && seat < len(seats) && seats[seat].Empty
}

// pickSeat returns the seat for a sit of key. A seat of -1 picks the held
// seat of key when it is empty, else the first free seat that the room
// does not hold. A seat that the room holds for another player is taken.
func (r *Room) pickSeat(key string, seat int) (int, error) {
	if seat >= 0 {
		if r.heldBy(seat, key) {
			return 0, engine.ErrSeatTaken
		}
		return seat, nil
	}
	if h, ok := r.held[key]; ok && r.seatEmpty(h.seat) {
		return h.seat, nil
	}
	if seat = r.freeSeat(); seat < 0 {
		return 0, ErrTableFull
	}
	return seat, nil
}

// resitNotice returns Me.Resit for key: nil when the room holds no seat
// for key.
func (r *Room) resitNotice(key string) *ResitNotice {
	h, ok := r.held[key]
	if !ok {
		return nil
	}
	return &ResitNotice{By: h.by, Settings: h.settings, Seat: h.seat, EndedFriendly: h.endedFriendly}
}

func (s *Session) releaseSeat() error {
	return s.call(func(r *Room) error {
		if _, ok := r.held[s.key]; !ok {
			return nil
		}
		delete(r.held, s.key)
		r.settle()
		return nil
	})
}
