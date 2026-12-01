package engine

import "fmt"

// setBlinds changes the blinds between hands. startHand and postBlinds
// read t.cfg, so the next hand uses the new values.
func (t *Table) setBlinds(sb, bb int64) error {
	switch {
	case t.running() != nil:
		return ErrHandRunning
	case sb <= 0:
		return fmt.Errorf("%w: small blind must be more than zero", ErrBadConfig)
	case bb < sb:
		return fmt.Errorf("%w: big blind must be at least the small blind", ErrBadConfig)
	}
	t.cfg.SmallBlind, t.cfg.BigBlind = sb, bb
	return nil
}
