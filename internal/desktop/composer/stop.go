package composer

// SyncStopTarget keeps a press on the same turn across stream updates. A
// handoff to a new run invalidates the press even if both runs show Stop.
func (s *State) SyncStopTarget(turn string, stopping bool) {
	if s.stopTurn == turn && s.stopConfirmed == stopping {
		return
	}
	s.stopTurn, s.stopConfirmed, s.stopRequested = turn, stopping, false
	s.Refresh(stopPart)
}

// Stopping includes the interval between dispatch and the run update.
func (s *State) Stopping(turn string) bool {
	return s.stopTurn == turn && (s.stopRequested || s.stopConfirmed)
}

// SetStopRequested affects only the button. A late failure cannot undo
// either another run's request or a stop confirmed by the session feed.
func (s *State) SetStopRequested(turn string, requested bool) {
	if s.stopTurn != turn || s.stopConfirmed || s.stopRequested == requested {
		return
	}
	s.stopRequested = requested
	s.Refresh(stopPart)
}
