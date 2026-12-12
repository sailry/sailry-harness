// Package controls shares the Desktop's themed settings controls with native pages.
package controls

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ChangeColumns = kit.ChangeColumns

func MeasureChangeColumns(c *ui.Context, added, removed int) ChangeColumns {
	return kit.MeasureChangeColumns(c, added, removed)
}

type SelectProps = kit.SelectProps
type SelectOption = kit.SelectOption
type ResultProps = kit.ResultProps
type SkeletonAnimation = kit.SkeletonAnimation
type SkeletonProps = kit.SkeletonProps

const (
	SkeletonFade   = kit.SkeletonFade
	SkeletonSweep  = kit.SkeletonSweep
	SkeletonStatic = kit.SkeletonStatic
)

func Skeleton(c *ui.Context, p SkeletonProps) ui.Element { return kit.Skeleton(c, p) }

func SkeletonAvatar(c *ui.Context, size float32, circle bool, a SkeletonAnimation) ui.Element {
	return kit.SkeletonAvatar(c, size, circle, a)
}

func Group(c *ui.Context, key any, title, description string, actions, body func()) {
	kit.Group(c, key, title, description, actions, body)
}

func Card(c *ui.Context, rows func()) ui.Element { return kit.Card(c, rows) }

// Frost gives el the desktop's in-page glass: a backdrop blur toned by
// base at tint, so a theme's window art shows through blurred. base is a
// palette token, taken as it shows over the window background. It falls
// back to the opaque base when the system asks for reduced transparency.
func Frost(c *ui.Context, el ui.Element, base ui.Color, tint float32) ui.Element {
	return kit.Frost(c, el, base, tint)
}

// Veil is base as a translucent fill at SurfaceTint without the frost's
// blur: for surfaces that are many and scroll, over a frosted container.
func Veil(c *ui.Context, base ui.Color) ui.Color { return kit.Veil(c, base) }

const (
	// CardTint is the surface cards' glass tint (settings, resource and
	// panel cards): the backdrop shows through clearly.
	CardTint = kit.CardTint
	// SurfaceTint is the composer's tint and Veil's alpha.
	SurfaceTint = kit.SurfaceTint
)

// Tone colors a badge.
type Tone = kit.Tone

const (
	Neutral = kit.Neutral
	Info    = kit.Info
	Caution = kit.Caution
)

// Alert is Kit's inline tonal message with an optional trailing action.
func Alert(c *ui.Context, key any, tone Tone, text string, action func()) ui.Element {
	return kit.Alert(c, key, tone, text, action)
}

// FormatTimestamp renders t as a compact standard wall-clock timestamp relative
// to the current local calendar: "15:04" today, "01-02 15:04" this year, or
// "2006-01-02 15:04" across years.
func FormatTimestamp(t time.Time) string {
	return kit.FormatTimestamp(t, time.Now())
}

// FormatTimestampAt renders t relative to now using FormatTimestamp's rules.
func FormatTimestampAt(t, now time.Time) string {
	return kit.FormatTimestamp(t, now)
}

// FormatTimestampMs formats a Unix millisecond timestamp using FormatTimestamp.
func FormatTimestampMs(unixMs int64) string {
	return kit.FormatTimestampMs(unixMs, time.Now())
}

// FormatAge renders t as a compact relative age ("45s", "12m", "1h", "2d").
func FormatAge(t time.Time) string {
	return kit.FormatAge(t, time.Now())
}

// FormatAgeAt renders t relative to now using FormatAge's rules.
func FormatAgeAt(t, now time.Time) string {
	return kit.FormatAge(t, now)
}

// FormatDuration formats an elapsed run duration (e.g. "9s", "1m05s", "1h02m05s").
func FormatDuration(d time.Duration) string {
	return kit.FormatDuration(d)
}

// QRCode renders a scannable QR code for payload inside a white frame.
func QRCode(c *ui.Context, key any, payload string, size float32) ui.Element {
	return kit.QRCode(c, key, payload, size)
}

// MarkdownVariant selects the visual typography scale for Markdown rendering.
type MarkdownVariant = kit.MarkdownVariant

// MarkdownProps configures read-only Markdown rendering.
type MarkdownProps = kit.MarkdownProps

const (
	MarkdownDocument = kit.Document
	MarkdownChat     = kit.Chat
)

// Markdown renders read-only CommonMark with Kit's themed code blocks, tables, and links.
func Markdown(c *ui.Context, src string, props MarkdownProps) ui.Element {
	return kit.Markdown(c, src, props)
}

// Badge is Kit's small pill label in a tone.
func Badge(c *ui.Context, text string, tone Tone) ui.Element { return kit.Badge(c, text, tone) }

// Tags are short facts about a record rendered as neutral badges in a row.
// Tag is one small rounded label in the emphasis color.
func Tag(c *ui.Context, text string) ui.Element     { return kit.Tag(c, text) }
func Tags(c *ui.Context, tags ...string) ui.Element { return kit.Tags(c, tags...) }

// IconBadge is a Badge led by a glyph.
func IconBadge(c *ui.Context, icon *ui.SVG, text string, tone Tone) ui.Element {
	return kit.IconBadge(c, icon, text, tone)
}

const (
	// PageTitleFont is the font size of a page's main heading.
	PageTitleFont = kit.PageTitleFont
	// DialogTitleFont is the font size of a modal dialog's title.
	DialogTitleFont = kit.DialogTitleFont
	// RowFont is the font size of a list row's title and description.
	RowFont = kit.RowFont
	// IconFont is the standard glyph size for inline and icon-button icons.
	IconFont = kit.IconFont
	// CaptionFont is the font size of quiet metadata such as timestamps and tags.
	CaptionFont = kit.CaptionFont
	// BadgeFont is the font size for compact badges and counts.
	BadgeFont = kit.BadgeFont
	// TitleGap is the vertical space between a row's title and description or tags.
	TitleGap = kit.TitleGap
	// CountFont is the label size of numeric badges.
	CountFont  = kit.CountFont
	PanelInset = kit.PanelInset
	// FormLabelGap separates a stacked label from its control.
	FormLabelGap = kit.FormLabelGap
	// FormFieldGap separates consecutive form fields.
	FormFieldGap = kit.FormFieldGap
)

// DashedBorder returns a clearly legible semantic border color for dashed
// empty-state boxes across dark and light themes.
func DashedBorder(p *theme.Palette) ui.Color { return kit.DashedBorder(p) }

// Floating applies the same frosted surface as the desktop's menus and popovers.
func Floating(c *ui.Context, el ui.Element) ui.Element { return kit.Floating(c, el) }

func SwitchRow(c *ui.Context, key any, title, description string, value *bool) bool {
	return kit.SwitchRow(c, key, title, description, value)
}

// FormSwitch renders a compact, rounded-bordered toggle field for forms and dialogs.
func FormSwitch(c *ui.Context, key any, title, description string, on *bool, disabled bool) bool {
	return kit.FormSwitch(c, key, title, description, on, disabled)
}

func WideRow(c *ui.Context, key any, title, description string, control func()) ui.Element {
	return kit.WideRow(c, key, title, description, control)
}

func SelectField(c *ui.Context, id string, chosen *string, props SelectProps) (ui.Element, bool) {
	return kit.SelectField(c, id, chosen, props)
}

func PrimaryBusy(c *ui.Context, label string, disabled, busy bool) ui.Element {
	return kit.PrimaryBusy(c, label, disabled, busy)
}

func Result(c *ui.Context, props ResultProps) ui.Element { return kit.Result(c, props) }

// EmptyBox renders a compact, centered empty-state placeholder inside a rounded
// dashed border, for overview cards, inspector tabs, panels, and dialogs.
func EmptyBox(c *ui.Context, key any, text string) ui.Element {
	return kit.EmptyBox(c, key, text)
}

func Entry(c *ui.Context, key any, content, control, actions func()) ui.Element {
	return kit.Entry(c, key, content, control, actions)
}

// MetaProps describes a title, its optional leading visual, inline content
// and description. DescriptionLines limits the description when positive.
type MetaProps = kit.MetaProps

// Meta draws a record's title and description at the theme's body size.
func Meta(c *ui.Context, props MetaProps) ui.Element { return kit.Meta(c, props) }

func Record(c *ui.Context, title, detail string) { kit.Record(c, title, detail) }

// TagRecord is Record with its facts as Tags under the title in place of a
// detail line.
func TagRecord(c *ui.Context, title string, tags ...string) { kit.TagRecord(c, title, tags...) }

// MediaTagRow is a media list record with Tags as its second line in place of a
// description. tile and badge may be nil.
func MediaTagRow(c *ui.Context, title string, tags []string, tile, badge func()) ui.Element {
	return kit.MediaTagRow(c, title, tags, tile, badge)
}

// LeadTagRow is a settings row with an optional leading icon slot and Tags
// after the title. lead and control may be nil.
func LeadTagRow(c *ui.Context, key any, lead func(), title string, tags []string, description string, control func()) ui.Element {
	return kit.LeadTagRow(c, key, lead, title, tags, description, control)
}

func Action(c *ui.Context, icon *ui.SVG, label string, disabled bool) ui.Element {
	return kit.Action(c, icon, label, disabled)
}

// RoleAvatar renders a role's avatar using its actual role ID and saved avatar
// ID. An empty or unrecognized avatar ID falls back to the default face in a
// color selected by the role ID.
func RoleAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	return kit.RoleAvatar(c, id, avatar, size)
}

// TeamAvatar renders a team's avatar using its actual team ID and saved avatar
// ID: the Bauhaus mark its seed generates, or for an empty or unrecognized
// avatar ID the one the team ID generates.
func TeamAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	return kit.TeamAvatar(c, id, avatar, size)
}

// SquadAvatar is how a squad shows everywhere: its members' animated Runeglow
// Flat avatars arranged in a compact cluster inside one square of size, or
// the mark its ID generates while it has no members.
func SquadAvatar(c *ui.Context, id string, members []string, size float32) ui.Element {
	return kit.SquadAvatar(c, id, members, size)
}

// SquadAvatarMoving is SquadAvatar with explicit motion for every member avatar.
func SquadAvatarMoving(c *ui.Context, id string, members []string, size float32, motion BotMotion) ui.Element {
	return kit.SquadAvatarMoving(c, id, members, size, motion)
}

// BauhausAvatar is the generated round mark (Boring Avatars' bauhaus) a
// seed draws in the theme's identicon colors, as teams show without a saved
// avatar: for a record with no profile of its own, such as a group chat.
func BauhausAvatar(c *ui.Context, seed string, size float32) ui.Element {
	return kit.BauhausAvatar(c, seed, size)
}

// AvatarPickerProps is what an AvatarPicker shows; Draw draws an avatar
// identifier, or the owner's default for "".
type AvatarPickerProps = kit.AvatarPickerProps

// AvatarPicker is an editor's avatar button: the avatar as it looks now,
// opening a popover of generated pictures, Default and Shuffle, to choose
// from. Choosing sets *avatar; the editor's Save stores it.
func AvatarPicker(c *ui.Context, key any, avatar *string, props AvatarPickerProps) ui.Element {
	return kit.AvatarPicker(c, key, avatar, props)
}

// AvatarSeed is the seed an avatar identifier names, false for "" or any
// other value.
func AvatarSeed(avatar string) (string, bool) { return protocol.RoleAvatarSeed(avatar) }

// BeamAvatar is the generated face a seed draws, as roles show by default.
func BeamAvatar(c *ui.Context, seed string, size float32) ui.Element {
	return kit.BeamAvatar(c, seed, size)
}

// BotMotion selects how a Runeglow Flat bot avatar animates.
type BotMotion = kit.BotMotion

const (
	BotStill    = kit.BotStill
	BotIdle     = kit.BotIdle
	BotUnread   = kit.BotUnread
	BotWorking  = kit.BotWorking
	BotSleeping = kit.BotSleeping
)

// BotAvatarFace selects what features are drawn on a Runeglow Flat bot avatar.
type BotAvatarFace = kit.BotAvatarFace

const (
	BotFaceDefault = kit.BotFaceDefault
	BotFaceEyes    = kit.BotFaceEyes
	BotFaceMouth   = kit.BotFaceMouth
	BotFaceNone    = kit.BotFaceNone
)

// BotAvatarState selects a Runeglow Flat bot avatar's pose and animation state.
type BotAvatarState = kit.BotAvatarState

const (
	BotStateDefault  = kit.BotStateDefault
	BotStateUnread   = kit.BotStateUnread
	BotStateWorking  = kit.BotStateWorking
	BotStateSleeping = kit.BotStateSleeping
)

// BotAvatarOptions configures a customizable Runeglow Flat animated bot avatar.
type BotAvatarOptions = kit.BotAvatarOptions

// BotAvatarCustom draws a customizable Runeglow Flat animated bot avatar.
func BotAvatarCustom(c *ui.Context, opts BotAvatarOptions) ui.Element {
	return kit.BotAvatarCustom(c, opts)
}

// BotAvatar draws a dynamic Runeglow Flat bot avatar; unknown values map
// deterministically to a Runeglow Flat shape and preset color.
func BotAvatar(c *ui.Context, avatar string, size float32) ui.Element {
	return kit.BotAvatar(c, avatar, size)
}

// BotAvatarMoving draws a Runeglow Flat bot avatar with explicit motion state.
func BotAvatarMoving(c *ui.Context, avatar string, size float32, motion BotMotion) ui.Element {
	return kit.BotAvatarMoving(c, avatar, size, motion)
}

// BotAvatarRadius is the corner radius of a portrait drawn at size, for a
// ring or frame that follows its circle.
func BotAvatarRadius(size float32) float32 { return kit.BotAvatarRadius(size) }

// ReplyingRing circles an avatar of diameter while its speaker is actively
// replying, without shifting surrounding layout.
func ReplyingRing(c *ui.Context, diameter float32, child func()) {
	kit.ReplyingRing(c, diameter, child)
}

// BotAvatarID is the avatar identifier of a shape in a color.
func BotAvatarID(shape, color string) string { return kit.BotAvatarID(shape, color) }

// ParseBotAvatar is the shape and color a bot avatar identifier names,
// false for any other value.
func ParseBotAvatar(avatar string) (shape, color string, ok bool) { return kit.ParseBotAvatar(avatar) }

// BotAvatarFor is the bot avatar a seed picks, stable for the seed.
func BotAvatarFor(seed string) string { return kit.BotAvatarFor(seed) }

// BotAvatarPickerProps is what a BotAvatarPicker shows.
type BotAvatarPickerProps = kit.BotAvatarPickerProps

// BotAvatarPicker is a Bot editor's avatar button, opening a moving
// preview, the shapes and the colors. Choosing sets *avatar.
func BotAvatarPicker(c *ui.Context, key any, avatar *string, props BotAvatarPickerProps) ui.Element {
	return kit.BotAvatarPicker(c, key, avatar, props)
}

// InspectorSpace is the space between an inspector pane's sections.
const InspectorSpace = kit.InspectorSpace

// InspectorSection is a section of an inspector pane: its title 14 muted
// with the count as a Tag when count > 0, over body. Sections are apart by
// InspectorSpace, never by rules; InspectorSections lays them out.
func InspectorSection(c *ui.Context, key, title string, count int, body func()) ui.Element {
	return kit.InspectorSection(c, key, title, count, body)
}

// InspectorSections lays an inspector pane's sections out InspectorSpace
// apart.
func InspectorSections(c *ui.Context, sections func()) ui.Element {
	return kit.InspectorSections(c, sections)
}

// ListRowProps is what a ListRow shows; ListRowAction is one of its
// trailing icon buttons.
type (
	ListRowProps  = kit.ListRowProps
	ListRowAction = kit.ListRowAction
)

// ListRow is a list record: the whole row opens it, filled on hover or
// keyboard focus, with Tags after the title, a right-aligned muted Meta, a
// muted Description of up to two lines, Below for its own controls, and
// trailing 28 DIP action buttons that show on hover or keyboard focus
// without moving the row. Rows go in a ListGroup.
func ListRow(c *ui.Context, key any, props ListRowProps) ui.Element {
	return kit.ListRow(c, key, props)
}

// ListGroup is the bordered card a list's rows sit in, edge to edge with
// separators between them.
func ListGroup(c *ui.Context, key any, rows func()) ui.Element { return kit.ListGroup(c, key, rows) }

// ListHeading is the muted heading over a ListGroup, as an inbox's day.
func ListHeading(c *ui.Context, text string) ui.Element { return kit.ListHeading(c, text) }
