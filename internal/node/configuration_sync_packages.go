package node

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const syncPackageChunk = 1 << 20
const maxSyncArchive = plugins.MaxPackageBytes + 16<<20

var syncPackageUnavailable = &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "matching plugin package is unavailable"}
var syncPackageInvalid = &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "plugin package verification failed"}

func packageStatement(source protocol.NodeID, p store.ConfigurationPlugin) []byte {
	// Sign only the public immutable identity, scoped to this protocol.
	b, _ := json.Marshal(struct {
		Domain       string
		Source       protocol.NodeID
		Name, Digest string
		Version      *string
	}{"sailry.configuration-sync.package.v1", source, p.Name, p.Digest, p.Version})
	return b
}

func (node *Node) signSyncPackages(doc *store.ConfigurationDocument) {
	if len(doc.Plugins) == 0 {
		return
	}
	seed := node.profile.Identity.SecretKey()
	private := ed25519.NewKeyFromSeed(seed[:])
	defer clear(private)
	clear(seed[:])
	for i, p := range doc.Plugins {
		doc.Plugins[i].Signature = ed25519.Sign(private, packageStatement(doc.Node, p))
	}
}

type syncPackageArchive struct {
	file  *os.File
	size  int64
	timer *time.Timer
	used  time.Time
}
type syncPackageArchives struct {
	mu       sync.Mutex
	archives map[string]*syncPackageArchive
	closed   bool
}

func (c *syncPackageArchives) discard(digest string) {
	a := c.archives[digest]
	if a != nil {
		delete(c.archives, digest)
		a.timer.Stop()
		a.file.Close()
		os.Remove(a.file.Name())
	}
}
func (c *syncPackageArchives) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for key := range c.archives {
		c.discard(key)
	}
}

func (c *syncPackageArchives) read(ctx context.Context, manager *plugins.Manager, ref protocol.PluginReference, offset int64) (protocol.ConfigurationSyncReply, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var reply protocol.ConfigurationSyncReply
	if c.closed {
		return reply, context.Canceled
	}
	a := c.archives[ref.Digest]
	if a == nil {
		if len(c.archives) >= 4 {
			var oldest string
			for key, value := range c.archives {
				if oldest == "" || value.used.Before(c.archives[oldest].used) {
					oldest = key
				}
			}
			c.discard(oldest)
		}
		f, err := os.CreateTemp("", "sailry-sync-*.zip")
		if err != nil {
			return reply, err
		}
		if err = manager.WriteSyncArchive(ctx, ref, f); err != nil {
			f.Close()
			os.Remove(f.Name())
			return reply, syncPackageUnavailable
		}
		size, err := f.Seek(0, io.SeekCurrent)
		if err != nil || size <= 0 || size > maxSyncArchive {
			f.Close()
			os.Remove(f.Name())
			return reply, syncPackageInvalid
		}
		a = &syncPackageArchive{file: f, size: size}
		if c.archives == nil {
			c.archives = map[string]*syncPackageArchive{}
		}
		c.archives[ref.Digest] = a
		a.timer = time.AfterFunc(time.Minute, func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.archives[ref.Digest] == a {
				c.discard(ref.Digest)
			}
		})
	}
	if offset < 0 || offset >= a.size || offset%syncPackageChunk != 0 {
		return reply, syncPackageInvalid
	}
	a.used = time.Now()
	a.timer.Reset(time.Minute)
	reply.Size = a.size
	reply.Chunk = make([]byte, min(int64(syncPackageChunk), a.size-offset))
	_, err := a.file.ReadAt(reply.Chunk, offset)
	return reply, err
}

func (node *Node) serveSyncPackage(ctx context.Context, caller protocol.NodeID, input protocol.ConfigurationSyncRequest) (protocol.ConfigurationSyncReply, error) {
	var ref protocol.PluginReference
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		peer, err := store.SyncPeer(ctx, db, node.ID(), caller, "executor")
		if err != nil {
			return err
		}
		if !plugins.ValidateName(input.Package) {
			return syncPackageUnavailable
		}
		info, err := store.ReadPlugin(store.WithUser(ctx, peer.User), db, input.Package)
		if err != nil {
			return err
		}
		if info == nil || info.Summary.Digest != input.Digest {
			return syncPackageUnavailable
		}
		ref = plugins.PackageReference(*info)
		return nil
	})
	if err != nil {
		return protocol.ConfigurationSyncReply{}, err
	}
	return node.syncRuntime.archives.read(ctx, node.plugins.manager, ref, input.Offset)
}

func (node *Node) stageSyncPackages(ctx context.Context, peer store.ConfigurationSyncPeer, doc store.ConfigurationDocument) (store.ConfigurationTargets, error) {
	targets := store.ConfigurationTargets{Plugins: map[string]map[string]string{}, Packages: map[string]protocol.PluginInfo{}}
	ctx = node.pluginContext(ctx)
	for _, p := range doc.Plugins {
		digest, err := hex.DecodeString(p.Digest)
		if !plugins.ValidateName(p.Name) || err != nil || len(digest) != 32 || !ed25519.Verify(peer.Peer[:], packageStatement(peer.Peer, p), p.Signature) {
			return targets, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin package signature is invalid"}
		}
		ref := protocol.PluginReference{Name: p.Name, Digest: p.Digest}
		manager := node.plugins.manager
		info, err := manager.CapturedInfo(ctx, ref)
		if err != nil {
			switch {
			case p.Market && p.Version != nil:
				var selection protocol.PluginCatalogSelection
				selection, err = manager.InspectOfficial(ctx, p.Name, p.Version, false)
				if err == nil && selection.Info.Summary.Digest == p.Digest {
					info, err = manager.InstallOfficial(ctx, selection)
				}
			case p.Registry != nil:
				info, err = manager.InstallRegistry(ctx, *p.Registry, p.Name)
			case p.Repository != nil && p.RepositorySkill:
				info, err = manager.InstallRepositorySkill(ctx, p.Repository.Source, p.Repository.Path, p.Name)
			case p.Repository != nil:
				selection := protocol.PluginCatalogSelection{Source: p.Repository.Source, Path: p.Repository.Path}
				selection.Info.Summary.Name, selection.Info.Summary.Version, selection.Info.Summary.Digest = p.Name, p.Version, p.Digest
				info, err = manager.InstallRepository(ctx, selection)
			}
			if err != nil || !matchesSyncPackage(info, p) {
				info, err = node.fetchSyncPackage(ctx, peer.Peer, p)
			}
		}
		if err != nil {
			return targets, err
		}
		if !matchesSyncPackage(info, p) {
			return targets, syncPackageInvalid
		}
		if err = plugins.EnsureCompatible(plugins.InfoCompatibility(info, plugins.RuntimeFromContext(ctx))); err != nil {
			return targets, err
		}
		info.McpSource = p.MCPSource
		var declared protocol.PluginMcpConfiguration
		if len(info.Mcp) > 0 {
			declared, err = node.declaredPluginMCP(ctx, ref)
			if err != nil {
				return targets, err
			}
			if len(p.MCP) > 0 && string(p.MCP) != "null" {
				if err = json.Unmarshal(p.MCP, &declared); err != nil {
					return targets, syncPackageInvalid
				}
			}
		}
		targets.Plugins[p.Name] = store.MCPSettingsTargets(info.Settings, declared)
		targets.Packages[p.Name] = info
	}
	return targets, nil
}

func matchesSyncPackage(info protocol.PluginInfo, p store.ConfigurationPlugin) bool {
	if info.Summary.Name != p.Name || info.Summary.Digest != p.Digest {
		return false
	}
	if p.Version == nil || info.Summary.Version == nil {
		return p.Version == nil && info.Summary.Version == nil
	}
	return *info.Summary.Version == *p.Version
}

func (node *Node) fetchSyncPackage(ctx context.Context, source protocol.NodeID, p store.ConfigurationPlugin) (protocol.PluginInfo, error) {
	var empty protocol.PluginInfo
	f, err := os.CreateTemp("", "sailry-executor-sync-*.zip")
	if err != nil {
		return empty, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	var size, offset int64
	for offset == 0 || offset < size {
		reply, err := node.callSync(ctx, link.EndpointAddress{ID: source}, protocol.ConfigurationSyncRequest{Action: "package", Package: p.Name, Digest: p.Digest, Offset: offset})
		if err != nil {
			return empty, err
		}
		if reply.Size <= 0 || reply.Size > maxSyncArchive || offset != 0 && reply.Size != size || int64(len(reply.Chunk)) != min(int64(syncPackageChunk), reply.Size-offset) {
			return empty, syncPackageInvalid
		}
		size = reply.Size
		n, err := f.Write(reply.Chunk)
		if err != nil {
			return empty, err
		}
		if n == 0 {
			return empty, io.ErrNoProgress
		}
		offset += int64(n)
	}
	manager := node.plugins.manager
	info, err := manager.InspectArchive(ctx, f, size, p.Name)
	if err != nil || !matchesSyncPackage(info, p) {
		return empty, syncPackageInvalid
	}
	if err = plugins.EnsureCompatible(plugins.InfoCompatibility(info, plugins.RuntimeFromContext(ctx))); err != nil {
		return empty, err
	}
	return manager.InstallArchive(ctx, f, size, p.Name)
}
