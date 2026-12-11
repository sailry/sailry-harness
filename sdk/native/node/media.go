package node

import "github.com/sailry/sailry-harness/internal/node/moduleapi"

// MediaHost is available on live native module hosts. ResolveMedia returns a
// provider-qualified model reference that a task can persist across restarts.
// Provider credentials and transport configuration remain inside the Node.
type MediaHost = moduleapi.MediaHost

// CapabilityMediaHost is the optional input-aware native media API. Resolve
// checks support for the exact capability; it never falls back to a text
// route or account authorization. Input paths name validated local assets
// owned by the native caller, never paths supplied by a tool/client.
type CapabilityMediaHost = moduleapi.CapabilityMediaHost

// MediaOptionsHost is an optional extension of CapabilityMediaHost for native
// modules that pass sizing, resolution, multi-image reference lists, or
// dual-frame video parameters.
type MediaOptionsHost = moduleapi.MediaOptionsHost
