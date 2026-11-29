package protocol

// Catalog contacts are native, project-independent discussions bound to one
// personal Bot or squad. A native product chooses which catalogs it exposes.
const (
	BotDeskAssociation   = "bot_desk"
	SquadDeskAssociation = "squad_desk"
)

func (a *ConversationAssociation) IsCatalogContact() bool {
	return a != nil && IsNativeDiscussionNamespace(a.Namespace) && (a.Kind == BotDeskAssociation || a.Kind == SquadDeskAssociation)
}
