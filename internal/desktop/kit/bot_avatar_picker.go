package kit

const (
	botPickerShape   = 38
	botPickerColumns = 7
)

// BotAvatarPickerProps is what a BotAvatarPicker shows. Default is the
// avatar "" stands for, which the preview draws and a first choice of
// portrait starts from; the labels are localized by the caller.
type BotAvatarPickerProps struct {
	Label    string // the trigger's accessible name, as "Avatar"
	None     string // the default choice, as "Default"
	Shuffle  string // the button that picks a random shape & color
	Default  string
	Disabled bool
}
