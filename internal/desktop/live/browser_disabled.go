//go:build sailry_no_browser

package live

import "github.com/egoist/mygo"

// Document views still own the native window. Browser tabs and Chrome
// profile imports must not create a session or register plugin operations.
const browserToolsCompiled = false

type browserSettingsState struct{}
type browserSources struct{}

func (*Runtime) browserPersistent() bool       { return false }
func (*Runtime) browserSession() *mygo.Session { return nil }
func (*pluginNativeState) browserOperations()  {}
