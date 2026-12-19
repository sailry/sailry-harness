// Package shell hosts native views without starting a Node, storage, remote
// services, a model or a workbench. Use sdk/desktop for the complete product.
package shell

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

// View builds a module in the window's current context. On MyGo 1.0 it
// mounts once; bind changing values to signals rather than polling them.
type View func(*ui.Context)

// Options selects a view by its kernel contribution name. With no Root the
// shell renders only the theme surface. Each launch owns its own module Kit.
type Options struct {
	Title         string
	Width, Height int
	Root          string
	Modules       []kernel.Module
}

type Window struct {
	kit  *kernel.Kit
	root View
}

// Mount assembles a window without opening a native surface. Hosts can mount
// the result in their own MyGo window or render it in an offscreen test.
func Mount(ctx context.Context, o Options) (*Window, error) {
	k, err := kernel.Start(ctx, o.Modules...)
	if err != nil {
		return nil, err
	}
	w := &Window{kit: k}
	if o.Root != "" {
		w.root, _ = kernel.Lookup[View](k, o.Root)
		if w.root == nil {
			return nil, errors.Join(errors.New("shell root view not registered: "+o.Root), k.Close())
		}
	}
	return w, nil
}

func (w *Window) Close() error { return w.kit.Close() }

// Run owns one native window and the application main loop. Call on the main
// thread. An embedding application should use Mount and call Close itself.
func Run(o Options) (err error) {
	w, err := Mount(context.Background(), o)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{Title: o.Title, Width: o.Width, Height: o.Height, Content: w.content()})
		win.OnClosed(mygo.App.Quit)
	})
	return mygo.App.Run()
}
