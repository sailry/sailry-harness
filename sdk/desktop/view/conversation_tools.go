package view

import "github.com/sailry/sailry-harness/internal/desktop/viewapi"

type (
	ActionCard               = viewapi.ActionCard
	CardAction               = viewapi.CardAction
	CardButton               = viewapi.CardButton
	CardRow                  = viewapi.CardRow
	CardTone                 = viewapi.CardTone
	ChipStrip                = viewapi.ChipStrip
	MediaGrid                = viewapi.MediaGrid
	MediaTile                = viewapi.MediaTile
	ConversationToolObserver = viewapi.ConversationToolObserver
	ConversationToolHistory  = viewapi.ConversationToolHistory
	ConversationToolCall     = viewapi.ConversationToolCall
)

const (
	CardToneNeutral = viewapi.CardToneNeutral
	CardToneInfo    = viewapi.CardToneInfo
	CardToneSuccess = viewapi.CardToneSuccess
	CardToneWarning = viewapi.CardToneWarning
	CardToneDanger  = viewapi.CardToneDanger
)

// IsLegacyPackage recognizes a captured official package by its immutable content.
func IsLegacyPackage(name, digest string) bool { return viewapi.IsLegacyPackage(name, digest) }
