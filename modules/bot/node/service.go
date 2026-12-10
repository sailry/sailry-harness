package botnode

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// BotService owns the profile-local Bot settings store, external IM channel
// runtime, and ChannelAdapter registry for one Node profile.
type BotService struct {
	profileDir  string
	host        moduleapi.Host
	cfg         config
	store       *bot.Store
	im          *imSupervisor
	admissionMu sync.Mutex

	adapterMu sync.RWMutex
	adapters  map[string]moduleapi.ChannelAdapter
}

var (
	_ moduleapi.ModuleService        = (*BotService)(nil)
	_ moduleapi.ProfileModuleService = (*BotService)(nil)
	_ moduleapi.CommandPolicies      = (*BotService)(nil)
)

func (s *BotService) AllowProfileScope() bool { return true }

// RegisteredCommands marks state-mutating bot actions as configuration writes.
func (s *BotService) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return map[string]moduleapi.CommandPolicy{
		"set_permission":   {ConfigurationWrite: true},
		"set_pinned":       {ConfigurationWrite: true},
		"save_channel":     {ConfigurationWrite: true},
		"delete_channel":   {ConfigurationWrite: true},
		"start_channel_qr": {ConfigurationWrite: true},
		"poll_channel_qr":  {ConfigurationWrite: true},
	}
}

func (s *BotService) requireLocalOwner(ctx context.Context) error {
	if s.host == nil {
		return nil
	}
	user, err := s.host.CurrentUser(ctx)
	if err != nil || !user.Local {
		return errors.New("bot configuration requires local owner access")
	}
	return nil
}

func openBotService(ctx context.Context, profilePath string, cfg config) (*BotService, error) {
	if strings.TrimSpace(profilePath) == "" {
		return nil, errors.New("bot module requires a profile path")
	}
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	svc := &BotService{
		profileDir: profilePath,
		host:       host,
		cfg:        cfg,
		store:      bot.NewStore(profilePath),
		adapters:   make(map[string]moduleapi.ChannelAdapter),
	}
	for _, adapter := range cfg.channelAdapters {
		svc.RegisterChannelAdapter(adapter)
	}
	if host != nil {
		svc.im = newIMSupervisor(ctx, svc)
		svc.im.refresh()
	}
	return svc, nil
}

func botServiceFor(host moduleapi.Host) (*BotService, bool) {
	raw, ok := moduleapi.ServiceFor(host, ModuleID)
	if !ok {
		return nil, false
	}
	svc, ok := raw.(*BotService)
	return svc, ok
}

// RegisterChannelAdapter registers an external ChannelAdapter by its Provider().
func (s *BotService) RegisterChannelAdapter(adapter moduleapi.ChannelAdapter) {
	if s == nil || adapter == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(adapter.Provider()))
	if key == "" {
		return
	}
	s.adapterMu.Lock()
	if s.adapters == nil {
		s.adapters = make(map[string]moduleapi.ChannelAdapter)
	}
	s.adapters[key] = adapter
	s.adapterMu.Unlock()
}

// ChannelAdapter returns a registered ChannelAdapter by provider name.
func (s *BotService) ChannelAdapter(provider string) (moduleapi.ChannelAdapter, bool) {
	if s == nil {
		return nil, false
	}
	key := strings.ToLower(strings.TrimSpace(provider))
	s.adapterMu.RLock()
	a, ok := s.adapters[key]
	s.adapterMu.RUnlock()
	return a, ok
}

// Close stops background IM channel workers and releases resources.
func (s *BotService) Close() error {
	if s != nil && s.im != nil {
		s.im.close()
	}
	return nil
}

func (s *BotService) contactExecutionPermission(ctx context.Context, target string) protocol.Permission {
	if s == nil {
		return protocol.PermissionSmart
	}
	for _, provider := range s.cfg.permissionProviders {
		if perm, ok := provider(ctx, s.host, target); ok {
			return perm
		}
	}
	if s.store != nil {
		return s.store.ContactPermission(target)
	}
	return protocol.PermissionSmart
}

// StateSnapshot is returned by the "get_state" native module action.
type StateSnapshot = bot.StateSnapshot

// IMChannelStatus reports the live connection state of one IM channel worker.
type IMChannelStatus = bot.IMChannelStatus

// Call dispatches profile-scoped native module actions for Desktop/Mobile clients.
func (s *BotService) Call(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("bot service is not initialized")
	}
	switch call.Action {
	case "get_state":
		perms, err := s.store.ContactPermissions()
		if err != nil {
			return nil, err
		}
		pinned, err := s.store.PinnedContacts()
		if err != nil {
			return nil, err
		}
		channels, err := s.store.ListPublicChannels()
		if err != nil {
			return nil, err
		}
		var statuses []IMChannelStatus
		if s.im != nil {
			statuses = s.im.statuses()
		}
		return json.Marshal(StateSnapshot{
			ContactPermissions: perms,
			PinnedContacts:     pinned,
			Channels:           channels,
			BuiltinDrivers:     slices.Clone(bot.ChannelDrivers),
			ChannelStatuses:    statuses,
		})

	case "set_permission":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			Target     string              `json:"target"`
			Permission protocol.Permission `json:"permission"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		if err := s.store.SetContactPermission(req.Target, req.Permission); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"ok": true})

	case "set_pinned":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			Target string `json:"target"`
			Pinned bool   `json:"pinned"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		if err := s.store.SetContactPinned(req.Target, req.Pinned); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"ok": true})

	case "save_channel":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			Channel          bot.ChannelConfig `json:"channel"`
			ExpectedRevision uint64            `json:"expected_revision"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		saved, err := s.store.SaveChannel(req.Channel, req.ExpectedRevision)
		if err != nil {
			return nil, err
		}
		if s.im != nil {
			s.im.refresh()
		}
		return json.Marshal(saved)

	case "delete_channel":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			ID               string `json:"id"`
			ExpectedRevision uint64 `json:"expected_revision"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		if err := s.store.DeleteChannel(req.ID, req.ExpectedRevision); err != nil {
			return nil, err
		}
		if s.im != nil {
			s.im.refresh()
		}
		return json.Marshal(map[string]any{"ok": true})

	case "start_channel_qr":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			Driver string `json:"driver"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		if req.Driver != "weixin" {
			return nil, errors.New("QR login is not supported for driver: " + req.Driver)
		}
		token, qrURL, err := startWeixinQRLogin(ctx, nil)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]string{
			"qr_token": token,
			"qr_url":   qrURL,
		})

	case "poll_channel_qr":
		if err := s.requireLocalOwner(ctx); err != nil {
			return nil, err
		}
		var req struct {
			Driver  string `json:"driver"`
			QRToken string `json:"qr_token"`
		}
		if err := json.Unmarshal(call.Input, &req); err != nil {
			return nil, err
		}
		if req.Driver != "weixin" {
			return nil, errors.New("QR login is not supported for driver: " + req.Driver)
		}
		status, cfg, err := pollWeixinQRStatus(ctx, nil, req.QRToken)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{
			"status": status,
			"config": maps.Clone(cfg),
		})

	default:
		return nil, errors.New("unknown bot module action: " + call.Action)
	}
}
