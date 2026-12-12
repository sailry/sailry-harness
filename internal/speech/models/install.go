package models

import (
	"context"
	"errors"

	"github.com/sailry/sailry-harness/internal/localmodels/assets"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech"
)

// Start downloads a model's missing files, verifies each against its pinned
// size and SHA-256 and validates the result. Complete files are kept and
// partial ones resume. A mirror replaces the Hugging Face origin of a
// registered model. Starting a model that is already downloading does
// nothing; one in use is ErrBusy and an unregistered one ErrMissing.
func (m *Manager) Start(id *protocol.ModelID, mirror *string) error {
	_, err := m.start(id, mirror)
	return err
}

func (m *Manager) start(id *protocol.ModelID, mirror *string) (*job, error) {
	key := name(id)
	m.mu.Lock()
	if m.active[key] > 0 {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	if current := m.jobs[key]; current != nil && current.state.Status == Downloading {
		m.mu.Unlock()
		return current, nil
	}
	var definition *protocol.ModelsDefinition
	if id != nil {
		for _, record := range m.records {
			if record.ID == *id {
				definition = &record.Definition
			}
		}
		if definition == nil {
			m.mu.Unlock()
			return nil, ErrMissing
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	download := &job{cancel: cancel, state: State{Status: Downloading}, done: make(chan struct{})}
	m.jobs[key] = download
	m.workers.Add(1)
	m.mu.Unlock()
	m.changed()
	go func() {
		defer m.workers.Done()
		defer close(download.done)
		defer cancel()
		m.finish(id, m.install(ctx, id, definition, mirror), ctx)
	}()
	return download, nil
}

// PrepareCapture verifies the selected model off the UI thread. It shares
// the settings install job, so cancelling a wait never cancels a shared transfer.
func (m *Manager) PrepareCapture(ctx context.Context, id *protocol.ModelID) (*Capture, error) {
	lease, err := m.Capture(id)
	if err == nil {
		if lease.Ready() {
			return lease, nil
		}
		lease.Release()
	} else if !errors.Is(err, ErrMissing) {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	download, err := m.start(id, nil)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-download.done:
	}
	if download.state.Err != nil {
		return nil, download.state.Err
	}
	if download.state.Status != Installed {
		return nil, assets.ErrCancelled
	}
	return m.Capture(id)
}

// install acquires and validates the model's files.
func (m *Manager) install(ctx context.Context, id *protocol.ModelID, definition *protocol.ModelsDefinition, mirror *string) error {
	path := m.path(id)
	report := func(progress assets.Progress) { m.progress(id, progress) }
	var primary []assets.Download
	var err error
	if definition != nil {
		primary, err = assets.Downloads(definition.Assets, mirror)
	} else {
		primary, err = recommendedDownloads(protocol.ModelsHubHuggingFace, mirror)
	}
	if err != nil {
		return speech.ErrInvalidModel
	}
	if definition == nil && (mirror == nil || *mirror == "") {
		alternate, err := recommendedDownloads(protocol.ModelsHubModelScope, nil)
		if err != nil {
			return err
		}
		if err := assets.PrepareMirrored(ctx, m.client, path, primary, alternate, report); err != nil {
			return err
		}
	} else if err := assets.Prepare(ctx, m.client, path, primary, report); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return assets.ErrCancelled
	}
	m.progress(id, assets.Progress{Phase: assets.Validating})
	if m.options.Validate != nil {
		if err := m.options.Validate(paths(path, definition != nil)); err != nil {
			return err
		}
	}
	// The receipt of this verification lets a dictation start without
	// hashing the model again.
	if list, marker := pinned(definition); !ready(path, list, marker) {
		return assets.ErrInvalidAsset
	}
	return nil
}

func (m *Manager) progress(id *protocol.ModelID, progress assets.Progress) {
	m.mu.Lock()
	if job := m.jobs[name(id)]; job != nil {
		job.state = State{Status: Downloading, Progress: progress}
	}
	m.mu.Unlock()
	m.changed()
}

// finish records a download's outcome: a registered model is marked
// installed in the index, a cancelled one is missing again and a failure
// keeps its reason.
func (m *Manager) finish(id *protocol.ModelID, result error, ctx context.Context) {
	if id != nil && result == nil && ctx.Err() == nil {
		m.progress(id, assets.Progress{Phase: assets.Installing})
	}
	m.mu.Lock()
	if ctx.Err() != nil {
		result = assets.ErrCancelled
	}
	if id != nil && result == nil {
		for index := range m.records {
			if record := &m.records[index]; record.ID == *id {
				previous := record.Installed
				record.Installed = true
				if err := m.save(); err != nil {
					record.Installed = previous
					result = err
				}
			}
		}
	}
	if job := m.jobs[name(id)]; job != nil {
		switch {
		case result == nil:
			job.state = State{Status: Installed}
		case errors.Is(result, assets.ErrCancelled):
			job.state = State{Status: Missing}
		default:
			job.state = State{Status: Failed, Err: result}
		}
		job.cancelled = false
	}
	m.mu.Unlock()
	m.changed()
}
