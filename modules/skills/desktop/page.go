package desktop

import (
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

func Page() settings.NativePage {
	return settings.NativePage{
		MaxWidth: 1072,
		Section:  settings.Skills,
		Group:    "settings_group_ai",
		Icon:     icons.Bot,
		Order:    170,
		Render:   render,
	}
}

type page struct {
	*settings.Model
	filter   settings.EnabledFilter
	install  skillInstall
	removing string
}

func pageFor(m *settings.Model) *page {
	if p, ok := m.SkillPageState.(*page); ok {
		return p
	}
	p := &page{Model: m}
	m.SkillPageState = p
	return p
}

func (m *page) CloseDialogs() {
	m.install = skillInstall{generation: m.install.generation + 1}
	m.removing = ""
}

func render(c *ui.Context, s *settings.State) {
	m := pageFor(s.Model)
	body := ui.Column().Key("skills").Style(style.Width(style.Fill), style.Gap(16))
	body.Children(func() { ui.Dynamic(func() { settings.Title(c, s); m.render(c, s, body) }) })
	type editor struct {
		open, pending bool
		generation    uint64
		source        int
		path          string
	}
	ui.DynamicOn(func() editor {
		settings.Title(c, s)
		e := &m.install
		return editor{e.open, e.pending, e.generation, e.source, e.path}
	}, func(editor) { m.skillInstallDialog(c) })

}

// The Skills page (settings/skills): status tabs, Check updates and
// Install skill over the installed skills as resource cards; a skill
// from a plugin is managed with its plugin. The install dialog takes a
// Git repository, a skills.sh or skillhub.cn URL, a directory or an
// archive (skill-sources).

// skillSources are the install dialog's sources.
var skillSources = []string{"skill_source_git", "skill_source_skills", "skill_source_hub", "skill_source_directory", "skill_source_archive"}

// skillInstall is the source and its fields.
type skillInstall struct {
	open                        bool
	pending                     bool
	generation                  uint64
	source                      int
	repository, rev, path, link string
}

// Check validates the source: the i18n key of the problem, or "".
func (e *skillInstall) Check() string {
	switch e.source {
	case 0:
		if !strings.HasPrefix(e.repository, "https://") {
			return "skills_invalid"
		}
	case 1, 2:
		host := map[int]string{1: "https://skills.sh/", 2: "https://skillhub.cn/skills/"}[e.source]
		if !strings.HasPrefix(e.link, host) {
			return "skill_source_link_invalid"
		}
	}
	return ""
}

func (m *page) render(c *ui.Context, s *settings.State, body ui.Element) {
	if m.PackageTargetOffline() {
		settings.TargetStatus(c, "connections_offline")
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	width := kit.CatalogWidth(c, body)
	settings.CatalogToolbar(c, func() {
		m.filter.Tabs(c, t("settings_skills"), m.Refresh)
	}, func() {
		kit.SecondaryBusy(c, t("plugins_check_updates"), m.Busy[settings.BusySkillUpdates]).Key("check").OnClick(func() {
			if m.PackageActions != nil && m.PackageActions.CheckUpdates != nil {
				defer m.Refresh()
				m.PackageActions.CheckUpdates(preview.KindSkill)
				return
			}
			settings.PreviewNotice(c)
		})
		settings.IconButton(c, "install", icons.Plus, t("skills_install"), true, false).OnClick(func() { m.install = skillInstall{open: true, generation: m.install.generation + 1}; m.Refresh() })
	})
	var shown []int
	for i, x := range m.SkillList {
		if m.filter.Matches(x.Enabled) {
			shown = append(shown, i)
		}
	}
	if len(shown) == 0 {
		kit.Result(c, kit.ResultProps{Icon: icons.Bot, Title: t("skills_no_matches"), Card: true})
		return
	}
	kit.CatalogGrid(c, width, func() {
		for _, i := range shown {
			m.skillCard(c, s, &m.SkillList[i])
		}
	})
	if sk := m.Skill(m.removing); sk != nil {
		open := true
		settings.Confirm(c, "uninstall", &open, t("plugins_uninstall"), t("skills_remove_effect", "name", sk.Name), t("plugins_uninstall"), func(confirmed bool) {
			defer m.Refresh()
			m.removing = ""
			if !confirmed {
				return
			}
			if m.PackageActions != nil && m.PackageActions.Uninstall != nil {
				m.PackageActions.Uninstall(sk.ID, func(bool) {})
				m.removing = ""
				return
			}
			m.SkillList = slices.DeleteFunc(m.SkillList, func(x preview.Skill) bool { return x.ID == sk.ID })
		})
	}
}

// skillCard is the skill, where it came from, its update, switch and menu.
func (m *page) skillCard(c *ui.Context, s *settings.State, sk *preview.Skill) {
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	source := ""
	if sk.Package != "" || sk.BuiltIn {
		source = settings.SkillSource(c, sk)
	}
	busy := m.Busy[settings.BusyPackage+sk.ID]
	kit.CatalogResource(c, sk.ID, sk.Name, sk.Description, source, func() { kit.Tile(c, sk.Name, icons.BookOpen) }, func() { s.ShowDetails(settings.DetailSkill, sk.ID) }, func() {
		if busy {
			// Its update, import, switch or removal runs.
			kit.BusyAction(c, sk.Name).Key("busy")
		} else if sk.Update {
			kit.Action(c, icons.Download, t("settings_update"), false).Key("update").OnClick(func() {
				if m.PackageActions != nil && m.PackageActions.Update != nil {
					m.PackageActions.Update([]string{sk.ID})
					return
				}
				settings.PreviewNotice(c)
			})
		}
		enabled := ui.NewSignal(sk.Enabled)
		ui.Switch(enabled, "").Key("enabled").Label(t("plugins_enabled") + " " + sk.Name).Disabled(sk.BuiltIn || sk.Package != "" || busy).OnChange(func() {
			sk.Enabled = enabled.Peek()
			if m.PackageActions != nil && m.PackageActions.Toggle != nil {
				m.PackageActions.Toggle(sk.ID, sk.Enabled)
			}
			m.Refresh()
		})
		kit.MenuButton(c, "skill-menu-"+sk.ID, func(b ui.Element) {
			kit.IconLook(c, b, icons.EllipsisVertical, t("more"), "", 28, false)
		}, func(menu *kit.Menu) {
			if menu.Item(t("plugins_information")).Icon(icons.Info).Chosen() {
				s.ShowDetails(settings.DetailSkill, sk.ID)
			}
			if sk.BuiltIn {
				return
			}
			if sk.Package != "" {
				if menu.Item(t("skills_manage_package")).Icon(icons.Puzzle).Chosen() {
					s.Open(settings.Plugins)
				}
				return
			}
			if menu.Item(t("skill_source_reimport")).Icon(icons.RotateCw).Disabled(busy).Chosen() {
				if m.PackageActions != nil && m.PackageActions.ReimportSkill != nil {
					m.PackageActions.ReimportSkill(sk.ID)
				} else {
					settings.PreviewNotice(c)
				}
			}
			menu.Separator()
			if menu.Item(t("plugins_uninstall")).Icon(icons.Trash).Danger().Disabled(busy).Chosen() {
				m.removing = sk.ID
				m.Refresh()
			}
		}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
	})
}

// skillInstallDialog is the source as segments, then its fields; the preview
// fetches nothing.
func (m *page) skillInstallDialog(c *ui.Context) {
	e := &m.install
	if !e.open {
		return
	}
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("skills_install")
	input := func(key, label, hint string, v *string) {
		kit.Field(c, key, t(label), "", func() {
			value := ui.NewSignal(*v)
			ui.TextInput(value).OnChange(func() { *v = value.Peek() }).Placeholder(t(hint)).Key("input").Label(t(label)).Style(style.Width(style.Fill)).Disabled(e.pending)
		})
	}
	open := ui.NewSignal(e.open)
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown && e.open {
			e.open = false
			if e.pending && m.PackageActions != nil && m.PackageActions.CancelSkill != nil {
				m.PackageActions.CancelSkill()
			}
			m.Refresh()
		}
	})
	kit.Dialog(c, open, func(dialog ui.Element) {
		dialog.Key("skill-install").Style(style.Width(func() float32 { return settings.DialogWidth(c, 640) })).Label(title)

		kit.DialogHeader(c, title)
		kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(16)).Children(func() {
			source := ui.NewSignal(e.source)
			ui.Watch(source.Get, func(index, _ int) {
				if e.source == index {
					return
				}
				e.source = index
				m.Refresh()
			})
			kit.Segmented(c, "source", source, settings.Labels(c, skillSources), kit.SegmentedProps{Block: true, Natural: true, Disabled: e.pending}).Label(t("skill_source_origin")).Disabled(e.pending)
			switch e.source {
			case 0:
				ui.Text(t("skill_source_git_help")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				input("repository", "skills_repository", "skills_repository_hint", &e.repository)
				input("rev", "skills_revision", "skills_revision_hint", &e.rev)
				input("path", "skills_subdirectory", "skills_path_hint", &e.path)
			case 1:
				ui.Text(t("skill_source_skills_help")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				input("link", "skill_source_link", "skill_source_skills_hint", &e.link)
			case 2:
				ui.Text(t("skill_source_hub_help")).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				input("link", "skill_source_link", "skill_source_hub_hint", &e.link)
			default:
				key := "skill_source_choose_directory"
				if e.source == 4 {
					key = "skill_source_choose_archive"
				}
				kit.Secondary(c, t(key)).Key("choose").Style(style.AlignSelf(style.Start)).Disabled(e.pending).OnClick(func() {
					if m.PackageActions != nil && m.PackageActions.ChooseSkill != nil {
						generation, source := e.generation, e.source
						m.PackageActions.ChooseSkill(source, func(path string) {
							if generation == e.generation && e.open && e.source == source {
								e.path = path
								m.Refresh()
							}
						})
						return
					}
					settings.PreviewNotice(c)
				})
				if e.path != "" {
					ui.Text(e.path).Style(style.FontSize(kit.RowFont), style.Font("monospace"), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
				}
			}
		})
		settings.DialogFooter(c, t("plugins_install"), func() {
			defer m.Refresh()
			if m.PackageActions != nil && m.PackageActions.CancelSkill != nil {
				m.PackageActions.CancelSkill()
			}
			e.open = false
		}, func() {
			defer m.Refresh()
			if e.pending {
				return
			}
			if problem := e.Check(); problem != "" {
				kit.Toast(c, kit.Failed, t(problem))
				return
			}
			if m.PackageActions != nil && m.PackageActions.InstallSkill != nil {
				e.pending = true
				generation := e.generation
				m.PackageActions.InstallSkill(settings.SkillSourceDraft{Source: e.source, Repository: e.repository, Revision: e.rev, Path: e.path, Link: e.link}, func(ok bool) {
					if e.generation != generation {
						return
					}
					defer m.Refresh()
					e.pending = false
					if ok {
						e.open = false
					}
				})
				return
			}
			e.open = false
			settings.PreviewNotice(c)
		}, e.pending)
	})
}
