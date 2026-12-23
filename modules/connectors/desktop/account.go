package desktop

import (
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// connectorEditor is the add dialog's query, the type chosen, its method tab,
// the fields typed and the CLI account.
type connectorEditor struct {
	open     bool
	query    string
	kind     *preview.ConnectorType
	direct   bool   // opened on its connector: no list to go back to
	service  string // the service edited, "" for a new one
	revision uint64
	method   int
	fields   map[string]string
	shown    map[string]*bool
	account  int
	pending  bool
	// reacquire is an existing OAuth or CLI connection asked to authorize or
	// bind again: without it the editor saves the connection's fields.
	reacquire bool
	// request is the save under way. The editor that replaced this one has
	// another or none, so a late completion does not close it.
	request *int
	// accounts is the host's look at its local CLI accounts: the account
	// row's skeleton shows while it runs.
	accounts   preview.Fetch
	cliRequest *int
}

// addCredentials opens the editor on the service's connector for a new
// account: its methods and fields, as Add after choosing the connector.
func (m *page) addCredentials(s *preview.Service) {
	if k := m.connType(s.Type); k != nil {
		m.connector = connectorEditor{open: true, kind: k, fields: map[string]string{}, direct: true, method: defaultMethod(k)}
	}
}

// defaultMethod is the method a new connection starts on: the local CLI when
// the connector offers it, which binds an account already signed in.
func defaultMethod(k *preview.ConnectorType) int {
	return max(0, slices.Index(k.Methods, "connector_cli"))
}

func connectorGuide(c *ui.Context, k *preview.ConnectorType) string {
	if k == nil {
		return ""
	}
	candidates := []string{strings.ToLower(strings.TrimSpace(k.Package))}
	if _, after, ok := strings.Cut(strings.ToLower(strings.TrimSpace(k.ID)), ":"); ok {
		candidates = append(candidates, after)
	} else {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(k.ID)))
	}
	for _, key := range candidates {
		switch key {
		case "github", "sentry", "gitlab", "gitee", "gitea", "bitbucket", "linear", "jira", "tencentdocs", "dingtable", "wecomtable":
			return i18n.T(c, "connector_guide_"+key)
		}
	}
	if desc := strings.TrimRight(strings.TrimSpace(k.Description), ".。"); desc != "" {
		return desc
	}
	return i18n.T(c, "connector_guide_plugin")
}

func (m *page) editService(s *preview.Service) {
	for i := range m.ConnTypes {
		if m.ConnTypes[i].ID == s.Type {
			k := &m.ConnTypes[i]
			fields := maps.Clone(s.Fields)
			if fields == nil {
				fields = map[string]string{}
			}
			m.connector = connectorEditor{open: true, kind: k, service: s.ID, fields: fields, revision: s.Revision}
			m.connector.method = max(0, slices.Index(k.Methods, s.Method))
			return
		}
	}
}

// authenticate opens the connector that authorizes the service's servers:
// its account when it has one, else the connector's editor for a new one.
func (m *page) authenticate(s *preview.Service) {
	if account := m.service(s.Type); account != nil && account.Account {
		m.editService(account)
		return
	}
	m.addCredentials(s)
}

func connectorAuthorizationDialog(c *ui.Context, m *page) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	confirmation := settings.ObserveValue(m.Model, func() *settings.ConnectorConsent {
		if a := m.ConnectorActions; m.Live && a != nil && a.Consent != nil && a.Consent.Open {
			return a.Consent
		}
		return nil
	})
	ui.Dynamic(func() {
		if consent := confirmation(); consent != nil {
			lines := []string{t("connector_consent_effect")}
			for _, change := range consent.Changes {
				lines = append(lines, t("connector_changed_"+change))
			}
			settings.Confirm(c, "connector-consent", &consent.Open, t("connector_confirm")+" "+consent.Target, strings.Join(lines, "\n"), t("connector_confirm"), func(ok bool) {
				if ok {
					consent.Apply(true)
				}
				m.update()
			})
		}
	})
	// The pasted callback belongs to the mounted field. Only a new flow
	// owner or a change to the visible sign-in state should replace it.
	type login struct {
		owner                      *settings.ConnectorActions
		title, code, url, expires  string
		flow                       settings.Flow
		callback, busy, cancelling bool
	}
	signIn := settings.ObserveValue(m.Model, func() login {
		actions := m.ConnectorActions
		if !m.Live || actions == nil || !actions.Authorization.Open {
			return login{}
		}
		a := &actions.Authorization
		return login{actions, a.Title, a.Code, a.URL, a.Expires, a.Flow, a.Callback, a.Busy, a.Cancelling}
	})
	ui.Dynamic(func() {
		actions := signIn().owner
		if actions == nil {
			return
		}
		settings.AuthorizationDialog(c, "connector-login", &actions.Authorization, func() {
			serviceTile(c, actions.Authorization.Title, "")
		}, func() {
			if actions.Retry != nil {
				actions.Retry()
			}
		}, func() {
			if actions.Submit != nil {
				actions.Submit(actions.Authorization.Pasted)
			}
		})
	})
}

// connectorDialog is the connector list to choose from, then the connector's
// header, its methods as segments, new or saved, the chosen method's account
// list or fields, and Cancel with the method's action.
func connectorDialog(c *ui.Context, m *page) { ui.Dynamic(func() { m.observe(); accountEditor(c, m) }) }
func accountEditor(c *ui.Context, m *page) {
	e := &m.connector
	if !e.open {
		return
	}
	p := theme.Of(c)
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	if e.kind == nil {
		kit.CatalogEditor(c, draft(&e.open, m.update), t("connector_add"), "", func() {
			ui.Icon(icons.Plug).Style(style.FontSize(34), style.TextColor(p.Primary))
		}, func() {
			query := draft(&e.query)
			ui.SearchField(query).Key("query").Placeholder(t("connector_search")).Label(t("connector_search")).Style(style.Width(style.Fill))
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				var kinds []*preview.ConnectorType
				for i := range m.ConnTypes {
					k := &m.ConnTypes[i]
					if q == "" || strings.Contains(strings.ToLower(k.Name+" "+k.Description), q) {
						kinds = append(kinds, k)
					}
				}
				if len(kinds) == 0 {
					kit.Result(c, kit.ResultProps{Icon: icons.Plug, Title: t("connector_empty")})
					return
				}
				container := ui.Box().Key("types").Style(style.Gap(12), style.Width(style.Fill))
				container.Style(style.Dynamic(func() style.Attr {
					cols := 1
					if kit.CatalogWidth(c, container) >= 550 {
						cols = 2
					}
					return style.Columns(style.Repeat(cols, style.Fr(1)))
				})).Children(func() {
					for _, k := range kinds {
						added := m.service(k.ID) != nil
						desc := k.Description
						if added {
							desc = t("connector_added")
						}
						kit.CatalogChoice(c, k.Name, desc, func() { serviceTile(c, k.Name, k.Icon) }, len(k.Methods) == 0 || !k.Enabled && !added, func() {
							defer m.update()
							if s := m.service(k.ID); s != nil {
								m.editService(s)
								return
							}
							e.kind, e.method = k, defaultMethod(k)
						})
					}
				})
			})
		}, nil, nil)
		return
	}
	k := e.kind
	existing := m.service(e.service)
	mark := func() {
		if e.service == "" && !e.direct {
			kit.Action(c, icons.ArrowLeft, t("provider_step_back"), e.pending).Key("back").OnClick(func() { e.kind = nil; m.update() })
		}
		serviceTile(c, k.Name, k.Icon)
	}
	if len(k.Methods) == 0 {
		kit.CatalogEditor(c, draft(&e.open, m.update), t("connector_add"), k.Name, mark, func() {
			kit.Result(c, kit.ResultProps{Icon: icons.Plug, Title: t("connector_unavailable")})
		}, nil, nil)
		return
	}
	method := k.Methods[min(e.method, len(k.Methods)-1)]
	// The connection's own method keeps what it holds; another method
	// authorizes the connection again with that method.
	same := existing != nil && existing.Method == method
	var fields []preview.ConnectorField
	for _, f := range k.Fields {
		if len(f.Methods) == 0 || slices.Contains(f.Methods, method) {
			fields = append(fields, f)
		}
	}
	credentials := func() settings.ConnectorDraft {
		input := settings.ConnectorDraft{Type: k.ID, Service: e.service, Method: method, ExpectedRevision: e.revision, Fields: make(map[string]string, len(fields))}
		for _, field := range fields {
			input.Fields[field.Name] = e.fields[field.Name]
		}
		return input
	}
	// A saved CLI connection, or a connected OAuth one, with fields saves
	// them as they are; binding or authorizing again is asked for apart.
	acquired := method == "connector_oauth" || method == "connector_cli"
	configuring := same && acquired && len(fields) > 0 && !e.reacquire && (method == "connector_cli" || existing.State == preview.Connected)
	ready := true
	var required []*ui.Signal[string]
	canSave := func() bool {
		if !ready || e.pending {
			return false
		}
		for _, v := range required {
			if strings.TrimSpace(v.Get()) == "" {
				return false
			}
		}
		return true
	}
	var related func()
	if (method != "connector_cli" || configuring) && len(fields) > 0 {
		if guide := connectorGuide(c, k); guide != "" {
			related = func() { kit.Alert(c, "guide", kit.Info, guide, nil) }
		}
	}
	title := t("connector_add")
	if existing != nil {
		title = t("connector_configure")
	}
	kit.CatalogEditor(c, draft(&e.open, m.update), title, k.Name, mark, func() {
		// A saved connection shows the same methods, on the one it uses.
		if len(k.Methods) > 1 {
			kit.Segmented(c, "methods", draft(&e.method, m.update), settings.Labels(c, k.Methods), kit.SegmentedProps{Block: true, Natural: true}).Label(t("connector_filter")).Disabled(e.pending)
		}
		ui.Column().Key("content").Style(style.Gap(12)).Children(func() {
			if method == "connector_cli" && !configuring {
				ready = cliAccounts(c, m, e, k, existing)
			} else if method == "connector_oauth" && len(fields) == 0 {
				ui.Column().Key("browser").Style(style.Align(style.Center), style.Gap(12), style.Padding(12)).Children(func() {
					ui.Icon(icons.Globe).Style(style.FontSize(32), style.TextColor(p.MutedForeground))
					ui.Text(t("connector_browser")).Style(style.FontSize(kit.RowFont))
				})
			}
			for _, f := range fields {
				v := ui.NewSignal(e.fields[f.Name])
				ui.Watch(v.Get, func(next, _ string) {
					if next != e.fields[f.Name] {
						e.fields[f.Name] = next
					}
				})
				title := f.Title
				switch title {
				case "Access token", "Auth token":
					title = t("connector_access_token")
				case "Token":
					title = t("connector_token")
				case "Base URL":
					title = t("connector_base_url")
				case "Sentry host":
					title = t("connector_sentry_host")
				case "Enterprise API host":
					title = t("connector_enterprise_host")
				case "Username or email (Basic authentication)":
					title = t("connector_basic_username")
				}
				kit.Field(c, f.Name, title, "", func() {
					ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						if f.Secret {
							// Preserve visibility across method changes.
							if e.shown == nil {
								e.shown = map[string]*bool{}
							}
							if e.shown[f.Name] == nil {
								e.shown[f.Name] = new(bool)
							}
							ui.Box().Key("secret-wrap").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
								kit.SecretInput(c, v, draft(e.shown[f.Name]), kit.SecretInputProps{
									Label:       title,
									Placeholder: t("form_secret_hint"),
									Disabled:    e.pending,
								})
							})
						} else {
							ui.TextInput(v).Key("input").Label(title).Placeholder(title).Style(style.Grow(1)).Disabled(e.pending)
						}
						if f.Help {
							kit.Action(c, icons.ExternalLink, t("menu_help"), false).Key("help").OnClick(func() {
								if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Help != nil {
									if url := m.ConnectorActions.Help(k.ID, f.Name); url != "" {
										c.OpenURL(url)
									}
								} else {
									settings.PreviewNotice(c)
								}
							})
						}
					})
				})

				// A field the method needs has a value, or for the method's
				// saved secret the one the Node holds. Authorizing in the
				// browser or binding the CLI asks for its own.
				if (configuring || !acquired) && !f.Optional && !(m.Live && f.Secret && same) {
					required = append(required, v)
				}
			}
			if configuring {
				again := "connector_reauthorize"
				if method == "connector_cli" {
					again = "connector_bind"
				}
				kit.TextAction(c, t(again), e.pending || !k.Enabled).Key("reacquire").Style(style.AlignSelf(style.Start)).OnClick(func() {
					e.reacquire, e.cliRequest, e.accounts = true, nil, preview.Fetch{}
					m.update()
				})
			}
			if method == "connector_application" {
				kit.Secondary(c, t("connector_register")).Key("register").Style(style.Height(28), style.AlignSelf(style.Start)).Disabled(e.pending).OnClick(func() {
					if e.pending {
						return
					}
					if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Save != nil {
						input := credentials()
						input.Registration = true
						defer m.update()
						m.ConnectorActions.Save(input, e.saving(m.update))
					} else {
						settings.PreviewNotice(c)
					}
				})
			}
		})
	}, related, func() {
		action := "settings_save"
		switch {
		case configuring:
		case method == "connector_oauth" && same:
			action = "connector_reauthorize"
		case method == "connector_oauth":
			action = "connector_authorize"
		case method == "connector_cli":
			action = "connector_bind"
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("authorization_cancel")).Key("cancel").OnClick(func() { e.open = false; m.update() })
			pendingButton(c, "ok", t(action), false, e.pending).Disabled(func() bool { return !canSave() }).OnClick(func() {
				defer m.update()
				if !canSave() {
					return
				}
				if m.Live && m.ConnectorActions != nil && m.ConnectorActions.Save != nil {
					input := credentials()
					input.Update = configuring
					if method == "connector_cli" && !configuring {
						if e.account < 0 || e.account >= len(m.ConnAccounts) {
							return
						}
						input.CLIAccount = m.ConnAccounts[e.account]
					}
					m.ConnectorActions.Save(input, e.saving(m.update))
					return
				}
				if s := m.service(e.service); s != nil {
					s.Method = method
				} else {
					st := preview.Connected
					if method == "connector_oauth" {
						st = preview.Connecting
					}
					m.Services = append(m.Services, preview.Service{ID: k.ID, Type: k.ID, Name: k.Name, Description: k.Description,
						Method: method, Account: true, State: st, AccountOn: true})
				}
				if method == "connector_oauth" && !configuring {
					settings.PreviewNotice(c)
				} else {
					kit.Toast(c, kit.Done, t("connector_saved"))
				}
				e.open = false
			})
		})
	})
}

// cliAccounts is the local CLI's accounts to bind, the connection's own
// selected, once the host looked at the CLI.
// It reports whether there is an account to bind.
func cliAccounts(c *ui.Context, m *page, e *connectorEditor, k *preview.ConnectorType, existing *preview.Service) bool {
	t := func(key string, a ...any) string { return i18n.T(c, key, a...) }
	identity := ""
	if existing != nil {
		identity = existing.Identity
	}
	if m.Live {
		if e.cliRequest == nil && m.ConnectorActions != nil && m.ConnectorActions.InspectCLI != nil {
			e.accounts.Loading = true
			m.ConnAccounts = nil
			typeID, inspect := k.ID, m.ConnectorActions.InspectCLI
			// A host may finish synchronously. Start only after this build,
			// and discard a late result even if the same editor was reopened.
			ui.OnCleanup(c.After(0, func() {
				if !e.open || e.kind == nil || e.kind.ID != typeID || e.cliRequest != nil {
					return
				}
				request := new(int)
				e.cliRequest = request
				inspect(typeID, func(accounts []string) {
					if e.open && e.kind != nil && e.kind.ID == typeID && e.cliRequest == request {
						m.ConnAccounts = accounts
						e.accounts.Loading, e.accounts.Loaded = false, true
						e.account = max(0, slices.Index(accounts, identity))
						m.update()
					}
				})
			}))
		}
		if e.accounts.Loading {
			accountSkeleton(c)
			return false
		}
	} else {
		if !e.accounts.Loaded && !e.accounts.Loading {
			e.accounts.Start()
		}
		if e.accounts.Advance(c.Now()) {
			ui.OnCleanup(c.After(preview.Tick, m.update))
			accountSkeleton(c)
			return false
		}
	}
	names := m.ConnAccounts
	empty := t("connector_not_connected")
	if k.Package == "github" || k.ID == "github/github" {
		empty = t("connector_github_cli_empty")
	}
	settings.ModalList(c, "accounts", t("connector_choose_account"), "", empty, len(names), func() {
		for i, a := range names {
			sel := i == e.account
			settings.ListRow{Selected: &sel, OnClick: func() { e.account = i; m.update() }}.Render(c, i, a)
		}
	}, nil)
	return len(names) > 0
}

// pendingButton is the primary button of an action that takes time: it
// cannot be pressed while it cannot act or while the action is under way,
// which shows as a spinner before its label.
func pendingButton(c *ui.Context, key any, label string, disabled, pending bool) ui.Element {
	return kit.Primary(c, label, disabled || pending).Key(key).Busy(pending).Children(func() {
		if pending {
			kit.Busy(c)
		}
		ui.Text(label).Style(style.FontSize(kit.RowFont))
	})
}

// saving marks a save under way and returns its completion, which closes
// the editor that asked when the save went through.
func (e *connectorEditor) saving(changed ...func()) func(bool) {
	request := new(int)
	e.request, e.pending = request, true
	return func(ok bool) {
		if e.request != request {
			return
		}
		for _, fn := range changed {
			defer fn()
		}
		e.request, e.pending = nil, false
		if ok {
			e.open = false
		} else if e.cliRequest != nil {
			e.cliRequest, e.accounts = nil, preview.Fetch{}
		}
	}
}

// accountSkeleton holds the account row's place while the Node inspects the
// local CLI: a 24 DIP round avatar beside a name and a secondary line.
func accountSkeleton(c *ui.Context) {
	ui.Column().Key("account-skeleton").Style(style.Width(style.Fill)).Busy(true).Children(func() {
		settings.ModalList(c, "accounts", i18n.T(c, "connector_choose_account"), "", "", 1, func() {
			settings.ListRow{Leading: func() {
				ui.Row().Style(style.Gap(12)).Children(func() {
					kit.SkeletonAvatar(c, 24, true, kit.SkeletonFade)
					ui.Column().Style(style.Gap(4)).Children(func() {
						kit.Skeleton(c, kit.SkeletonProps{Width: 120, Height: 12, Radius: 2})
						kit.Skeleton(c, kit.SkeletonProps{Width: 80, Height: 10, Radius: 2, Secondary: true})
					})
				})
			}}.Render(c, "account-loading", "")
		}, nil)
	})
}
