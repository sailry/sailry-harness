package live

import (
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/kernel"
)

type windowLifecycle struct {
	delivery              windowDelivery
	windowKit             *kernel.Kit
	nativeWindowResources []nativeWindowResource
}

type nativeWindowResource struct {
	beforeFrame func()
	afterFrame  func()
	close       func()
}

func (r *Runtime) bindNativeWindow(modules []kernel.Module) error {
	host := &windowViewHost{runtime: r}
	ctx := view.WithServices(r.ctx, host.services())
	if len(modules) > 0 {
		kit, err := kernel.Start(ctx, modules...)
		if err != nil {
			return err
		}
		r.windowKit = kit
	}
	r.App.BindWindowWithKit(ctx, r.windowKit)
	return nil
}

func (r *Runtime) frameNativeWindowResources() {
	for _, resource := range r.nativeWindowResources {
		if resource.beforeFrame != nil {
			resource.beforeFrame()
		}
	}
}

func (r *Runtime) finishNativeWindowResources() {
	for _, resource := range r.nativeWindowResources {
		if resource.afterFrame != nil {
			resource.afterFrame()
		}
	}
}

func (r *Runtime) closeNativeWindow() error {
	if r.parent != nil {
		return nil
	}
	if r.App != nil {
		r.App.CloseWindowBindings()
	}
	resources := r.nativeWindowResources
	r.nativeWindowResources = nil
	for _, resource := range resources {
		if resource.close != nil {
			resource.close()
		}
	}

	if kit := r.windowKit; kit != nil {
		r.windowKit = nil
		return kit.Close()
	}
	return nil
}
