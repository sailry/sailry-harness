package application

import (
	"slices"
	"strings"
	"testing"
)

func TestPluginInstallLinkStartup(t *testing.T) {
	const prefix = "example-app://plugin-install?id="
	const id = "fixture.plugin-1"
	opt := Options{PluginInstallScheme: "example-app"}
	if got := pluginInstallTarget(opt.PluginInstallScheme, prefix+id); got != id {
		t.Fatalf("plugin ID = %q", got)
	}
	if args, err := prepareStartup([]string{prefix + id}, opt); err != nil || args.pluginInstall != id || args.DataDir != "" || args.Preview || args.Demo {
		t.Fatalf("cold launch = %+v, %v", args, err)
	}
	for _, raw := range []string{
		"https://plugin-install?id=fixture", "example-app://other?id=fixture",
		"example-app://plugin-install//?id=fixture", "example-app://user@plugin-install?id=fixture",
		"example-app://plugin-install/path?id=fixture", "example-app://plugin-install%2f?id=fixture",
		"example-app://plugin-install:80/?id=fixture", "example-app://plugin-install/?id=fixture&node=other",
		"example-app://plugin-install?url=http://example.test/file", prefix,
		prefix + "../fixture", prefix + "fixture%2fhost", prefix + "fixture#fragment",
		prefix + "fixture&id=other", prefix + "fixture&url=https://example.test/file",
		prefix + "fixture&node=other", prefix + "fixture\n", prefix + strings.Repeat("a", 65),
	} {
		if got := pluginInstallTarget(opt.PluginInstallScheme, raw); got != "" {
			t.Errorf("accepted %q as %q", raw, got)
		}
		if _, err := prepareStartup([]string{raw}, opt); err == nil {
			t.Errorf("accepted launch argument %q", raw)
		}
	}
	if _, err := prepareStartup([]string{prefix + id}, Options{}); err == nil {
		t.Error("accepted link without a product scheme")
	}
	for _, flag := range []string{"--preview", "--demo", "--data-dir=other", prefix + id} {
		if _, err := prepareStartup([]string{flag, prefix + id}, opt); err == nil {
			t.Errorf("accepted mixed launch arguments including %q", flag)
		}
	}
}

func TestPluginInstallWindowsDelivery(t *testing.T) {
	const scheme = "sailry-code"
	const link = "sailry-code://plugin-install?url=https%3a%2f%2fcdn.sailry.dux.plus%2fplugins%2flingfan-compute%2flatest%2flingfan-compute.zip"
	const target = "https://cdn.sailry.dux.plus/plugins/lingfan-compute/latest/lingfan-compute.zip"
	shellLink := strings.Replace(link, "plugin-install?", "plugin-install/?", 1)
	opts, err := prepareStartup([]string{shellLink}, Options{PluginInstallScheme: scheme})
	if err != nil || opts.pluginInstall != target {
		t.Fatalf("cold start: %q, %v", opts.pluginInstall, err)
	}
	d := newPluginLinkDelivery(scheme, opts, "windows", true)
	var got []string
	show := func(id string) { got = append(got, id) }
	d.secondInstance([]string{scheme + "://plugin-install/?id=notes"})
	d.ready(show)
	d.secondInstance([]string{link})
	d.secondInstance([]string{shellLink})
	if !slices.Equal(got, []string{target, "notes", target, target}) {
		t.Fatalf("cold, queued and repeated activations: %q", got)
	}
	got = nil
	d.secondInstance(nil)
	d.secondInstance([]string{link, "--demo"})
	d.secondInstance([]string{link + "&node=remote"})
	for _, disabled := range []pluginLinkDelivery{
		newPluginLinkDelivery("", opts, "windows", true),
		newPluginLinkDelivery(scheme, startupOptions{Preview: true}, "windows", true),
		newPluginLinkDelivery(scheme, startupOptions{Demo: true}, "windows", true),
		newPluginLinkDelivery(scheme, startupOptions{DataDir: "isolated"}, "windows", true),
	} {
		disabled.ready(show)
		disabled.secondInstance([]string{link})
	}
	if !slices.Equal(got, []string{"", "", "", "", "", "", ""}) {
		t.Fatalf("expected window activation only: %q", got)
	}
}

func TestPluginInstallNativeReplay(t *testing.T) {
	const raw = "example-app://plugin-install?id=notes"
	d := pluginLinkDelivery{scheme: "example-app", initial: "notes"}
	var got []string
	d.ready(func(id string) { got = append(got, id) })
	d.openURL(raw)
	d.secondInstance([]string{raw})
	d.openURL(raw)
	d.openURL(raw)
	if !slices.Equal(got, []string{"notes", "", "notes", "notes"}) {
		t.Fatalf("launch replay or later click mishandled: %q", got)
	}
}

func TestPluginInstallArchiveLink(t *testing.T) {
	const prefix = "example-app://plugin-install?url="
	opt := Options{PluginInstallScheme: "example-app"}
	for raw, want := range map[string]string{
		"https://example.test/plugin.zip":                                   "https://example.test/plugin.zip",
		"https%3A%2F%2Fcdn.example.test%2Fdownload%3Fv%3D2%26key%3Da%252Bb": "https://cdn.example.test/download?v=2&key=a%2Bb",
	} {
		args, err := prepareStartup([]string{prefix + raw}, opt)
		if err != nil || args.pluginInstall != want || args.DataDir != "" {
			t.Fatalf("archive launch = %+v, %v", args, err)
		}
	}
	for _, bad := range []string{"", "file:///tmp/plugin.zip", "https://127.0.0.1/a", "https://host.example/a&url=https://other.example/a", "https://host.example/a&id=other", "https://user@host.example/a", "https://host.example/a#foo", "https://host.example/%0a", "%zz", "https://host.example/a&node=test"} {
		if _, err := prepareStartup([]string{prefix + bad}, opt); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
