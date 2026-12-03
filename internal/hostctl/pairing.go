package hostctl

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pairRequest struct {
	Version uint8  `json:"version"`
	Command string `json:"command"`
	Origin  string `json:"origin"`
	Code    string `json:"code"`
}

func servePair(ctx context.Context, line []byte, writer io.Writer, endpoint *link.Link, claim *link.PairingClaim) error {
	var request pairRequest
	if len(line) > 8192 || protocol.DecodeObject(line, &request, []string{"version", "command", "origin", "code"}, true) != nil || request.Version != 1 || request.Command != "pair" {
		return errors.New("unsupported executor pairing request")
	}
	peer, err := endpoint.PairPINForRole(ctx, request.Origin, request.Code, claim, link.PairingExecutor)
	var result protocol.Result[protocol.NodeID, protocol.Fault]
	if err != nil {
		result.Err = asFault(err)
	} else {
		result.Ok = &peer.ID
	}
	return writeLine(writer, result, 8192)
}

func Bootstrap(ctx context.Context, profile string, endpoint *link.Link) error {
	peers, err := endpoint.Peers(ctx)
	if err != nil || len(peers) > 0 {
		return err
	}
	scoped, cancel := context.WithTimeout(ctx, 600*time.Second)
	defer cancel()
	path := filepath.Join(profile, "bootstrap.ticket")
	for scoped.Err() == nil {
		invitation, err := endpoint.Invite(scoped)
		if err != nil {
			return err
		}
		identity, err := publishTicket(path, invitation.Ticket())
		if err != nil {
			_ = invitation.Close()
			return err
		}
		err = invitation.Paired(scoped)
		_ = invitation.Close()
		removeOwned(path, identity)
		if err == nil || scoped.Err() != nil {
			return nil
		}
	}
	return nil
}

func publishTicket(path, ticket string) (os.FileInfo, error) {
	if metadata, err := os.Lstat(path); err == nil {
		if !metadata.Mode().IsRegular() {
			return nil, errors.New("Host bootstrap path is not a private regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".bootstrap-ticket-")
	if err != nil {
		return nil, err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if _, err := io.WriteString(file, ticket); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return nil, err
	}
	if err := os.Rename(temporary, path); err != nil {
		return nil, err
	}
	identity, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	directory, err := os.Open(filepath.Dir(path))
	if err == nil {
		err = errors.Join(directory.Sync(), directory.Close())
	}
	if err != nil {
		removeOwned(path, identity)
		return nil, err
	}
	return identity, nil
}

func removeOwned(path string, identity os.FileInfo) {
	if metadata, err := os.Lstat(path); err == nil && os.SameFile(metadata, identity) {
		_ = os.Remove(path)
	}
}
