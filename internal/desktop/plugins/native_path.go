package plugins

import (
	"encoding/json"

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
	path := ui.Row(view).FillWidth().MinWidth(0).Clip().Gap(2).AlignItems(ui.Center).Disabled(disabled)
	path.Children(func() {
		for index, segment := range segments {
			if index > 0 {
				ui.Icon(view.Key(-index), icons.ChevronRight).FontSize(13).Shrink(0).TextColor(palette.MutedForeground.Alpha(0.55))
			}
			isCurrent := index+1 == len(segments)
			tone := palette.MutedForeground
			if isCurrent {
				tone = palette.Foreground
			}
			button := kit.Ghost(view.Key(index), segment, false).Height(24).MinWidth(0).Shrink(1).Padding(0, 6).Gap(4).Disabled(disabled).Tooltip(segment)
			button.Children(func() {
				if index == 0 && segment == "/" {
					ui.Icon(view, icons.HardDrive).FontSize(13).Shrink(0).TextColor(tone)
				}
				label := ui.Text(view, segment).FontSize(13).TextColor(tone).MinWidth(0).SingleLine()
				if isCurrent {
					label.FontWeight(500)
				}
			})
			button.OnClick(func() { binding.emit("control", map[string]any{"id": identity, "value": index}) })
		}
	})
	return path, nil
}
