package application

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/desktop/exporter"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/live"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	_ "golang.org/x/image/webp"
)

func bindFiles(entry *desktopWindow, local protocol.NodeID, pause func() func()) {
	runtime := entry.live
	open := func(multiple bool, filters []mygo.FileFilter) func(func([]string)) {
		return func(selected func([]string)) {
			resume := callPause(pause)
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: entry.window, Title: i18n.In(i18n.Match(mygo.App.Locale()), "composer_attachment"), Multiple: multiple, Filters: filters})
			resume()
			if err != nil {
				runtime.Report(err)
				return
			}
			selected(paths)
		}
	}
	pick := func(multiple bool) func(func([]string)) { return open(multiple, nil) }
	pickOf := func(types viewapi.FileTypes, selected func([]string)) {
		open(true, []mygo.FileFilter{{Name: types.Name, Extensions: types.Extensions}})(selected)
	}
	openLocal := func(path string) {
		if err := mygo.Shell.OpenPath(path); err != nil {
			runtime.Report(err)
		}
	}
	runtime.SetNativeFileActions(live.NativeFileActions{LocalNode: local, RenderDocument: func(ctx context.Context, artifact protocol.ArtifactSummary, html string, done func([]byte, error)) {
		go func() { data, err := exporter.PreviewImage(ctx, entry.window, html); done(data, err) }()
	}, PickFile: pick(false), PickFiles: pick(true), PickFilesOf: pickOf, SaveFile: func(name string, selected func(string)) {
		resume := callPause(pause)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: entry.window, DefaultPath: name, CreateDirectories: true})
		resume()
		if err != nil {
			runtime.Report(err)
			return
		}
		selected(path)
	}, OpenLocal: openLocal, RevealLocal: func(path string) {
		if info, err := os.Stat(path); err != nil {
			runtime.Report(err)
		} else if info.IsDir() {
			openLocal(path)
		} else {
			mygo.Shell.ShowItemInFolder(path)
		}
	}, CopyImage: func(data []byte, mime string) {
		if mime != "image/png" {
			decoded, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				runtime.Report(err)
				return
			}
			var output bytes.Buffer
			if err = png.Encode(&output, decoded); err != nil {
				runtime.Report(err)
				return
			}
			data = output.Bytes()
		}
		if err := mygo.Clipboard.WriteImage(data); err != nil {
			runtime.Report(err)
		}
	}})
	runtime.SetWorkspaceNative(live.WorkspaceNative{Open: runtime.OpenWorkspaceExternal, Reveal: runtime.RevealWorkspaceFile, Download: runtime.DownloadWorkspaceFile, Insert: runtime.InsertWorkspaceReferences})
}
