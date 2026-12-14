package engine

import "context"

// HookBinding belongs to one admitted turn. The engine never constructs
// script runners and may also be used without a hook provider.
type HookBinding interface {
	WrapsTool(string) bool
	Before(context.Context, string, string) error
	AfterWithFeedback(context.Context, string, string, bool) string
	HasTurnEnd() bool
	VerifyStop(context.Context) (string, error)
	Complete(context.Context, string) error
}

func (x *execution) turnHooks() HookBinding {
	if x.hooks == nil {
		return noHooks{}
	}
	return x.hooks
}

type noHooks struct{}

func (noHooks) WrapsTool(string) bool                                          { return false }
func (noHooks) Before(context.Context, string, string) error                   { return nil }
func (noHooks) AfterWithFeedback(context.Context, string, string, bool) string { return "" }
func (noHooks) HasTurnEnd() bool                                               { return false }
func (noHooks) VerifyStop(context.Context) (string, error)                     { return "", nil }
func (noHooks) Complete(context.Context, string) error                         { return nil }
