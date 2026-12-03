package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

func (r *Runtime) providerHosts() []settings.ProviderHost {
	root := r.localRuntime()
	for _, entry := range root.canonicalHosts() {
		if entry.Local {
			return []settings.ProviderHost{{Node: entry.IDString, Name: entry.NameKey, Platform: entry.Platform, Connected: entry.Connected, Local: true}}
		}
	}
	return nil
}

func (r *Runtime) providerDefaultTarget() string {
	return r.localRuntime().controller.Target().String()
}

func (r *Runtime) providerOwner(node string) *Runtime {
	root := r.localRuntime()
	owner := root.runtimeFor(node)
	if owner == nil || !owner.controller.Connected() {
		return nil
	}
	return owner
}
