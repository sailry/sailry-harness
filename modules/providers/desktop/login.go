package desktop

import (
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// ShowProviderAuthorization gives each attempt its own view, including when another Node opens a dialog.
func (m *Controller) ShowProviderAuthorization(node, id string, view *settings.Authorization) {
	m.loginFor = channelKey(node, id)
	m.login = view
	view.Open = true
	m.updateLogin()
}

func (m *Controller) ProviderAuthorization() *settings.Authorization {
	if m.login == nil {
		m.login = &settings.Authorization{}
	}
	return m.login
}

// loginWarning is a package's warning, asked before a sign-in starts or,
// for a method without one, before a channel is added with it. verb is the
// i18n key of what continuing does, said before title.
type loginWarning struct {
	open              bool
	verb, title, text string
	proceed           func()
	cancel            func()
}

// WarnProviderAuthorization asks the user to accept text before the sign-in
// of the provider named title starts; proceed runs when they continue.
func (m *Controller) WarnProviderAuthorization(title, text string, proceed, cancel func()) {
	m.loginWarning = loginWarning{open: true, verb: "provider_reconnect", title: title, text: text, proceed: proceed, cancel: cancel}
	m.updateLogin()
}

// configureProvider opens the add editor's form on a method. A method that
// has no sign-in and whose package declares a warning asks first, once for
// the pick: Continue opens the form as ever, Cancel leaves the editor on the
// step it was on and adds nothing.
func (m *Controller) configureProvider(x preview.Method) {
	e := &m.provider
	if x.Warning == "" || x.Login != "" {
		e.configure(x)
		m.updateEditor()
		return
	}
	generation := e.generation
	defer m.updateLogin()
	m.loginWarning = loginWarning{open: true, verb: "settings_add", title: x.Name, text: x.Warning, proceed: func() {
		if e.open && e.generation == generation && e.editing == "" {
			e.configure(x)
			m.updateEditor()
		}
	}}
}

// chooseProvider takes a choice of the brand step as providerEditor.choose
// does, asking a lone method's warning before its form.
func (m *Controller) chooseProvider(b *preview.Brand, methods []preview.Method) {
	if len(methods) != 1 {
		m.provider.choose(b, methods)
		m.updateEditor()
		return
	}
	m.provider.brand, m.provider.methods = b, methods
	m.configureProvider(methods[0])
}

// OpenProviderPreset reuses the ordinary add form or reveals the saved
// channel with its native reconnect, model update and removal menu.
func (m *Controller) OpenProviderPreset(c *ui.Context, node, method, channel string) bool {
	if m.provider.open || m.loginWarning.open || m.login != nil && m.login.Open || m.removing != "" {
		return false
	}
	if channel != "" {
		key := channelKey(node, channel)
		ch := m.channel(key)
		if ch == nil {
			return false
		}
		m.query, m.family, m.revealed = "", ch.Brand, key
		m.Refresh()
		return true
	}
	for i := range m.Brands {
		brand := &m.Brands[i]
		for _, item := range brand.Methods {
			if item.Node == node && item.ID == method && requireProviderCatalog(c, m, node) {
				m.provider.addOn(m, node)
				m.chooseProvider(brand, []preview.Method{localizedMethod(c, brand, item)})
				return true
			}
		}
	}
	return false
}

// Picker is the providers' brand picker for the welcome guide
// (Workspace::provider_picker): a choice opens the add editor on that
// brand or login, then runs chosen, which shows Providers. back reopens
// the guide from the editor's first Back.
func (m *Controller) Picker(c *ui.Context, chosen, back func()) {
	type catalog struct {
		node   string
		brands []preview.Brand
	}
	choices := ui.NewMemoFunc(func() catalog {
		v := catalog{brands: m.ProviderBrands()}
		if m.Live && m.ProviderActions.Hosts != nil {
			for _, host := range m.ProviderActions.Hosts() {
				if host.Local {
					v.node = host.Node
					break
				}
			}
		}
		return v
	}, func(a, b catalog) bool { return a.node == b.node && reflect.DeepEqual(a.brands, b.brands) })
	ui.Dynamic(func() {
		v := choices.Get()
		brandPicker(c, m, v.node, func() []preview.Brand { return v.brands }, nil, func() { m.provider.addOn(m, v.node) }, func() {
			m.ManagedNode = ""
			m.provider.returnTo = back
			chosen()
		})
	})
}

// LoginDialog renders pending authorization, including sign-ins started outside settings.
func (m *Controller) LoginDialog(c *ui.Context) {
	if m.loginUpdates == nil {
		m.loginUpdates = ui.NewSignal(struct{}{})
	}
	type loginState struct {
		open, busy, cancelling, callback bool
		title, code, url, expires        string
		flow                             settings.Flow
	}
	state := ui.NewMemo(func() loginState {
		m.ObserveProviders()
		v := m.ProviderAuthorization()
		return loginState{v.Open, v.Busy, v.Cancelling, v.Callback, v.Title, v.Code, v.URL, v.Expires, v.Flow}
	})
	ui.Dynamic(func() {
		state.Get()
		m.loginUpdates.Get()
		view := m.ProviderAuthorization()
		settings.AuthorizationDialog(c, "login", view, func() {
			if ch := m.channel(m.loginFor); ch != nil {
				channelTile(c, ch, 48)
			}
		}, view.Retry, func() {
			if strings.TrimSpace(view.Pasted) == "" {
				kit.Toast(c, kit.Failed, i18n.T(c, "provider_login_callback_required"))
				return
			}
			if view.Submit != nil {
				view.Submit(view.Pasted)
			} else {
				settings.PreviewNotice(c)
			}
		})
		if w := &m.loginWarning; w.open {
			proceed, cancel := w.proceed, w.cancel
			settings.Confirm(c, "login-warning", &w.open, i18n.T(c, w.verb)+" "+w.title, w.text, i18n.T(c, "provider_login_continue"), func(confirmed bool) {
				*w = loginWarning{}
				if confirmed {
					if proceed != nil {
						proceed()
					}
				} else if cancel != nil {
					cancel()
				}
				m.updateLogin()
			})
		}
	})
}
