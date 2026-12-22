package composer

import (
	"fmt"
	"hash/fnv"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The draft's options: the mode and permission menus, the project and
// worktree of the context bar, and the settings popover a narrow composer
// folds them into.

// Mode is how the agent works (WorkMode).
type Mode int

const (
	Code Mode = iota
	Plan
	Flagship
)

// Modes are the modes' copy, icons and tints, in the menu's order: Code
// neutral, Plan blue, Flagship violet.
var Modes = []choice{
	{"composer_mode_code", "composer_mode_code_description", icons.Code, [2]style.Color{}},
	{"composer_mode_plan", "composer_mode_plan_description", icons.ListChecks, theme.Tints[0]},
	{"composer_mode_flagship", "composer_mode_flagship_description", icons.Users, theme.Tints[1]},
}

// Permission is what the agent may do without asking.
type Permission int

const (
	AskFirst Permission = iota
	SmartAccess
	ProjectAccess
	FullAccess
)

// Permissions are the permission modes' copy, icons and tints: asking
// neutral, smart blue, project access teal, full access amber.
var Permissions = []choice{
	{"composer_permission_ask", "composer_permission_ask_description", icons.ShieldQuestion, [2]style.Color{}},
	{"composer_permission_smart", "composer_permission_smart_description", icons.ShieldCheck, theme.Tints[0]},
	{"composer_permission_project", "composer_permission_project_description", icons.Shield, theme.Tints[2]},
	{"composer_permission_full", "composer_permission_full_description", icons.ShieldAlert, theme.Tints[3]},
}

func (s *State) allowedPermissions() []Permission {
	if s.Project != "" {
		return []Permission{ProjectAccess, SmartAccess, FullAccess}
	}
	return []Permission{AskFirst, SmartAccess, FullAccess}
}

func (s *State) effectivePermission() Permission {
	if s.Permission < AskFirst || int(s.Permission) >= len(Permissions) {
		if s.Project != "" {
			return ProjectAccess
		}
		return AskFirst
	}
	if s.Project != "" && s.Permission == AskFirst {
		return ProjectAccess
	}
	if s.Project == "" && s.Permission == ProjectAccess {
		return SmartAccess
	}
	return s.Permission
}

// choice is a label over a description, with the icon and the tint of its
// row (kit.Choice); the zero tint is Kit's neutral one.
type choice struct {
	label, description string
	icon               *ui.SVG
	tint               [2]style.Color
}

// modeTint is the tint of a package's mode, which declares none: one of the
// colored theme.Tints (the last is the neutral gray, the built-in Code
// mode's) by the FNV hash of the mode's key, as kit.Tint chooses an emblem's,
// so a mode keeps its color and the packages' modes tell apart.
func modeTint(key string) [2]style.Color {
	h := fnv.New32a()
	h.Write([]byte(key))
	return theme.Tints[h.Sum32()%uint32(len(theme.Tints)-1)]
}

// subtle is Kit's Subtle trigger (crate::theme::subtle_button) with icon
// before its label in color.
func subtle(c *ui.Context, b ui.Element, icon *ui.SVG, label string, color style.Color) ui.Element {
	return kit.Subtle(c, b, kit.SubtleProps{Text: label, Icon: icon, Color: color})
}

// menuID names one of this composer's menus. Kit keeps a menu's open state
// by its ID for the whole window, and a split shows several composers: a
// name shared by them would open the menu in each.
func (s *State) menuID(name string) string {
	id, ok := s.menus[name]
	if !ok {
		if s.menus == nil {
			s.menus = map[string]string{}
		}
		id = fmt.Sprintf("composer-%p-%s", s, name)
		s.menus[name] = id
	}
	return id
}

// modeKeys are the built-in modes' keys, as Context.SelectMode takes them.
var modeKeys = []string{"code", "plan", "flagship"}

// activeMode is the package's mode the conversation runs in, nil while a
// built-in one does.
func activeMode(ctx *Context) *PluginMode {
	for i := range ctx.PluginModes {
		if ctx.PluginModes[i].Selected {
			return &ctx.PluginModes[i]
		}
	}
	return nil
}

// modeLook is the current mode's icon and label: the package's while one of
// its modes is chosen.
func (s *State) modeLook(c *ui.Context, ctx *Context) (*ui.SVG, string) {
	if m := activeMode(ctx); m != nil {
		icon := m.Icon
		if icon == nil {
			icon = Modes[s.Mode].icon
		}
		return icon, m.Label
	}
	m := Modes[s.Mode]
	return m.icon, i18n.T(c, m.label)
}

// modeHidden reports whether the mode and permission entries are left out.
func (ctx *Context) modeHidden() bool { return ctx.DiscussionOnly || ctx.HideModeControls }

// selectMode chooses a built-in mode, which ends a package's.
func (s *State) selectMode(ctx *Context, m Mode) {
	s.Mode = m
	s.Refresh(ToolbarPart)
	if ctx.SelectMode != nil {
		ctx.SelectMode(modeKeys[m])
	}
}

// cycleMode is Shift+Tab (CycleMode): the next of the built-in modes and
// then the packages' modes that can be chosen, round.
func (s *State) cycleMode(ctx *Context) {
	var plugins []PluginMode
	if ctx.SelectMode != nil {
		for _, m := range ctx.PluginModes {
			if !m.Disabled {
				plugins = append(plugins, m)
			}
		}
	}
	index := int(s.Mode)
	for i, m := range plugins {
		if m.Selected {
			index = len(Modes) + i
		}
	}
	next := (index + 1) % (len(Modes) + len(plugins))
	if next < len(Modes) {
		s.selectMode(ctx, Mode(next))
		return
	}
	ctx.SelectMode(plugins[next-len(Modes)].Key)
	s.Refresh(ToolbarPart)
}

// modeMenu is a pure icon button opening a menu of the modes as Kit's choice
// rows: the icon in its tinted tile, the description, a check on the chosen
// one. The packages' modes follow the built-in ones, each in its key's tint,
// a mode that cannot be chosen disabled (live/mode.rs).
func (s *State) modeMenu(c *ui.Context, ctx *Context) {
	icon, label := s.modeLook(c, ctx)
	active := activeMode(ctx)
	id := s.menuID("mode")
	kit.MenuButton(c, id, func(b ui.Element) {
		b.Key("mode")
		btn := kit.GhostLook(c, b.Disabled(ctx.Readonly), false).Label(label).Style(style.Size(32), style.Radius(16), style.TextColor(theme.Of(c).Foreground), style.Shrink(0), style.When(func() bool { return kit.MenuOpen(c, id) }, style.Background(theme.Of(c).Active))).Children(func() { ui.Icon(icon).Style(style.FontSize(16)) })
		kit.Tooltip(c, btn, label)
	}, func(menu *kit.Menu) {
		for i, m := range Modes {
			if menu.Item(i18n.T(c, m.label)).Description(i18n.T(c, m.description)).Icon(m.icon).Tint(m.tint).Checked(active == nil && Mode(i) == s.Mode).Chosen() {
				s.selectMode(ctx, Mode(i))
			}
		}
		for _, m := range ctx.PluginModes {
			icon := m.Icon
			if icon == nil {
				icon = icons.Bot
			}
			item := menu.Item(m.Label).Icon(icon).Tint(modeTint(m.Key)).Checked(m.Selected).Disabled(m.Disabled || ctx.SelectMode == nil)
			if m.Description != "" {
				item.Description(m.Description)
			}
			if item.Chosen() {
				ctx.SelectMode(m.Key)
				s.Refresh(ToolbarPart)
			}
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart, CheckRight: true})
}

// permissionMenu is a pure icon button (warning color for full access) over a
// menu of permissions scoped to the conversation: 4 tiers when bound to a
// project (ask, smart, project, full) and 3 tiers otherwise (ask, smart, full).
func (s *State) permissionMenu(c *ui.Context, ctx *Context) {
	active := s.effectivePermission()
	m := Permissions[active]
	label := i18n.T(c, m.label)
	id := s.menuID("permission")
	kit.MenuButton(c, id, func(b ui.Element) {
		b.Key("permission")
		btn := kit.GhostLook(c, b.Disabled(ctx.Readonly), false).Label(label).Style(style.Size(32), style.Radius(16), style.TextColor(permissionColor(theme.Of(c), active)), style.Shrink(0), style.When(func() bool { return kit.MenuOpen(c, id) }, style.Background(theme.Of(c).Active))).Children(func() { ui.Icon(m.icon).Style(style.FontSize(16)) })
		kit.Tooltip(c, btn, label)
	}, func(menu *kit.Menu) {
		for _, perm := range s.allowedPermissions() {
			choice := Permissions[perm]
			item := menu.Item(i18n.T(c, choice.label)).Description(i18n.T(c, choice.description)).Icon(choice.icon).Tint(choice.tint).Checked(perm == active)
			if perm == FullAccess {
				item.Warning()
			}
			if item.Chosen() {
				s.Permission = perm
				s.Refresh(ToolbarPart)
			}
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart, CheckRight: true})
}

// permissionColor is the permission control's color: the warning color for
// a permission that changes files without asking. The danger color stays
// for errors and destructive actions.
func permissionColor(p *theme.Palette, m Permission) style.Color {
	// Only full access carries the warning, on the trigger as in the menu.
	if m == FullAccess {
		return p.Warning
	}
	return p.Foreground
}

// project is the draft's project, nil for a chat without one.
func (s *State) project(ctx *Context) *Project {
	for i := range ctx.Projects {
		if ctx.Projects[i].ID == s.Project && (s.Host == "" || ctx.Projects[i].Host == s.Host) {
			return &ctx.Projects[i]
		}
	}
	return nil
}

type projectPickerBinding struct {
	window  *ui.Context
	ctx     *Context
	pending bool
}

// DynamicOn can mount the same draft's new bar before retiring the old one.
// Each bar owns its request, even when its trigger is replaced during layout.
func (s *State) bindProjectPicker(c *ui.Context, ctx *Context) {
	bar := &projectPickerBinding{window: c, ctx: ctx}
	s.projectPicker = bar
	ui.OnCleanup(func() {
		if s.projectPicker == bar {
			s.projectPicker = nil
		}
	})
}

func (s *State) OpenProjectPicker() {
	bar := s.projectPicker
	if bar == nil || bar.pending {
		return
	}
	locked := func() bool { return bar.ctx.Readonly || bar.ctx.LocationLocked || len(s.Attachments) > 0 }
	if locked() {
		return
	}
	bar.pending = true
	host, project := s.Host, s.Project
	bar.window.Post(func() {
		if s.projectPicker != bar {
			return
		}
		bar.pending = false
		if !locked() && s.Host == host && s.Project == project {
			kit.OpenMenu(bar.window, s.menuID("project"), true)
		}
	})
}

// Keep the trigger mounted across unrelated projections. A changed choice
// list must retire the old menu indices, even if the label did not change.
func (s *State) projectMenu(c *ui.Context, ctx *Context, actions Actions) {
	type choice struct{ host, id, name, branch string }
	type menu struct {
		host, project            string
		locked, disabled, hidden bool
		choices                  []choice
	}
	state := ui.NewMemoFunc(func() menu {
		s.observe(LocationPart)
		v := menu{host: s.Host, project: s.Project, locked: ctx.LocationLocked, disabled: ctx.Readonly || len(s.Attachments) > 0, hidden: ctx.LocationLocked && s.width > 0 && s.width < lockedProjectWidth}
		v.choices = make([]choice, len(ctx.Projects))
		for i, pr := range ctx.Projects {
			v.choices[i] = choice{host: pr.Host, id: pr.ID, name: pr.Name}
			if len(pr.Worktrees) > 0 {
				v.choices[i].branch = pr.Worktrees[0].Branch
			}
		}
		return v
	}, func(a, b menu) bool {
		return a.host == b.host && a.project == b.project && a.locked == b.locked && a.disabled == b.disabled && a.hidden == b.hidden && slices.Equal(a.choices, b.choices)
	})
	ui.Dynamic(func() {
		if !state.Get().hidden {
			s.projectButton(c, ctx, actions, toolbarForm)
		}
	})
}

// controlForm is where a location control shows (contributions Form): on
// the context bar, or as a row of the compact settings popover, which takes
// them below the icon width.
type controlForm int

const (
	toolbarForm controlForm = iota
	menuForm
)

// ContextButton is a control on the context bar: Kit's small round ghost
// button in the bar's muted color, 24 high, 8 at each end, a 14 icon and the
// label 4 apart, at most 192 wide; caret adds a menu's caret. The packages'
// context controls wear it too.
func ContextButton(c *ui.Context, b ui.Element, icon *ui.SVG, label string, selected, caret bool) ui.Element {
	return kit.GhostLook(c, b, selected).Label(label).Style(style.Height(24), style.PaddingX(8), style.Gap(4), style.Radius(12), style.MaxWidth(192), style.MinWidth(0), style.Shrink(1), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground })).Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), style.Shrink(0))
		kit.Level(c, ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), 14, label)
		if caret {
			ui.Icon(icons.ChevronDown).Style(style.FontSize(12), style.Shrink(0))
		}
	})
}

// ContextLabel is a fixed location on the context bar: a ContextButton's
// icon and label without its button, as an admitted session shows where it
// runs.
func ContextLabel(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	return ui.Row().Style(style.Height(24), style.PaddingX(8), style.Gap(4), style.MaxWidth(192), style.MinWidth(0), style.Shrink(1), style.Align(style.Center), style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).MutedForeground) })).Children(func() {
		ui.Icon(icon).Style(style.FontSize(14), style.Shrink(0))
		kit.Level(c, ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)), 14, label)
	})
}

// contextButton is a location control: on the context bar a ContextButton
// with a caret, in the settings popover a menu row.
func contextButton(c *ui.Context, b ui.Element, icon *ui.SVG, label string, form controlForm) ui.Element {
	if form == menuForm {
		return MenuRow(c, kit.GhostLook(c, b, false).Label(label), icon, label, theme.Of(c).Foreground, icons.ChevronRight)
	}
	return ContextButton(c, b, icon, label, false, true)
}

func WorkspaceContextButton(c *ui.Context, b ui.Element, icon *ui.SVG, label string, inMenu bool) ui.Element {
	form := toolbarForm
	if inMenu {
		form = menuForm
	}
	return contextButton(c, b, icon, label, form)
}

// chooseLocation changes only an unadmitted draft. Its attachments are
// staged on the selected Node.
func (s *State) chooseLocation(ctx *Context, host, project, worktree string) {
	if ctx.Readonly || ctx.LocationLocked || len(s.Attachments) > 0 {
		return
	}
	if host != s.Host {
		s.Host, s.Model, s.Team, s.MemberModels = host, "", "", nil
		s.Features, s.Effort = map[string]string{}, 2
	}
	s.Project, s.Worktree = project, worktree
	s.Refresh(LocationPart, ToolbarPart)
}

// projectButton locates a draft. Every project supplies its own host.
func (s *State) projectButton(c *ui.Context, ctx *Context, actions Actions, form controlForm) {
	icon, label := icons.Folder, i18n.T(c, "composer_no_project")
	if pr := s.project(ctx); pr != nil {
		icon, label = icons.Folder, pr.Name
	}
	locked := ctx.Readonly || ctx.LocationLocked || len(s.Attachments) > 0
	if ctx.LocationLocked && form == toolbarForm {
		ContextLabel(c, icon, label).Key("project")
		return
	}
	kit.MenuButton(c, s.menuID("project"), func(b ui.Element) {
		b.Key("project")
		contextButton(c, b.Disabled(locked), icon, label, form)
	}, func(m *kit.Menu) {
		for _, pr := range ctx.Projects {
			if m.Item(pr.Name).Icon(icons.Folder).Checked(pr.ID == s.Project && pr.Host == s.Host).Chosen() {
				if pr.ID == s.Project && pr.Host == s.Host {
					return
				}
				worktree := ""
				if len(pr.Worktrees) > 0 {
					worktree = pr.Worktrees[0].Branch
				}
				s.chooseLocation(ctx, pr.Host, pr.ID, worktree)
			}
		}
		if len(ctx.Projects) > 0 {
			m.Separator()
		}
		if m.Item(i18n.T(c, "project_add")).Icon(icons.Plus).Chosen() {
			actions.AddProject()
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart})
}

func (s *State) workspaceProjectMenu(c *ui.Context, ctx *Context) {
	type choice struct{ id, name string }
	type menu struct {
		show           bool
		node, selected string
		choices        []choice
	}
	current := ui.NewMemoFunc(func() menu {
		s.observe(LocationPart)
		picker := ctx.WorkspaceProject
		if picker == nil {
			return menu{}
		}
		v := menu{show: true, node: picker.Node, selected: picker.Selected}
		for _, p := range ctx.Projects {
			if p.Host == picker.Node {
				v.choices = append(v.choices, choice{p.ID, p.Name})
			}
		}
		return v
	}, func(a, b menu) bool {
		return a.show == b.show && a.node == b.node && a.selected == b.selected && slices.Equal(a.choices, b.choices)
	})
	ui.Dynamic(func() {
		if current.Get().show {
			s.workspaceProjectButton(c, ctx)
		}
	})
}

// workspaceProjectButton changes only what the caller's workspace shows.
func (s *State) workspaceProjectButton(c *ui.Context, ctx *Context) {
	picker := ctx.WorkspaceProject
	noProject := i18n.T(c, "composer_workspace_no_project")
	icon, label := icons.Inbox, noProject
	for _, project := range ctx.Projects {
		if project.Host == picker.Node && project.ID == picker.Selected {
			icon, label = icons.Folder, project.Name
			break
		}
	}
	kit.MenuButton(c, s.menuID("workspace-project"), func(b ui.Element) {
		b.Key("workspace-project")
		ContextButton(c, b, icon, label, false, true)
	}, func(m *kit.Menu) {
		// Equal choices can arrive with a new navigation callback.
		picker := ctx.WorkspaceProject
		if picker == nil {
			return
		}
		if m.Item(noProject).Icon(icons.Inbox).Checked(picker.Selected == "").Chosen() && picker.Selected != "" {
			picker.Select("")
			s.Refresh(LocationPart)
		}
		for _, project := range ctx.Projects {
			if project.Host != picker.Node {
				continue
			}
			selected := project.ID == picker.Selected
			if m.Item(project.Name).Icon(icons.Folder).Checked(selected).Chosen() && !selected {
				picker.Select(project.ID)
				s.Refresh(LocationPart)
			}
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart})
}

// hostButton sits beside the location choice for a projectless chat. A
// project's host is captured by the project and cannot be chosen separately.
func (s *State) hostButton(c *ui.Context, ctx *Context, form controlForm) {
	type choice struct {
		label, platform, selected string
		fixed, locked             bool
	}
	type menu struct {
		choice
		hosts []Host
	}
	current := ui.NewMemoFunc(func() menu {
		s.observe(LocationPart)
		if s.Project != "" || len(ctx.Hosts) < 2 {
			return menu{}
		}
		active := ctx.Hosts[0]
		for _, host := range ctx.Hosts {
			if host.ID == s.Host {
				active = host
				break
			}
		}
		v := choice{label: active.Name, platform: active.Platform, fixed: ctx.LocationLocked && form == toolbarForm}
		if v.fixed {
			return menu{choice: v}
		}
		s.observe(AttachmentsPart)
		v.selected = s.Host
		v.locked = ctx.Readonly || ctx.LocationLocked || len(s.Attachments) > 0
		return menu{v, slices.Clone(ctx.Hosts)}
	}, func(a, b menu) bool { return a.choice == b.choice && slices.Equal(a.hosts, b.hosts) })
	ui.Dynamic(func() {
		v := current.Get()
		if v.fixed {
			kit.Tooltip(c, ContextLabel(c, icons.Platform(v.platform), v.label).Key("host"), i18n.T(c, "composer_execution_host"))
			return
		}
		if len(v.hosts) == 0 {
			return
		}
		kit.MenuButton(c, s.menuID("host"), func(b ui.Element) {
			b.Key("host")
			button := contextButton(c, b.Disabled(v.locked), icons.Platform(v.platform), v.label, form)
			kit.Tooltip(c, button, i18n.T(c, "composer_execution_host"))
		}, func(m *kit.Menu) {
			for i, host := range v.hosts {
				selected := host.ID == v.selected || v.selected == "" && i == 0
				if m.Item(host.Name).Icon(icons.Platform(host.Platform)).Checked(selected).Disabled(host.Offline).Chosen() {
					s.chooseLocation(ctx, host.ID, "", "")
				}
			}
		}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart})
	})
}

// branchLabel is the worktree's branch as the inspection reads it: the
// branch, the short HEAD, or No branch.
func branchLabel(c *ui.Context, ctx *Context, worktree string) string {
	switch {
	case ctx.Repository.Branch != "":
		return ctx.Repository.Branch
	case ctx.Repository.Kind == Git:
		return i18n.T(c, "composer_branch_none")
	}
	return worktree
}

// worktreeMenu chooses the worktree of the project: its checkouts with a
// check, then New worktree. It is the bar's second control and shows only
// where there is a branch or worktree to choose: the project's folder is a
// Git repository. A chat without a project, a plain folder and a folder not
// yet inspected have none, and where a package's context control chooses the
// branch (Context.PackageBranch) that one shows instead.
func (s *State) worktreeMenu(c *ui.Context, ctx *Context, actions Actions, form controlForm) {
	// The trigger owns its popup. A new projection with the same location
	// must leave it mounted; changing the choices must retire the old indices.
	type location struct {
		host, project, name, path, label    string
		disabled, readonly, create, options bool
	}
	type menu struct {
		location
		trees []Worktree
	}
	state := ui.NewMemoFunc(func() menu {
		s.observe(LocationPart)
		pr := s.project(ctx)
		if pr == nil || ctx.Repository.Kind != Git || ctx.PackageBranch {
			return menu{}
		}
		disabled := ctx.Readonly || ctx.LocationLocked
		if s.ActivityCallbacks != nil && s.ActivityCallbacks.WorktreeEnabled != nil {
			disabled = ctx.Readonly || !s.ActivityCallbacks.WorktreeEnabled()
		}
		return menu{location{pr.Host, pr.ID, pr.Name, s.Worktree, branchLabel(c, ctx, s.Worktree),
			disabled, ctx.Readonly, !ctx.NoWorktreeCreate, ctx.WorktreeOptions != nil}, slices.Clone(pr.Worktrees)}
	}, func(a, b menu) bool { return a.location == b.location && slices.Equal(a.trees, b.trees) })
	ui.Dynamic(func() {
		v := state.Get()
		if v.label != "" {
			s.worktreeTrigger(c, ctx, actions, form, v.label, v.disabled, v.trees)
		}
	})
}

func (s *State) worktreeTrigger(c *ui.Context, ctx *Context, actions Actions, form controlForm, label string, disabled bool, trees []Worktree) {
	icon := icons.Folder
	for _, w := range trees {
		if w.Branch == s.Worktree && !w.Main {
			icon = icons.Network
		}
	}
	if disabled && !ctx.Readonly && form == toolbarForm {
		ContextLabel(c, icon, label).Key("worktree")
		return
	}
	kit.MenuButton(c, s.menuID("worktree"), func(b ui.Element) {
		b.Key("worktree")
		contextButton(c, b.Disabled(disabled), icon, label, form)
	}, func(m *kit.Menu) {
		pr := s.project(ctx)
		if pr == nil || !slices.Equal(pr.Worktrees, trees) {
			return
		}
		for _, w := range trees {
			name := w.Branch
			if s.ActivityCallbacks != nil && s.ActivityCallbacks.WorktreeLabel != nil {
				name = s.ActivityCallbacks.WorktreeLabel(w.Branch)
			}
			if w.Main {
				name = pr.Name
			}
			if m.Item(name).Checked(w.Branch == s.Worktree).Chosen() {
				if s.ActivityCallbacks != nil && s.ActivityCallbacks.Worktree != nil {
					s.ActivityCallbacks.Worktree(c, w.Branch)
				} else {
					s.Worktree = w.Branch
				}
				s.Refresh(LocationPart)
			}
		}
		if !ctx.NoWorktreeCreate || ctx.WorktreeOptions != nil {
			m.Separator()
		}
		if !ctx.NoWorktreeCreate {
			if m.Item(i18n.T(c, "location_create")).Icon(icons.Plus).Chosen() {
				actions.CreateWorktree()
			}
		}
		if ctx.WorktreeOptions != nil {
			m.DynamicTail(func(m *kit.Menu) {
				if ctx.WorktreeOptions != nil {
					ctx.WorktreeOptions(c, m)
				}
			})
		}
	}, kit.MenuOptions{At: style.AnchorTopStart, Self: style.AnchorBottomStart})
}

// next moves a selection among n rows, round at either end; -1 for none.
func next(n, selected int, reverse bool) int {
	switch {
	case n == 0:
		return -1
	case selected < 0 || selected >= n:
		if reverse {
			return n - 1
		}
		return 0
	case reverse:
		return (selected - 1 + n) % n
	}
	return (selected + 1) % n
}

// settingsPage is a page of the compact settings popover.
type settingsPage int

const (
	settingsMain settingsPage = iota
	settingsMode
	settingsPermission
)

// settingsButton is a round settings button whose popover holds the model
// controls over the mode and permission, each a row opening its page, and
// below the icon width the project and the worktree (composer/compact.rs:
// the model settings, then the composer's and the context's controls as
// menu rows).
func (s *State) settingsButton(c *ui.Context, ctx *Context, actions Actions) {
	p := theme.Of(c)
	narrow := s.width > 0 && s.width < iconWidth
	hint := i18n.T(c, "composer_settings")
	if ctx.modeHidden() {
		// A page left open before the scope changed is not shown.
		s.page = settingsMain
	} else {
		hint += " · " + i18n.T(c, Permissions[s.effectivePermission()].label)
	}
	open := ui.NewSignal(s.settings)
	b := kit.IconButton(c, icons.Settings2, hint, 32, false).Key("settings").Style(style.Radius(16), style.Shrink(0), style.When(open, style.Background(p.Active))).Disabled(ctx.Readonly)
	b.HasPopup(ui.PopupDialog).OnClick(func() {
		s.page, s.layer = settingsMain, layerMain
		open.Set(!open.Peek())
	})
	ui.Watch(open.Get, func(show, was bool) {
		s.settings = show
		if was && !show {
			s.Refresh(ToolbarPart)
		}
	})
	place := ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8}
	if ctx.modeHidden() {
		place.Align = style.End
	}
	kit.Popover(c, b, open, func(panel ui.Element) {
		s.mountModelPanel(open, func(page *modelPanel) {
			width := float32(panelWidth + 16)
			if s.page == settingsMain && len(ctx.Models) > 0 {
				width = s.popoverWidth(c, 8)
			}
			panel.Style(style.Padding(8), style.Width(width), style.Gap(4))
			if s.page == settingsMain {
				s.sizePopover(panel)
			}
			navigate := func(target settingsPage) {
				s.page = target
				page.changed.Notify()
			}
			// row_text: a 16 icon, the label, and a 16 chevron, 8 apart, in a
			// small ghost button 32 high.
			row := func(key string, icon *ui.SVG, label string, color style.Color, target settingsPage) {
				MenuRow(c, kit.Ghost(c, label, false).Key(key), icon, label, color, icons.ChevronRight).OnClick(func() { navigate(target) })
			}
			back := func() {
				label := i18n.T(c, "composer_back")
				MenuRow(c, kit.Ghost(c, label, false).Key("back"), icons.ChevronLeft, label, p.Foreground, nil).OnClick(func() { navigate(settingsMain) })
			}
			// option is a choice of a page, the row the permission menu has
			// (kit.ChoiceRow), selected while it is the one chosen.
			option := func(key string, o kit.Choice, pick func()) {
				b := ui.ButtonBase().Key(key).Label(o.Label).Style(style.Width(style.Fill)).AccessSelected(o.Checked).Disabled(o.Disabled)
				kit.ChoiceRow(c, b, o).Style(style.When(!o.Checked && !o.Disabled, style.Hover(style.Background(p.Hover)), style.Pressed(style.Background(p.Hover)))).OnClick(func() { pick(); navigate(settingsMain) })
			}
			switch s.page {
			case settingsPermission:
				back()
				active := s.effectivePermission()
				for _, perm := range s.allowedPermissions() {
					m := Permissions[perm]
					chosenPerm := perm
					option(m.label, kit.Choice{
						Label: i18n.T(c, m.label), Description: i18n.T(c, m.description), Icon: m.icon,
						Tint: m.tint, Checked: chosenPerm == active, Warning: chosenPerm == FullAccess,
					}, func() { s.Permission = chosenPerm })
				}
			default:
				activePerm := s.effectivePermission()
				pm := Permissions[activePerm]
				if len(ctx.Models) > 0 {
					page.controls(c, ctx, actions)
				} else if ctx.SelectModel != nil {
					label := i18n.T(c, "composer_select_model")
					kit.Ghost(c, label, false).Key("select-model").Style(style.Width(style.Fill), style.Height(32)).Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).OnClick(ctx.SelectModel)
				}
				// The model picker and the team list are pages of their own:
				// the menu's other rows wait under them until Back.
				if len(ctx.Models) > 0 && s.layer != layerMain {
					return
				}
				if !ctx.modeHidden() {
					row("permission-page", pm.icon, i18n.T(c, pm.label), permissionColor(p, activePerm), settingsPermission)
				}
				s.renderPluginControls(c, "composer", ControlMenu)
				if narrow && !ctx.HideExecutionLocation {
					s.projectButton(c, ctx, actions, menuForm)
					s.hostButton(c, ctx, menuForm)
					s.worktreeMenu(c, ctx, actions, menuForm)
					if ctx.CheckoutControl != nil {
						ctx.CheckoutControl(c, true)
					}
				}
			}
		})
	}, place)
}

// MenuRow is a control as a row of the settings popover (Form::Menu): a
// small ghost button 32 high and as wide as the panel, a 16 icon, the label
// and a 16 slot for the chevron, 8 apart.
func MenuRow[C style.ColorValue](c *ui.Context, b ui.Element, icon *ui.SVG, label string, color C, chevron *ui.SVG) ui.Element {
	return b.Style(style.Width(style.Fill), style.MinWidth(0), style.Height(32), style.PaddingX(8), style.Gap(8), style.Justify(style.Start), style.TextColor(color)).Children(func() {
		ui.Icon(icon).Style(style.FontSize(16), style.Shrink(0))
		kit.Level(c, ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.MinWidth(0)), 14, label)
		slot := ui.Box().Style(style.Size(16, 16), style.Shrink(0))
		if chevron != nil {
			slot.Children(func() { ui.Icon(chevron).Style(style.FontSize(16)) })
		}
	})
}
