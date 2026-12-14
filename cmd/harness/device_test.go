package main

import (
	"bytes"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/buildprofile"
)

func TestDeviceBuildIsolation(t *testing.T) {
	t.Chdir("../..")
	for _, omit := range []string{"device", "remote,computer"} {
		p, err := buildprofile.Resolve(omit, false)
		if err != nil {
			t.Fatal(err)
		}
		if omit == "device" && !slices.Contains(p.Tags, "sailry_no_device") {
			t.Fatal(p.Tags)
		}
		for _, target := range []string{"./cmd/sailry-desktop", "./cmd/sailry-host"} {
			var log bytes.Buffer
			g, err := list(t.Context(), target, p.Tags, &log)
			if err != nil {
				t.Fatalf("%v: %s", err, log.String())
			}
			if paths := g.leaks(p); len(paths) != 0 {
				t.Fatalf("%s omitted %s but imported %v", target, omit, paths)
			}
			for _, name := range []string{"device", "computer", "remote"} {
				want := !slices.Contains(p.Omitted, name)
				if _, ok := g.packages[aliases[name]]; ok != want {
					t.Errorf("%s omit %s, got %s present=%t", target, omit, name, ok)
				}
			}
			if _, ok := g.packages[base+"internal/node/host"]; !ok {
				t.Errorf("%s omitted common host services", target)
			}
		}
	}
}
