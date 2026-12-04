// Package native connects product-owned pages to the shared Desktop workspace.
package native

import (
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Assembly = shell.Assembly
type Module = shell.Module
type PluginControlReplacement = shell.PluginControlReplacement
type Page = shell.Page
type NativePage = shell.NativePage
type WorkspaceSlots = shell.WorkspaceSlots
type WindowContext = shell.WindowContext
type WindowBinding = shell.WindowBinding

// SidebarSection, SidebarSectionRow and NewSessionEntry are what a page's
// WindowBinding adds to the conversation sidebar and its New session menu.
type (
	SidebarSection    = shell.SidebarSection
	SidebarSectionRow = shell.SidebarSectionRow
	SidebarMenuEntry  = shell.SidebarMenuEntry
	NewSessionEntry   = shell.NewSessionEntry
)
type Feature = shell.Feature
type App = shell.App
type Project = panel.Project

const (
	HeaderHeight = shell.HeaderHeight
	RailWidth    = shell.RailWidth
	NavWidth     = shell.NavWidth

	ConversationPage = shell.ConversationPage
	FilesPage        = shell.FilesPage
	GitPage          = shell.GitPage
	Changes          = panel.Changes
	UsagePageGit     = protocol.FeatureUsePageGit
)

func Assemble(modules ...Module) Assembly { return shell.Assemble(modules...) }

// DefaultPage configures the assembly's initial landing page and pins it first
// on the rail when registered as a visible workspace page.
func DefaultPage(page Page) Module {
	return func(a *Assembly) { a.DefaultPage = page }
}

// DisableStandaloneChats hides projectless standalone conversations from the
// conversation sidebar so ConversationPage serves strictly as a Projects view.
func DisableStandaloneChats() Module {
	return func(a *Assembly) { a.DisableStandaloneChats = true }
}

// NewPreview opens an isolated fixture window without models, tools or user data.
func NewPreview(assembly Assembly) *App { return shell.NewWithAssembly(preview.Load(), assembly) }
