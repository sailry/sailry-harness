package panel

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (pr *Project) editorCloseDialog(c *ui.Context) {
	type closing struct {
		request          *editorCloseRequest
		saving, writable bool
	}
	ui.Watch(func() *editorCloseRequest {
		pr.updates.read()
		r := pr.closing
		if r != nil && r.open {
			item := pr.Files.items[r.path]
			if item == nil || r.saving && !item.documentState().saving && !item.dirty {
				return r
			}
		}
		return nil
	}, func(request, _ *editorCloseRequest) {
		if request != nil && pr.closing == request && request.open {
			pr.finishEditorClose(request)
		}
	})
	ui.DynamicOn(func() closing {
		pr.updates.read()
		r := pr.closing
		if r == nil || !r.open {
			return closing{}
		}
		item := pr.Files.items[r.path]
		return closing{r, item != nil && item.documentState().saving, item != nil && pr.fileWritable(item)}
	}, func(info closing) {
		request := info.request
		if request == nil {
			return
		}
		item := pr.Files.items[request.path]
		if item == nil || info.saving || request.saving && !item.dirty {
			return
		}
		state := item.documentState()
		request.saving = false
		buttons := []string{i18n.T(c, "settings_cancel"), i18n.T(c, "files_discard")}
		defaultButton := 1
		if pr.fileWritable(item) && pr.Actions.SaveFile != nil {
			buttons = append(buttons, i18n.T(c, "files_save"))
			defaultButton = 2
		}
		kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
			return kit.Confirmation{
				Title:   i18n.T(c, "files_discard_title"),
				Message: strings.Join([]string{request.path, i18n.T(c, "files_discard_description")}, "\n\n"),
				Buttons: buttons, Default: defaultButton, Destructive: []int{1},
			}
		}, func(answer int) {
			if pr.closing != request || !request.open {
				return
			}
			defer pr.Refresh()
			switch answer {
			case 0:
				request.open = false
			case 1:
				item.dirty = false
				pr.finishEditorClose(request)
			case 2:
				request.saving = true
				pr.Actions.SaveFile(c, request.path, item.draftText())
			}
			if !request.open && !state.saving && pr.closing == request {
				pr.closing = nil
			}
		})
	})
}
