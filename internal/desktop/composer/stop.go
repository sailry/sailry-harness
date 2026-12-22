package composer

// SyncStopTarget keeps a press on the same turn across stream updates. A
// handoff to a new run invalidates the press even if both runs show Stop.
func (s *State) SyncStopTarget(turn string, stopping bool) {
	s.syncStopTarget(turn, stopping, false)
}

// SyncStopPreview keeps Stop visible but disabled until the first live
// snapshot confirms the running reply, even if its turn ID is unchanged.
func (s *State) SyncStopPreview() {
	s.syncStopTarget("", false, true)
}

func (s *State) syncStopTarget(turn string, stopping, preview bool) {
	if s.stopTurn == turn && s.stopConfirmed == stopping && s.stopPreview == preview {
		return
	}
	s.stopTurn, s.stopConfirmed, s.stopPreview, s.stopRequested = turn, stopping, preview, false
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
