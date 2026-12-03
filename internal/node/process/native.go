package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const cleanupTimeout = 2 * time.Second

// An interactive command has no view to size it, so it gets a fixed terminal.
const (
	ptyRows    = 24
	ptyColumns = 120
	ptyTerm    = "xterm-256color"
)

type nativeProcess struct {
	stdout       io.ReadCloser
	stderr       io.ReadCloser
	stdin        io.WriteCloser
	wait         func() (protocol.ProcessOutcome, error)
	kill         func() error
	terminate    func() error
	settled      func() bool
	close        func()
	finishOutput func()
	// group is the Unix process group the command leads.
	group int
}

func (launch Launch) Directory() (string, error) {
	root, err := filepath.EvalSymlinks(launch.Root)
	if err != nil {
		return "", processFailure(err)
	}
	directory := launch.Cwd
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(root, directory)
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return "", invalid(fmt.Sprintf("command working directory is unavailable: %v", err))
	}
	info, err := os.Stat(directory)
	if err != nil || !info.IsDir() {
		return "", invalid("command working directory is not a directory")
	}
	if launch.Access == protocol.ProcessAccessWorkspace && (runtime.GOOS == "darwin" || runtime.GOOS == "linux") && !within(root, directory) {
		return "", &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "command working directory is outside the workspace"}
	}
	return directory, nil
}

func within(parent, path string) bool {
	relative, err := filepath.Rel(parent, path)
	return err == nil && relative != ".." && !filepath.IsAbs(relative) && (len(relative) < 3 || relative[:3] != ".."+string(filepath.Separator))
}

func (s *Service) executeNative(ctx context.Context, launch Launch, emit func(protocol.ProcessOutputOutputStream, []byte), input <-chan []byte) (protocol.ProcessCompletion, error) {
	started := time.Now()
	completion := protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "cancelled"}}
	if ctx.Err() != nil || s.ctx.Err() != nil {
		return completion, nil
	}
	child, err := launchNative(launch, s.options.Environment, s.options.CaptureManaged)
	if err != nil {
		return completion, processFailure(err)
	}
	defer child.close()
	// The record goes once the group has been killed.
	defer recordGroup(s.options.Profile, launch.ID, child.group)()
	defer child.kill()
	type result struct {
		outcome protocol.ProcessOutcome
		err     error
	}
	waited := make(chan result, 1)
	go func() { outcome, err := child.wait(); waited <- result{outcome, err} }()
	var drains sync.WaitGroup
	drainErrors := make(chan error, 2)
	var drained [2]atomic.Bool
	for index, stream := range []struct {
		reader io.ReadCloser
		kind   protocol.ProcessOutputOutputStream
	}{{child.stdout, protocol.ProcessOutputOutputStreamStdout}, {child.stderr, protocol.ProcessOutputOutputStreamStderr}} {
		if stream.reader == nil {
			drained[index].Store(true)
			continue
		}
		drains.Add(1)
		go func() {
			defer drains.Done()
			defer drained[index].Store(true)
			buffer := make([]byte, 32*1024)
			var redactor commandRedactor
			if launch.Binding != nil {
				redactor.secrets = launch.Binding.Redactions
			}
			for {
				count, err := stream.reader.Read(buffer)
				if text := redactor.write(buffer[:count], err != nil); len(text) > 0 {
					emit(stream.kind, text)
				}
				if err != nil {
					if !errors.Is(err, io.EOF) && !nativeReadEnd(err, launch.Pty) {
						drainErrors <- err
					}
					return
				}
			}
		}()
	}
	inputContext, stopInput := context.WithCancel(ctx)
	inputErrors := make(chan error, 1)
	inputDone := make(chan struct{})
	oneShotInput := launch.Stdin != ""
	go func() {
		defer close(inputDone)
		if oneShotInput {
			defer child.stdin.Close()
			if inputContext.Err() != nil {
				return
			}
			// Scripts that do not consume stdin can close their end early.
			_, err := io.WriteString(child.stdin, launch.Stdin)
			stopped := inputContext.Err() != nil && nativeReadEnd(err, false)
			if err != nil && !nativeInputClosed(err) && !stopped {
				inputErrors <- err
			}
			return
		}
		for input != nil && child.stdin != nil {
			select {
			case <-inputContext.Done():
				return
			case value, ok := <-input:
				if !ok {
					return
				}
				if _, err := child.stdin.Write(value); err != nil {
					inputErrors <- err
					return
				}
			}
		}
	}()
	var timeout <-chan time.Time
	var timer *time.Timer
	if !launch.Background && launch.expired == nil {
		timer = time.NewTimer(time.Duration(launch.TimeoutMs) * time.Millisecond)
		defer timer.Stop()
		timeout = timer.C
	}
	rootDone := false
	promoted, expired := launch.promoted, launch.expired
running:
	for {
		select {
		case <-promoted:
			// A promoted command belongs to its session and has no timeout.
			if timer != nil {
				timer.Stop()
			}
			timeout, expired, promoted = nil, nil, nil
			continue
		case <-s.ctx.Done():
		case <-ctx.Done():
		case <-timeout:
			completion.Outcome.Kind = "timed_out"
		case <-expired:
			completion.Outcome.Kind = "timed_out"
		case failure := <-inputErrors:
			completion.Outcome = unknownOutcome("command input failed", failure)
		case result := <-waited:
			rootDone = true
			completion.Outcome = result.outcome
			if result.err != nil {
				completion.Outcome = unknownOutcome("command wait failed", result.err)
			}
		}
		break running
	}
	stopInput()
	// Stop permits the source grace period; Node closure immediately kills the group.
	if ctx.Err() != nil && s.ctx.Err() == nil && child.terminate != nil && child.terminate() == nil {
		deadline := time.NewTimer(cleanupTimeout)
		tick := time.NewTicker(20 * time.Millisecond)
	grace:
		for {
			if rootDone && child.settled() {
				break
			}
			select {
			case <-s.ctx.Done():
				break grace
			case <-deadline.C:
				break grace
			case <-tick.C:
			case <-waited:
				rootDone = true
			}
		}
		deadline.Stop()
		tick.Stop()
	}
	// Descendants are terminated even when the root exited successfully.
	if err := child.kill(); err != nil {
		completion.Outcome = unknownOutcome("command cleanup failed", err)
	}
	if child.stdin != nil && !launch.Pty {
		_ = child.stdin.Close()
	}
	if !rootDone {
		deadline := time.NewTimer(cleanupTimeout)
		select {
		case result := <-waited:
			if result.err != nil {
				completion.Outcome = unknownOutcome("command reap failed", result.err)
			}
		case <-deadline.C:
			completion.Outcome = protocol.ProcessOutcome{Kind: "unknown", Data: "command cleanup timed out"}
		}
		deadline.Stop()
	}
	if child.finishOutput != nil {
		child.finishOutput()
	}
	closed := make(chan struct{})
	go func() { drains.Wait(); close(closed) }()
	deadline := time.NewTimer(cleanupTimeout)
	select {
	case <-closed:
	case <-deadline.C:
		// A process outside the group still holds the stream. The command's
		// own outcome stands; its output is marked as cut short.
		completion.Stdout.Truncated, completion.Stderr.Truncated = !drained[0].Load(), !drained[1].Load()
		child.close()
		<-closed
	}
	deadline.Stop()
	child.close()
	<-inputDone
	if oneShotInput && (completion.Outcome.Kind == "exited" || completion.Outcome.Kind == "signal") {
		select {
		case failure := <-inputErrors:
			completion.Outcome = unknownOutcome("command input failed", failure)
		default:
		}
	}
	select {
	case failure := <-drainErrors:
		completion.Outcome = unknownOutcome("command output failed", failure)
	default:
	}
	completion.ElapsedMs = uint64(time.Since(started).Milliseconds())
	return completion, nil
}

// Hold a possible prefix between reads so a split credential cannot enter
// either a live output update or the retained completion.
type commandRedactor struct {
	secrets [][]byte
	tail    []byte
}

func (r *commandRedactor) write(chunk []byte, final bool) []byte {
	if len(r.secrets) == 0 {
		return chunk
	}
	data := append(r.tail, chunk...)
	var out []byte
	for len(data) > 0 {
		next := len(data)
		for _, key := range r.secrets {
			if len(key) > 0 {
				if i := bytes.IndexByte(data[:next], key[0]); i >= 0 {
					next = i
				}
			}
		}
		out = append(out, data[:next]...)
		data = data[next:]
		if len(data) == 0 {
			break
		}
		matched := 0
		for _, key := range r.secrets {
			if !final && len(data) < len(key) && bytes.HasPrefix(key, data) {
				r.tail = append(r.tail[:0], data...)
				return out
			}
			if len(key) > matched && bytes.HasPrefix(data, key) {
				matched = len(key)
			}
		}
		if matched != 0 {
			out = append(out, "<redacted>"...)
			data = data[matched:]
		} else {
			out = append(out, data[0])
			data = data[1:]
		}
	}
	r.tail = r.tail[:0]
	return out
}

func unknownOutcome(message string, failure error) protocol.ProcessOutcome {
	return protocol.ProcessOutcome{Kind: "unknown", Data: message + ": " + failure.Error()}
}
