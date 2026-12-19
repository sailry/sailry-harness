package application

// pluginLinkDelivery runs on the main thread. An empty target only raises the
// window, as for a second launch from the taskbar.
type pluginLinkDelivery struct {
	scheme, initial string
	useArgs         bool
	pending         []string
	show            func(string)
}

func newPluginLinkDelivery(scheme string, options startupOptions, platform string, packaged bool) pluginLinkDelivery {
	d := pluginLinkDelivery{useArgs: platform == "windows" || !packaged}
	if scheme != "" && !options.Preview && !options.Demo && options.DataDir == "" {
		d.scheme, d.initial = scheme, options.pluginInstall
	}
	return d
}

func (d *pluginLinkDelivery) ready(show func(string)) {
	d.show = show
	if d.scheme != "" && d.initial != "" {
		show(d.initial)
	}
	for _, target := range d.pending {
		show(target)
	}
	d.pending = nil
}

func (d *pluginLinkDelivery) deliver(target string) {
	if d.show == nil {
		d.pending = append(d.pending, target)
		return
	}
	d.show(target)
}

func (d *pluginLinkDelivery) secondInstance(args []string) {
	// Windows shell activations always arrive as argv. MyGo may also replay
	// that same argv as OnOpenURL; use only the former, even in release builds.
	if d.useArgs && len(args) == 1 {
		d.deliver(pluginInstallTarget(d.scheme, args[0]))
		return
	}
	d.deliver("")
}

func (d *pluginLinkDelivery) openURL(raw string) {
	target := pluginInstallTarget(d.scheme, raw)
	if target == "" {
		return
	}
	// Only the launch replay is redundant, not every future click on it.
	if target == d.initial {
		d.initial = ""
		return
	}
	d.deliver(target)
}
