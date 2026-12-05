package process

import (
	"runtime"
	"slices"
)

// sandboxDeniedHomeReads are sensitive credential paths under the user's real
// home directory that sandboxed commands and non-Full read-only file tools
// must never read.
var sandboxDeniedHomeReads = []string{
	".ssh",
	".gnupg",
	".aws",
	".azure",
	".kube",
	".docker",
	".gitconfig",
	".git-credentials",
	".config/git/credentials",
	".npmrc",
	".netrc",
	".pypirc",
	".cargo/credentials",
	".cargo/credentials.toml",
	".config/gh",
	".config/gcloud",
	".config/op",
}

// SandboxDeniedHomeReads returns a copy of sensitive home-relative credential
// paths denied to sandboxed commands and non-Full external file reads.
func SandboxDeniedHomeReads() []string {
	return slices.Clone(sandboxDeniedHomeReads)
}

// SandboxSupported reports whether the compiled platform has a workspace sandbox.
// A missing sandbox launcher still fails execution without broadening access.
func SandboxSupported() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "linux"
}
