package application

import (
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
		"example-app://plugin-install/?id=fixture", "example-app://user@plugin-install?id=fixture",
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
