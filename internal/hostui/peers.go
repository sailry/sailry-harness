package hostui

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	ma "github.com/multiformats/go-multiaddr"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// PeerStatus describes one paired peer shown in the Host tray menu.
type PeerStatus struct {
	ID      protocol.NodeID
	Address link.EndpointAddress
	Name    string
	Online  bool
	// Route is "lan", "p2p", "relay", or "" when disconnected.
	Route string
	RTTMS *uint64
}

type trackedPeer struct {
	address        link.EndpointAddress
	rememberedName string
	inspectedName  string
	connection     link.ConnectionInfo
	online         bool
	inspecting     bool
	watching       bool
	cancel         context.CancelFunc
}

// PeerMonitor tracks paired peers, live connection routes/RTTs, and host removal.
type PeerMonitor struct {
	endpoint   *link.Link
	controller *client.Client
	ctx        context.Context
	cancel     context.CancelFunc

	mu          sync.Mutex
	peers       map[protocol.NodeID]*trackedPeer
	revoking    map[protocol.NodeID]bool
	revocations map[protocol.NodeID]protocol.Request
	onChange    func()
	workers     sync.WaitGroup
	closed      bool
}

// NewPeerMonitor starts watching paired peers and their live connections.
func NewPeerMonitor(parent context.Context, endpoint *link.Link, controller *client.Client, onChange func()) *PeerMonitor {
	ctx, cancel := context.WithCancel(parent)
	m := &PeerMonitor{
		endpoint:    endpoint,
		controller:  controller,
		ctx:         ctx,
		cancel:      cancel,
		peers:       map[protocol.NodeID]*trackedPeer{},
		revoking:    map[protocol.NodeID]bool{},
		revocations: map[protocol.NodeID]protocol.Request{},
		onChange:    onChange,
	}
	if endpoint != nil {
		m.workers.Add(2)
		go func() {
			defer m.workers.Done()
			_ = endpoint.WatchPeers(ctx, m.discover)
		}()
		go func() {
			defer m.workers.Done()
			ticker := time.NewTicker(8 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					m.discover()
				}
			}
		}()
	}
	return m
}

// Snapshot returns the sorted list of currently paired peers.
func (m *PeerMonitor) Snapshot() []PeerStatus {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	var selection *protocol.NetworkSelection
	if m.endpoint != nil {
		selection = m.endpoint.NetworkSelection()
	}
	out := make([]PeerStatus, 0, len(m.peers))
	for id, peer := range m.peers {
		name := strings.TrimSpace(peer.inspectedName)
		if name == "" {
			name = strings.TrimSpace(peer.rememberedName)
		}
		status := PeerStatus{
			ID:      id,
			Address: peer.address,
			Name:    name,
			Online:  peer.online,
		}
		if peer.online && peer.connection.Route != nil {
			status.Route = classifyRoute(*peer.connection.Route, peer.address, selection)
			if peer.connection.RTTMS != nil {
				rtt := *peer.connection.RTTMS
				status.RTTMS = &rtt
			}
		}
		out = append(out, status)
	}
	m.mu.Unlock()
	slices.SortFunc(out, func(a, b PeerStatus) int {
		if a.Online != b.Online {
			if a.Online {
				return -1
			}
			return 1
		}
		if a.Name != b.Name {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		return slices.Compare(a.ID[:], b.ID[:])
	})
	return out
}

func classifyRoute(route link.Route, address link.EndpointAddress, selection *protocol.NetworkSelection) string {
	switch route {
	case link.RouteRelay:
		return "relay"
	case link.RouteLocal:
		return "lan"
	case link.RouteP2P:
		if selection != nil && selection.Kind == "direct" || isLANOnlyAddress(address) {
			return "lan"
		}
		return "p2p"
	default:
		if s := string(route); s != "" {
			return s
		}
		return ""
	}
}

func isLANOnlyAddress(address link.EndpointAddress) bool {
	hasDirect := false
	for _, raw := range address.Addrs {
		var entry map[string]string
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		spec := entry["Libp2p"]
		if spec == "" {
			continue
		}
		parsed, err := ma.NewMultiaddr(spec)
		if err != nil {
			continue
		}
		if _, circuit := parsed.ValueForProtocol(ma.P_CIRCUIT); circuit == nil {
			continue
		}
		var ipStr string
		if v4, err := parsed.ValueForProtocol(ma.P_IP4); err == nil {
			ipStr = v4
		} else if v6, err := parsed.ValueForProtocol(ma.P_IP6); err == nil {
			ipStr = v6
		}
		if ipStr == "" {
			return false
		}
		addr, err := netip.ParseAddr(ipStr)
		if err != nil {
			return false
		}
		hasDirect = true
		if !addr.IsLoopback() && !addr.IsPrivate() && !addr.IsLinkLocalUnicast() {
			return false
		}
	}
	return hasDirect
}

func (m *PeerMonitor) notify() {
	if m.onChange != nil {
		m.onChange()
	}
}

// Refresh triggers an immediate peer discovery pass.
func (m *PeerMonitor) Refresh() {
	if m != nil && m.endpoint != nil {
		go m.discover()
	}
}

func (m *PeerMonitor) discover() {
	if m.endpoint == nil {
		return
	}
	addresses, err := m.endpoint.Peers(m.ctx)
	if err != nil {
		return
	}
	relationships, err := m.endpoint.Relationships(m.ctx)
	if err != nil {
		return
	}
	names := map[protocol.NodeID]string{}
	direct := map[protocol.NodeID]bool{}
	for _, rel := range relationships {
		names[rel.ID] = rel.Name
		direct[rel.ID] = rel.Direct && !rel.Removed
	}
	addresses = slices.DeleteFunc(addresses, func(addr link.EndpointAddress) bool {
		return !direct[addr.ID]
	})

	present := map[protocol.NodeID]bool{}
	var removed []*trackedPeer

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	for _, addr := range addresses {
		present[addr.ID] = true
		peer := m.peers[addr.ID]
		if peer == nil {
			peer = &trackedPeer{address: addr}
			m.peers[addr.ID] = peer
		} else {
			peer.address = addr
		}
		peer.rememberedName = names[addr.ID]
	}
	for id, peer := range m.peers {
		if !present[id] {
			removed = append(removed, peer)
			delete(m.peers, id)
		}
	}
	m.mu.Unlock()

	for _, peer := range removed {
		if peer.cancel != nil {
			peer.cancel()
		}
	}
	for _, addr := range addresses {
		m.ensureWatch(addr.ID)
		m.inspectPeer(addr.ID)
	}
	m.notify()
}

func (m *PeerMonitor) ensureWatch(id protocol.NodeID) {
	m.mu.Lock()
	peer := m.peers[id]
	if m.closed || peer == nil || peer.watching {
		m.mu.Unlock()
		return
	}
	peer.watching = true
	watchCtx, cancel := context.WithCancel(m.ctx)
	peer.cancel = cancel
	addr := peer.address
	m.workers.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.workers.Done()
		_ = m.endpoint.Remote(addr).WatchConnection(watchCtx, func(info link.ConnectionInfo) {
			m.mu.Lock()
			changed := false
			if current := m.peers[id]; current == peer && !m.closed {
				online := info.Route != nil
				if current.online != online || current.connection.Route == nil != (info.Route == nil) ||
					(current.connection.Route != nil && info.Route != nil && *current.connection.Route != *info.Route) ||
					(current.connection.RTTMS == nil) != (info.RTTMS == nil) ||
					(current.connection.RTTMS != nil && info.RTTMS != nil && *current.connection.RTTMS != *info.RTTMS) {
					current.connection = info
					current.online = online
					changed = true
				}
			}
			m.mu.Unlock()
			if changed {
				m.notify()
			}
		})
	}()
}

func (m *PeerMonitor) inspectPeer(id protocol.NodeID) {
	m.mu.Lock()
	peer := m.peers[id]
	if m.closed || peer == nil || peer.inspecting {
		m.mu.Unlock()
		return
	}
	peer.inspecting = true
	addr := peer.address
	m.workers.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.workers.Done()
		info, err := m.endpoint.Inspect(m.ctx, addr)
		m.mu.Lock()
		changed := false
		if current := m.peers[id]; current == peer && !m.closed {
			current.inspecting = false
			if err == nil && info.Name != nil && strings.TrimSpace(*info.Name) != "" && current.inspectedName != *info.Name {
				current.inspectedName = *info.Name
				changed = true
			}
			if err == nil && !current.online {
				current.online = true
				changed = true
			}
		}
		m.mu.Unlock()
		if changed {
			m.notify()
		}
	}()
}

// RemovePeer revokes trust and disconnects a paired peer using client.RemoveHost
// and the durable revoke_device identity command.
func (m *PeerMonitor) RemovePeer(id protocol.NodeID, done func(error)) {
	if m == nil || m.endpoint == nil || m.controller == nil {
		if done != nil {
			done(nil)
		}
		return
	}
	m.mu.Lock()
	if m.closed || m.revoking[id] {
		m.mu.Unlock()
		return
	}
	m.revoking[id] = true
	request, retained := m.revocations[id]
	if !retained {
		request = m.controller.Prepare(protocol.Command{
			Kind: "identity",
			Data: protocol.IdentityCommand{
				Kind: "revoke_device",
				Data: protocol.RevokeDevice{Device: id, ConfirmLast: true},
			},
		})
		m.revocations[id] = request
	}
	addr := link.EndpointAddress{ID: id}
	if peer := m.peers[id]; peer != nil {
		addr = peer.address
	}
	m.workers.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.workers.Done()
		_, err := client.RemoveHost(m.ctx, m.endpoint, addr, func(local context.Context) error {
			_, settleErr := m.controller.Settle(local, request)
			return settleErr
		})
		m.mu.Lock()
		delete(m.revoking, id)
		if !client.Retained(err) {
			delete(m.revocations, id)
		}
		m.mu.Unlock()
		m.discover()
		if done != nil {
			done(err)
		}
	}()
}

// Close stops all background peer watches and waits for workers to exit.
func (m *PeerMonitor) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.cancel()
	for _, peer := range m.peers {
		if peer.cancel != nil {
			peer.cancel()
		}
	}
	m.mu.Unlock()
	m.workers.Wait()
}
