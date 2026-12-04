package native

import "github.com/sailry/sailry-harness/internal/desktop/shell"

type LinkKind = shell.LinkKind
type LinkRoute = shell.LinkRoute
type LinkTarget = shell.LinkTarget
type LinkFileDestination = shell.LinkFileDestination
type LinkActions = shell.LinkActions
type LinkHandler = shell.LinkHandler
type LinkScope = shell.LinkScope
type LinkContribution = shell.LinkContribution
type LinkContributionOptions = shell.LinkContributionOptions
type LinkDecoration = shell.LinkDecoration
type LinkDecorationFunc = shell.LinkDecorationFunc
type LinkSchemeSpec = shell.LinkSchemeSpec

const (
	LinkScheme          = shell.LinkScheme
	LinkReference       = shell.LinkReference
	LinkFile            = shell.LinkFile
	LinkDirectory       = shell.LinkDirectory
	LinkPage            = shell.LinkPage
	LinkDefaultPriority = shell.LinkDefaultPriority
)
