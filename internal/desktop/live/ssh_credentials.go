package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// sshAuthentication is the protocol's name of an SSH method's authentication.
func sshAuthentication(method settings.Method) string {
	switch method {
	case settings.ByPassword:
		return string(protocol.SshAuthenticationPassword)
	case settings.ByPrivateKey:
		return string(protocol.SshAuthenticationPrivateKey)
	case settings.ByKeyFile:
		return string(protocol.SshAuthenticationKeyPath)
	case settings.ByAgent:
		return string(protocol.SshAuthenticationAgent)
	}
	return ""
}

func (r *Runtime) pickSSHCredential(c *ui.Context, draft *settings.ConnectionDraft) {
	if r.pickKeyFile == nil {
		kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		return
	}
	expected := *draft
	r.pickKeyFile(func(path string) {
		r.enqueue(func(*ui.Context) {
			if path != "" && *draft == expected {
				draft.Key = path
			}
		})
	})
}
