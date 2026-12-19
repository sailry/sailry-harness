//go:build mygo1

package plugins

import (
	"encoding/json"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (binding *NativeBinding) renderPath(view *ui.Context, element NativeElement, _ func(), _ func(CallbackRef, json.RawMessage)) (ui.Element, error) {
	identity, props, err := nativeProps(element)
	if err != nil {
		return ui.Element{}, err
	}
	segments := nativeProp(props, "segments", []string{})
	disabled := nativeProp(props, "disabled", false)
	palette := theme.Of(view)
	path := ui.Row().Style(sty.Width(sty.Fill), sty.MinWidth(0), sty.Overflow(sty.Clip), sty.Gap(2), sty.Align(sty.Center)).Disabled(disabled)
	path.Children(func() {
		for index, segment := range segments {
			if index > 0 {
				ui.Icon(icons.ChevronRight).Key(-index).Style(sty.FontSize(13), sty.Shrink(0), sty.TextColor(palette.MutedForeground.Alpha(0.55)))
			}
			isCurrent := index+1 == len(segments)
			tone := palette.MutedForeground
			if isCurrent {
				tone = palette.Foreground
			}
			button := kit.Ghost(view, segment, false).Key(index).Style(sty.Height(24), sty.MinWidth(0), sty.Shrink(1), sty.Padding(0, 6), sty.Gap(4)).Disabled(disabled).Tooltip(segment)
			button.Children(func() {
				if index == 0 && segment == "/" {
					ui.Icon(icons.HardDrive).Style(sty.FontSize(13), sty.Shrink(0), sty.TextColor(tone))
				}
				ui.Text(segment).Style(sty.FontSize(kit.RowFont), sty.TextColor(tone), sty.MinWidth(0), sty.SingleLine(true))
			})
			button.OnClick(func() { binding.emit("control", map[string]any{"id": identity, "value": index}) })
		}
	})
	return path, nil
}
