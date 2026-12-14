package shell

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
)

// RegisterComposerEndControl installs a module default that the host can
// restore after replacing or removing the control in this assembly.
func (a *Assembly) RegisterComposerEndControl(control composer.EndControl) {
	if control.Render == nil || control.Restore {
		panic("composer default requires a renderer")
	}
	a.composerDefaults = slices.Clone(a.composerDefaults)
	a.composerDefaults = slices.DeleteFunc(a.composerDefaults, func(item composer.EndControl) bool { return item.ID == control.ID })
	a.composerDefaults = append(a.composerDefaults, control)
	a.SetComposerEndControl(control)
}

// SetComposerEndControl inserts or replaces one control without moving
// neighboring controls. A nil renderer removes the contribution.
func (a *Assembly) SetComposerEndControl(control composer.EndControl) {
	if control.ID == "" {
		panic("empty composer control ID")
	}
	if control.Restore {
		i := slices.IndexFunc(a.composerDefaults, func(item composer.EndControl) bool { return item.ID == control.ID })
		if i < 0 {
			return
		}
		control = a.composerDefaults[i]
	}
	a.composerEnd = slices.Clone(a.composerEnd)
	for i, item := range a.composerEnd {
		if item.ID != control.ID {
			continue
		}
		if control.Render == nil {
			a.composerEnd = slices.Delete(a.composerEnd, i, i+1)
		} else {
			a.composerEnd[i] = control
		}
		return
	}
	if control.Render != nil {
		a.composerEnd = append(a.composerEnd, control)
	}
}

func (a *App) BindComposerControls(ctx *composer.Context) {
	if a != nil {
		ctx.EndControls = a.composerEnd
	}
}
