package client

import (
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type deliveredFault struct {
	error
	ref     string
	owned   bool
	command string
}

func (fault *deliveredFault) Unwrap() error { return fault.error }

func commandOrigin(request protocol.Request) string {
	if request.Plugin != nil {
		return "plugin_command"
	}
	if request.Command.Kind == protocol.CallNativeModule {
		switch call := request.Command.Data.(type) {
		case *protocol.NativeModuleCall:
			if call != nil && call.Action != "" {
				return call.Action
			}
		case protocol.NativeModuleCall:
			if call.Action != "" {
				return call.Action
			}
		}
	}
	return request.Command.Kind
}

func nodeCommandFailure(request protocol.Request, err error) error {
	if err == nil {
		return nil
	}
	cmd := commandOrigin(request)
	fault := observerFault(err)
	var ref string
	var owned bool
	if fault != nil && fault.ReportRef != "" && fault.Code != protocol.ErrorCodeCancelled {
		ref = fault.ReportRef
		owned = true
		if !fault.ReportOwned && request.Plugin == nil {
			switch request.Command.Kind {
			case "list_directory", "search_files", "discover_models":
				// Legacy Hosts issued refs for these reads but left reporting to Desktop.
				owned = false
			}
		}
	}
	if ref == "" && cmd == "" {
		return err
	}
	return &deliveredFault{error: err, ref: ref, owned: owned, command: cmd}
}

// WithCommand attaches the originating command name to a local failure before
// command transport dispatch (such as encoding or offline checks) without
// claiming a Node-delivered report reference.
func WithCommand(command protocol.Command, err error) error {
	if err == nil {
		return nil
	}
	cmd := commandOrigin(protocol.Request{Command: command})
	if cmd == "" {
		return err
	}
	return &deliveredFault{error: err, command: cmd}
}

// DeliveredReport returns the ref of a failure received through a command
// transport and whether the Node owns reporting it. The consumer validates
// the ref before logging it. A locally constructed Fault is not a delivery.
func DeliveredReport(err error) (ref string, owned bool) {
	for err != nil {
		if delivered, ok := err.(*deliveredFault); ok {
			if delivered.ref == "" {
				return "", false
			}
			return delivered.ref, delivered.owned
		}
		if group, ok := err.(interface{ Unwrap() []error }); ok {
			causes := group.Unwrap()
			if len(causes) != 1 {
				break
			}
			err = causes[0]
		} else {
			err = errors.Unwrap(err)
		}
	}
	return "", false
}

// DeliveredCommand returns the safe command operation name that produced err
// when it came through a command transport or WithCommand, or "" otherwise.
func DeliveredCommand(err error) string {
	for err != nil {
		if delivered, ok := err.(*deliveredFault); ok && delivered.command != "" {
			return delivered.command
		}
		if group, ok := err.(interface{ Unwrap() []error }); ok {
			causes := group.Unwrap()
			if len(causes) != 1 {
				break
			}
			err = causes[0]
		} else {
			err = errors.Unwrap(err)
		}
	}
	return ""
}
