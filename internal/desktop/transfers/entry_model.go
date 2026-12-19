package transfers

type EntryTransferStatus int

const (
	EntryReady EntryTransferStatus = iota
	EntryRunning
	EntryDone
	EntryFailed
	EntryUncertain
	EntryCancelled
	EntryExists
)

// EntryTransfer is a captured copy or move, separate from byte-stream downloads.
type EntryTransfer struct {
	Open                                 bool
	Move                                 bool
	Upload                               bool
	Phase                                string
	Copied, Size                         uint64
	Cancelable                           bool
	SourceLabel, SourcePath, Destination string
	Remaining                            []string
	Status                               EntryTransferStatus
	Canceling                            bool
}

type EntryTransferActions struct {
	Start   func(string)
	Check   func()
	Cancel  func()
	Close   func()
	Replace func()
}

func (d *EntryTransfer) Actionable() bool {
	return d.Status == EntryReady || d.Status == EntryFailed || d.Status == EntryCancelled || d.Status == EntryUncertain || d.Status == EntryExists
}

func (d *EntryTransfer) titleKey() string {
	if d.Upload {
		return "files_upload"
	}
	if d.Move {
		return "files_move"
	}
	return "files_paste"
}

func (d *EntryTransfer) progress() (string, float64) {
	if !d.Upload {
		return "files_paste_copying", -1
	}
	if d.Status == EntryDone {
		return d.Phase, 1
	}
	if d.Phase != "files_upload_sending" {
		return d.Phase, -1
	}
	if d.Size == 0 {
		return d.Phase, 1
	}
	return d.Phase, float64(d.Copied) / float64(d.Size)
}

func (d *EntryTransfer) closeKey() (string, bool) {
	if d.Status == EntryReady || d.Status == EntryRunning && d.Cancelable {
		return "settings_cancel", true
	}
	if d.Status == EntryRunning && len(d.Remaining) > 0 {
		return "files_cancel_remaining", true
	}
	return "files_download_close", false
}

func (d *EntryTransfer) actionKey() string {
	switch d.Status {
	case EntryUncertain:
		return "files_check_result"
	case EntryExists:
		return "files_upload_replace"
	case EntryFailed, EntryCancelled:
		return "files_upload_retry"
	}
	return d.titleKey()
}

func (d *EntryTransfer) activate(actions EntryTransferActions) {
	switch d.Status {
	case EntryUncertain:
		if actions.Check != nil {
			actions.Check()
		}
	case EntryExists:
		if actions.Replace != nil {
			actions.Replace()
		}
	case EntryReady, EntryFailed, EntryCancelled:
		if actions.Start != nil {
			actions.Start(d.Destination)
		}
	}
}
