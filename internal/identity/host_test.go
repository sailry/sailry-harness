package identity

import "testing"

func TestSuccessorHostRetainsOfficialNamespaceWithItsOwnFeed(t *testing.T) {
	t.Parallel()
	release := SuccessorHost("example/successor")
	if !release.Published() || release.Independent() || release.Package() != OfficialHost().Package() {
		t.Fatalf("successor Host did not retain the official installation namespace: %+v", release)
	}
	if release.Releases() != "https://api.github.com/repos/example/successor/releases" ||
		release.Downloads() != "https://github.com/example/successor/releases/download" {
		t.Fatalf("successor Host source = %q, %q", release.Releases(), release.Downloads())
	}
	if pkg := release.Package(); pkg.Name() != "sailry" || pkg.Binary() != "sailry-host" || pkg.Profile() != ".sailry-host" || pkg.LaunchAgent() != "ai.sailry.host" {
		t.Fatalf("successor Host package = %+v", pkg)
	}
	for _, invalid := range []string{"", "invalid", OfficialRepository, "SAILRY/SAILRY-HARNESS"} {
		panicked := false
		func() {
			defer func() { panicked = recover() != nil }()
			_ = SuccessorHost(invalid)
		}()
		if !panicked {
			t.Fatalf("SuccessorHost(%q) did not panic", invalid)
		}
	}
}

func TestIndependentHostCannotClaimOfficialProducts(t *testing.T) {
	t.Parallel()
	for _, repository := range []string{OfficialRepository, "SAILRY/SAILRY-HARNESS"} {
		if _, err := IndependentHost(repository, "fixture", "org.fixture.host"); err == nil {
			t.Fatalf("independent Host claimed official repository %q", repository)
		}
	}
	for _, namespace := range []struct{ name, agent string }{
		{"sailry", "org.fixture.host"}, {"fixture", "ai.sailry.host"}, {"sailry", "ai.sailry.host"},
	} {
		if _, err := IndependentHost("example/fork", namespace.name, namespace.agent); err == nil {
			t.Fatalf("independent Host claimed official namespace %+v", namespace)
		}
	}
	release, err := IndependentHost("example/fork", "fixture", "org.fixture.host")
	if err != nil || !release.Independent() || release.Package().Name() != "fixture" || release.Downloads() != "https://github.com/example/fork/releases/download" {
		t.Fatalf("independent Host = %+v, %v", release, err)
	}
}
