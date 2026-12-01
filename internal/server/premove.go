package server

import (
	"time"

	"github.com/makaveli2p/stack-overflow/internal/engine"
)

// Batch 16: a player in the hand can choose an action before the turn
// comes (Session.SetPreMove). The room keeps the choice by key in
// preMoves, for the street on which the player chose it. step plays it at
// the start of the player's turn, at the same point where it plays the
// timeout action for a disconnected player. Only the owner's snapshots
// show the choice (Me.PreMove).
//
// With Config.PreMoveDelay > 0, the turn starts as a normal turn and the
// room plays the pre-move after the delay (preMoveAt, see
// schedulePreMove and playDuePreMove). An instant action shows the other
// players that a pre-move existed; the delay hides it.

// preMove is one stored pre-move. hand and street are the hand number and
// the street at the time of the choice: the choice is for that street only.
type preMove struct {
	kind   PreMove
	hand   int
	street engine.Street
}

// setPreMove is Session.SetPreMove.
func (s *Session) setPreMove(k PreMove) error {
	return s.call(func(r *Room) error {
		if err := r.storePreMove(s.key, k); err != nil {
			return err
		}
		r.settle()
		return nil
	})
}

// storePreMove stores, changes or cancels the pre-move of key. A cancel
// (PreMoveNone) always succeeds. A new choice needs a player who can
// still act later in this street (canPreMove); else ErrCannotPreMove.
func (r *Room) storePreMove(key string, k PreMove) error {
	if k == PreMoveNone {
		r.dropPreMove(key) // A cancel during the delay also stops the timer.
		return nil
	}
	if k != PreMoveCheckFold && k != PreMoveCallAny {
		return ErrCannotPreMove
	}
	v := r.table.View(key)
	if !r.canPreMove(key, v) {
		return ErrCannotPreMove
	}
	r.preMoves[key] = preMove{kind: k, hand: v.HandNumber, street: v.Street}
	return nil
}

// canPreMove reports whether key may hold a pre-move in the table view v
// (the view of key): a live hand with no run-out, key is dealt in, has not
// folded, is not all-in, and it is not the turn of key now.
func (r *Room) canPreMove(key string, v engine.View) bool {
	if !v.InHand || v.Runout || r.table.RunoutPending() {
		return false
	}
	if v.MySeat < 0 || v.MySeat >= len(v.Seats) {
		return false
	}
	sv := v.Seats[v.MySeat]
	if sv.Empty || sv.PlayerID != key || !sv.InHand || sv.Folded || sv.AllIn || !sv.HasCards {
		return false
	}
	if id, ok := r.table.ToAct(); ok && id == key {
		return false
	}
	return true
}

// prunePreMoves deletes every pre-move that is no longer valid: the hand
// ended, a run-out waits, a new street came, or the player has no
// decision to make any more (folded, all-in, left the seat). step calls
// it before it reads the player to act, so a pre-move never lives past
// its street or hand.
func (r *Room) prunePreMoves() {
	defer r.syncPreMoveTimer()
	if len(r.preMoves) == 0 {
		return
	}
	if !r.table.InHand() || r.table.RunoutPending() {
		clear(r.preMoves)
		return
	}
	v := r.table.View("")
	for key, pm := range r.preMoves {
		if pm.hand != v.HandNumber || pm.street != v.Street || !liveWithChips(v, key) {
			delete(r.preMoves, key)
		}
	}
}

// liveWithChips reports whether key sits in v, is in the hand, has not
// folded and is not all-in.
func liveWithChips(v engine.View, key string) bool {
	for _, sv := range v.Seats {
		if !sv.Empty && sv.PlayerID == key {
			return sv.InHand && !sv.Folded && !sv.AllIn
		}
	}
	return false
}

// firePreMove plays the stored pre-move of id, the player to act, and
// deletes it first. So a pre-move fires once at most, also when the
// engine refuses it. It returns true when the engine took the action;
// false when id has no pre-move or the engine refused it. Then the turn
// of id starts as normal.
func (r *Room) firePreMove(id string) bool {
	pm, ok := r.preMoves[id]
	if !ok {
		return false
	}
	r.dropPreMove(id)
	l, ok := r.table.LegalFor(id)
	if !ok {
		return false
	}
	a := engine.Action{Type: engine.Fold}
	switch {
	case l.Check:
		a.Type = engine.Check
	case pm.kind == PreMoveCallAny && l.Call:
		a.Type = engine.Call
	}
	if err := r.table.Act(id, a); err != nil {
		return false
	}
	r.newTurn() // The next player gets a fresh clock and a fresh turn cue.
	return true
}

// dropPreMove forgets the pre-move of key (the player acted, cancelled,
// left the seat, went away or switched account). It also stops the delay
// timer when the timer is for key.
func (r *Room) dropPreMove(key string) {
	delete(r.preMoves, key)
	if key == r.preMoveFor {
		r.stopPreMoveTimer()
	}
}

// clearPreMoves forgets all pre-moves and stops the delay timer (the hand
// ended, a new hand started, or an admin marked the period settled).
func (r *Room) clearPreMoves() {
	clear(r.preMoves)
	r.stopPreMoveTimer()
}

// stopPreMoveTimer stops the delay timer of a pre-move.
func (r *Room) stopPreMoveTimer() {
	r.preMoveAt, r.preMoveFor, r.preMoveSeq = time.Time{}, "", 0
}

// syncPreMoveTimer stops the delay timer when the pre-move of its player
// is gone.
func (r *Room) syncPreMoveTimer() {
	if r.preMoveAt.IsZero() {
		return
	}
	if _, ok := r.preMoves[r.preMoveFor]; !ok {
		r.stopPreMoveTimer()
	}
}

// preMoveWaits reports whether the room waits to play the pre-move of key
// in the current turn of key.
func (r *Room) preMoveWaits(key string) bool {
	return !r.preMoveAt.IsZero() && r.preMoveFor == key
}

// schedulePreMove starts or keeps the delay timer for id, the player to
// act (ok is true), when id holds a pre-move. step calls it after setTurn,
// so the timer belongs to this turn of id (turnSeq). In all other cases it
// stops the timer: nobody must act, another player must act, id holds no
// pre-move, or the delay is 0 (then step plays the pre-move at once).
func (r *Room) schedulePreMove(id string, ok bool) {
	if _, held := r.preMoves[id]; !ok || !held || r.cfg.PreMoveDelay <= 0 {
		r.stopPreMoveTimer()
		return
	}
	if r.preMoveWaits(id) && r.preMoveSeq == r.turnSeq {
		return
	}
	r.preMoveAt = r.now().Add(r.cfg.PreMoveDelay)
	r.preMoveFor, r.preMoveSeq = id, r.turnSeq
}

// playDuePreMove plays the pre-move whose delay ended. tick calls it. The
// pre-move plays only for the same player in the same turn that started
// the delay; else nothing happens. The settle that follows gives the next
// player the turn, or gives the same player a normal turn when the engine
// refused the action.
func (r *Room) playDuePreMove() {
	id, seq := r.preMoveFor, r.preMoveSeq
	r.stopPreMoveTimer()
	cur, ok := r.table.ToAct()
	if !ok || cur != id || r.turnFor != id || r.turnSeq != seq || r.away[id] {
		return
	}
	r.drainEvents() // Keep the log in order: earlier events, then the action line.
	r.firePreMove(id)
}
