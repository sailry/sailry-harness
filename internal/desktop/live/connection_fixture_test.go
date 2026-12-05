package live

import (
	"context"
	"encoding/hex"
	"io"
	"sync"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

// connectionFixtureTransport is a deterministic Node for saved connections:
// it publishes one snapshot and answers database browsing and SSH fixtures.
type connectionFixtureTransport struct {
	mu          sync.Mutex
	snapshot    protocol.Snapshot
	requests    []protocol.Request
	catalogs    map[string]protocol.DatabaseCatalog
	failure     protocol.ErrorCode
	gate        chan struct{}
	conflict    bool
	uncertain   bool
	interrupted bool
	specs       map[protocol.StreamID]protocol.SshUploadSpec
	uploaded    map[protocol.StreamID][]byte
	outcomes    map[protocol.RequestID]protocol.Output
	remote      map[string][]byte
	listings    map[string][]protocol.FileEntry
	downloads   map[protocol.StreamID][]byte
	admitted    chan struct{}
}

func newConnectionFixtureTransport(snapshot protocol.Snapshot) *connectionFixtureTransport {
	return &connectionFixtureTransport{
		snapshot: snapshot, catalogs: map[string]protocol.DatabaseCatalog{}, specs: map[protocol.StreamID]protocol.SshUploadSpec{},
		uploaded: map[protocol.StreamID][]byte{}, outcomes: map[protocol.RequestID]protocol.Output{}, remote: map[string][]byte{},
		listings: map[string][]protocol.FileEntry{}, downloads: map[protocol.StreamID][]byte{}, admitted: make(chan struct{}, 1),
	}
}

func (f *connectionFixtureTransport) Target() protocol.NodeID { return f.snapshot.Node }
func (f *connectionFixtureTransport) WatchConnection(ctx context.Context, changed func(link.ConnectionInfo)) error {
	return link.NewLocal(f.Target(), f.Target(), nil).WatchConnection(ctx, changed)
}
func (f *connectionFixtureTransport) Subscribe(context.Context, protocol.Topic) (link.Subscription, error) {
	subscription := &conversationTestSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})}
	subscription.updates <- protocol.Update{Kind: "snapshot", Data: f.snapshot}
	return subscription, nil
}
func (f *connectionFixtureTransport) Open(_ context.Context, id protocol.StreamID) (link.Stream, error) {
	controller, server := link.StreamPair()
	f.mu.Lock()
	body, download := f.downloads[id]
	f.mu.Unlock()
	go func() {
		defer server.Close()
		if download {
			_, _ = io.Copy(io.Discard, server)
			_, _ = server.Write(body)
			_ = server.CloseWrite()
			return
		}
		received, err := io.ReadAll(server)
		if err == nil {
			f.mu.Lock()
			f.uploaded[id] = received
			f.mu.Unlock()
			if _, err = server.Write([]byte{protocol.FILE_UPLOAD_READY}); err == nil {
				_ = server.CloseWrite()
			}
		}
	}()
	return controller, nil
}
func (f *connectionFixtureTransport) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	select {
	case f.admitted <- struct{}{}:
	default:
	}
	response := link.Response{}
	sshOutcome := func(kind string, data any) protocol.Output {
		return protocol.Output{Kind: "ssh_outcome", Data: protocol.SshOutcome{Kind: kind, Data: data}}
	}
	switch request.Command.Kind {
	case "browse_database":
		input, _ := detail[protocol.CommandBrowseDatabasePayload](request.Command.Data)
		key := input.Profile.String()
		if input.Database != nil {
			key += "/" + *input.Database
		}
		catalog, exists := f.catalogs[key]
		if f.failure != "" || !exists {
			response.Fault = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "database is unavailable"}
		} else {
			response.Output = protocol.Output{Kind: "database_outcome", Data: protocol.DatabaseOutcome{Kind: "catalog", Data: catalog}}
		}
	case "stage_ssh_upload":
		spec, _ := detail[protocol.SshUploadSpec](request.Command.Data)
		if f.conflict && !spec.Overwrite {
			response.Fault = &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "destination exists"}
		} else {
			stream := protocol.NewStreamID()
			f.specs[stream] = spec
			response.Output = protocol.Output{Kind: "ssh_upload", Data: protocol.SshUpload{Stream: stream, Spec: spec}}
		}
	case "finish_ssh_upload":
		input, _ := detail[protocol.CommandFinishSshUploadPayload](request.Command.Data)
		response.Output = sshOutcome("transferred", protocol.SshOutcomeTransferredPayload{Bytes: f.specs[input.Stream].Size})
		f.outcomes[request.ID] = response.Output
		if f.uncertain {
			response.Fault = &protocol.Fault{Code: protocol.ErrorCodeOutcomeUnknown, Message: "publication observation lost"}
		}
	case "modify_ssh_file":
		response.Output = sshOutcome("files_changed", nil)
		f.outcomes[request.ID] = response.Output
	case "browse_ssh_directory":
		input, _ := detail[protocol.CommandBrowseSshDirectoryPayload](request.Command.Data)
		response.Output = sshOutcome("directory", protocol.SshDirectory{Path: input.Path, Entries: f.listings[input.Path]})
	case "download_ssh_file":
		input, _ := detail[protocol.CommandDownloadSshFilePayload](request.Command.Data)
		body, exists := f.remote[input.Path]
		if !exists {
			response.Fault = &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "remote file is missing"}
			break
		}
		stream := protocol.NewStreamID()
		f.downloads[stream] = body
		digest := blake3.Sum256(body)
		response.Output = sshOutcome("download", protocol.SshDownload{Stream: stream, Path: input.Path, Size: uint64(len(body)), Revision: hex.EncodeToString(digest[:])})
	case "inspect_request":
		input, _ := detail[protocol.CommandInspectRequestPayload](request.Command.Data)
		outcome := protocol.RequestOutcome{Kind: "not_admitted"}
		if output, exists := f.outcomes[input.ID]; exists {
			outcome = protocol.RequestOutcome{Kind: "completed", Data: protocol.Result[protocol.Output, protocol.Fault]{Ok: &output}}
			if f.interrupted {
				outcome = protocol.RequestOutcome{Kind: "unknown"}
			}
		}
		response.Output = protocol.Output{Kind: "request_outcome", Data: protocol.OutputRequestOutcomePayload{ID: input.ID, Outcome: outcome}}
	case "cancel_file_transfer":
		response.Output = protocol.Output{Kind: "file_transfer_cancelled"}
	default:
		response.Fault = &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "unexpected fixture command"}
	}
	completion := make(chan link.Response, 1)
	if gate := f.gate; gate != nil && request.Command.Kind == "browse_database" {
		go func() {
			select {
			case <-gate:
				completion <- response
			case <-ctx.Done():
			}
		}()
	} else {
		completion <- response
	}
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID, Durable: request.Command.Durable()}, Completion: completion}, nil
}

// await blocks until the Node admitted the given number of commands of one kind.
func (f *connectionFixtureTransport) await(ctx context.Context, kind string, total int) bool {
	for f.count(kind) < total {
		select {
		case <-f.admitted:
		case <-ctx.Done():
			return false
		}
	}
	return f.count(kind) == total
}

func (f *connectionFixtureTransport) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, request := range f.requests {
		if request.Command.Kind == kind {
			total++
		}
	}
	return total
}
