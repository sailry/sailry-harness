package conversation

// FollowOutgoing lets the next layout choose its last row. ScrollToEnd
// would pin the previous last index before the staged row reaches ui.List.
// Do not create a list for a closed slot or redirect a dock to the main pane.
func (s *State) FollowOutgoing(slot, id string) {
	if slot == "" {
		slot = id
	}
	if slot == id {
		delete(s.anchors, id)
	}
	l := s.lists[slot]
	if l == nil || l.mount == nil || l.mount.id != id {
		return
	}
	l.cancelLatest()
	l.restoreInset = 0
	l.layout.pending = false
	if list := l.layout.list; list != nil && list.Valid() {
		list.FollowEnd()
	}
}
