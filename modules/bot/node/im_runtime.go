package botnode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

type imWorker struct {
	account   string
	driver    imDriver
	conn      *imConnection
	ctx       context.Context
	cancel    context.CancelFunc
	ready     bool
	botName   string
	lastError string
	updated   int64
	wake      chan struct{}
	done      chan struct{}
}

func (w *imWorker) notify() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

type imSupervisor struct {
	ctx       context.Context
	cancel    context.CancelFunc
	svc       *BotService
	refreshCh chan struct{}

	mu      sync.Mutex
	workers map[string]*imWorker
	wg      sync.WaitGroup
}

func newIMSupervisor(parent context.Context, svc *BotService) *imSupervisor {
	ctx, cancel := context.WithCancel(parent)
	s := &imSupervisor{
		ctx:       ctx,
		cancel:    cancel,
		svc:       svc,
		refreshCh: make(chan struct{}, 1),
		workers:   make(map[string]*imWorker),
	}
	s.wg.Add(1)
	go s.loop()
	return s
}

func (s *imSupervisor) refresh() {
	select {
	case s.refreshCh <- struct{}{}:
	default:
	}
}

func (s *imSupervisor) close() {
	s.cancel()
	s.wg.Wait()
}

func (s *imSupervisor) loop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			s.stopAll()
			return
		case <-s.refreshCh:
			channels, err := s.svc.store.ListChannels()
			if err != nil {
				slog.Warn("bot im supervisor: list channels failed", "err", err)
				continue
			}
			s.reconcile(channels)
		}
	}
}

func (s *imSupervisor) stopAll() {
	s.mu.Lock()
	retired := make([]*imWorker, 0, len(s.workers))
	for key, w := range s.workers {
		w.cancel()
		retired = append(retired, w)
		delete(s.workers, key)
	}
	s.mu.Unlock()
	for _, w := range retired {
		<-w.done
	}
}

func (s *imSupervisor) reconcile(channels []bot.ChannelConfig) {
	groups := map[string][]bot.ChannelConfig{}
	for _, ch := range channels {
		if ch.Enabled && ch.Kind == bot.ChannelKindBuiltin {
			key := ch.IMAccountKey()
			groups[key] = append(groups[key], ch)
		}
	}
	s.mu.Lock()
	var retired []*imWorker
	for key, w := range s.workers {
		if slices.EqualFunc(w.conn.Bindings, groups[key], func(a, b bot.ChannelConfig) bool {
			return a.ID == b.ID && a.Revision == b.Revision
		}) {
			delete(groups, key)
			w.notify()
			continue
		}
		w.cancel()
		delete(s.workers, key)
		retired = append(retired, w)
	}
	s.mu.Unlock()
	for _, w := range retired {
		<-w.done
	}
	for key, bindings := range groups {
		if s.ctx.Err() != nil {
			return
		}
		first := bindings[0]
		for _, cand := range bindings[1:] {
			if cand.Revision > first.Revision {
				first = cand
			}
		}
		factory := lookupIMDriver(first.Driver)
		if factory == nil {
			continue
		}
		ctx, cancel := context.WithCancel(s.ctx)
		c := &imConnection{Driver: first.Driver, Config: first.Config, Bindings: bindings}
		w := &imWorker{
			account: key,
			driver:  factory(),
			conn:    c,
			ctx:     ctx,
			cancel:  cancel,
			wake:    make(chan struct{}, 1),
			done:    make(chan struct{}),
		}
		c.readCursor = func() (string, error) { return s.svc.store.IMCursor(key) }
		c.saveCursor = func(cursor string) error { return s.svc.store.SaveIMCursor(key, cursor) }
		c.onConnect = func() { s.setState(w, true, ""); w.notify() }
		c.onDisconnect = func() { s.setState(w, false, "") }
		c.onBotName = func(name string) { s.setBotName(w, name) }
		c.OnReceive = func(ctx context.Context, target string, msg imMessage) error {
			var errs []error
			for _, ch := range bindings {
				if ch.Target != "" && ch.Target != target {
					continue
				}
				if err := s.receiveIM(ctx, w, ch, target, msg); err != nil {
					errs = append(errs, err)
				}
			}
			return errors.Join(errs...)
		}
		s.mu.Lock()
		s.workers[key] = w
		s.mu.Unlock()
		s.wg.Add(1)
		go s.runWorker(w)
	}
}

func (s *imSupervisor) runWorker(w *imWorker) {
	defer s.wg.Done()
	defer close(w.done)

	flushDone := make(chan struct{})
	go func() {
		defer close(flushDone)
		s.flushLoop(w)
	}()
	defer func() {
		w.cancel()
		<-flushDone
	}()

	backoff := 2 * time.Second
	for w.ctx.Err() == nil {
		err := w.driver.Run(w.ctx, w.conn)
		s.setState(w, false, "")
		if w.ctx.Err() != nil {
			return
		}
		if err != nil {
			s.setState(w, false, compactLine(err.Error(), 180))
		}
		timer := time.NewTimer(backoff)
		select {
		case <-w.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (s *imSupervisor) flushLoop(w *imWorker) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.wake:
			s.flushPending(w)
		case <-ticker.C:
			s.flushPending(w)
		}
	}
}

func (s *imSupervisor) flushPending(w *imWorker) {
	for _, ch := range w.conn.Bindings {
		effects, err := s.svc.store.PendingEffects(ch.ID)
		if err != nil {
			continue
		}
		for _, eff := range effects {
			if w.ctx.Err() != nil {
				return
			}
			if _, err := w.driver.Send(w.ctx, w.conn, ch, eff); err != nil {
				_ = s.svc.store.MarkEffectFailed(eff.ID, err.Error())
				continue
			}
			_ = s.svc.store.MarkEffectDelivered(eff.ID)
		}
	}
}

// admitIMMessage validates external IM admission rules (AllowOwnerCommands +
// ExternalMemberOwner) and admits an inbound IM message into the bound Bot or
// Group conversation.
func (s *imSupervisor) receiveIM(ctx context.Context, w *imWorker, ch bot.ChannelConfig, target string, msg imMessage) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !admitInboundIM(ch, msg) {
		return nil
	}
	host := s.svc.host
	if host == nil {
		return errors.New("bot host is unavailable")
	}
	user, err := host.CurrentUser(ctx)
	if err != nil {
		return err
	}
	if !user.Local {
		return errors.New("channel requires its local owner")
	}
	msg.Name = bot.TruncateUTF8Bytes(compactLine(msg.Name, 128), 128)
	if !bot.ValidSenderAvatar(msg.AvatarURL) {
		msg.AvatarURL = ""
	}
	msg.Text = bot.TruncateUTF8Bytes(strings.TrimSpace(msg.Text), 65536)
	if msg.Text == "" {
		return nil
	}

	s.svc.admissionMu.Lock()
	defer s.svc.admissionMu.Unlock()

	eventID := strings.TrimSpace(msg.EventID)
	if eventID == "" {
		eventID = strings.TrimSpace(msg.MessageID)
	}
	if eventID == "" {
		return errors.New("inbound IM message missing event ID")
	}
	fresh, err := s.svc.store.RecordReceipt(bot.ChannelReceipt{
		ChannelID:  ch.ID,
		EventID:    eventID,
		ExternalID: msg.MessageID,
		Target:     target,
		ThreadID:   msg.ThreadID,
		ReplyTo:    msg.ReplyTo,
		SenderID:   msg.SenderID,
	})
	if err != nil || !fresh {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = s.svc.store.DeleteReceipt(ch.ID, eventID)
		}
	}()

	sessionID, err := s.svc.ensureContactSession(ctx, host, ch.TargetRecipient)
	if err != nil {
		return err
	}

	// Give product IMCommandHandlers (e.g. approval/task shortcuts) first crack
	// when the sender is an authenticated owner with AllowOwnerCommands enabled.
	if ch.AllowOwnerCommands {
		if member, ok := ch.ExternalMemberByID(msg.SenderID); ok && member.Role == bot.ExternalMemberOwner {
			for _, handler := range s.svc.cfg.imCommandHandlers {
				handled, replyText, herr := handler(ctx, host, ch, sessionID, msg.Text)
				if herr != nil {
					return herr
				}
				if handled {
					if formatted := FormatIMPlainText(replyText); formatted != "" {
						_, queued, qerr := s.svc.store.QueueTurnReplyEffect(ch, bot.ChannelReceipt{
							ChannelID:  ch.ID,
							EventID:    eventID,
							ExternalID: msg.MessageID,
							Target:     target,
							ThreadID:   msg.ThreadID,
							ReplyTo:    msg.ReplyTo,
							SenderID:   msg.SenderID,
						}, protocol.NewTurnID(), formatted)
						if qerr == nil && queued && w != nil {
							w.notify()
						}
					}
					committed = true
					return nil
				}
			}
		}
	}

	driver, _ := bot.BuiltinChannelDriver(ch.Driver)
	prefix := fmt.Sprintf("[%s", driver.Label)
	if msg.Name != "" {
		prefix += " · " + msg.Name
	}
	prefix += "] "
	turnID, err := host.QueueModuleTurn(ctx, moduleapi.ModuleTurn{
		Session:        sessionID,
		Message:        protocol.ConversationInput{Text: prefix + msg.Text},
		Origin:         ExternalChannelOrigin(ch.ChannelKey()),
		IdempotencyKey: "im:" + ch.ID + ":" + eventID,
		AutoStart:      true,
	})
	if err != nil {
		return err
	}
	committed = true
	_ = s.svc.store.BindReceiptTurn(ch.ID, eventID, turnID)
	if w != nil {
		s.setState(w, true, "")
	}
	return nil
}

// admitInboundIM enforces the external IM admission boundary:
//   - An open group channel (no OwnerExternalID and no ExternalMembers) admits
//     only direct messages or explicit @mentions of the bot.
//   - A bound channel admits only known ExternalMembers; an ExternalMemberOwner
//     requires AllowOwnerCommands=true AND (Mentioned or Direct).
func admitInboundIM(ch bot.ChannelConfig, msg imMessage) bool {
	openGroup := ch.Kind == bot.ChannelKindBuiltin && strings.HasPrefix(ch.TargetRecipient, "team:") &&
		ch.OwnerExternalID == "" && len(ch.ExternalMembers) == 0
	if openGroup {
		return msg.Mentioned || msg.Direct
	}
	member, known := ch.ExternalMemberByID(msg.SenderID)
	if !known {
		return false
	}
	if member.Role == bot.ExternalMemberOwner {
		return ch.AllowOwnerCommands && (msg.Mentioned || msg.Direct)
	}
	return true
}

func (s *BotService) ensureContactSession(ctx context.Context, host moduleapi.Host, targetRecipient string) (protocol.SessionID, error) {
	if s == nil {
		return protocol.SessionID{}, errors.New("bot service is not initialized")
	}
	botHost := s.host
	if botHost == nil {
		botHost = host
	}
	if botHost == nil {
		return protocol.SessionID{}, errors.New("bot host is unavailable")
	}
	kind, id, ok := strings.Cut(bot.NormalizeContactKey(targetRecipient), ":")
	if !ok {
		return protocol.SessionID{}, errors.New("invalid channel target recipient")
	}
	var assoc protocol.ConversationAssociation
	assoc.Namespace = s.cfg.namespace
	start := protocol.DefaultConversationStart()
	start.Execution = protocol.ConversationExecutionTeam
	switch kind {
	case "role":
		roleID, err := protocol.ParseRoleID(id)
		if err != nil {
			return protocol.SessionID{}, err
		}
		var rev uint64
		var title string
		if roles, err := botHost.ListRoles(ctx); err == nil {
			for _, r := range roles {
				if r.ID == roleID {
					rev = r.Revision
					title = strings.TrimSpace(r.Name)
					break
				}
			}
		}
		assoc.Kind = bot.BotDeskAssociation
		assoc.ID = roleID.String()
		assoc.RequestedDirectory = "role"
		start.Role = &protocol.RoleReference{ID: roleID, Revision: rev}
		if title != "" {
			start.Title = title
		}
	case "team":
		if id == bot.DefaultGroupID {
			assoc.Kind = bot.SquadDeskAssociation
			assoc.ID = bot.DefaultGroupID
			assoc.RequestedDirectory = "team"
			start.Execution = protocol.ConversationExecutionTeam
			start.Title = "Default group"
			break
		}
		teamID, err := protocol.ParseTeamID(id)
		if err != nil {
			return protocol.SessionID{}, err
		}
		var rev uint64
		var title string
		if teams, err := botHost.ListTeams(ctx); err == nil {
			for _, t := range teams {
				if t.ID == teamID {
					rev = t.Revision
					title = strings.TrimSpace(t.Name)
					break
				}
			}
		}
		assoc.Kind = bot.SquadDeskAssociation
		assoc.ID = teamID.String()
		assoc.RequestedDirectory = "team"
		var revPtr *uint64
		if rev > 0 {
			revPtr = &rev
		}
		start.Team = &protocol.TeamSelection{ID: teamID, Revision: revPtr}
		if title != "" {
			start.Title = title
		}
	default:
		return protocol.SessionID{}, errors.New("unsupported channel target recipient")
	}
	start.Association = &assoc
	if existing, err := botHost.LatestDirectorySession(ctx, assoc.Namespace, assoc.Kind, assoc.ID); err == nil && existing != (protocol.SessionID{}) {
		return existing, nil
	}
	return botHost.StartModuleSession(ctx, moduleapi.ModuleSessionStart{
		Start:          start,
		IdempotencyKey: "bot-desk:" + bot.NormalizeContactKey(targetRecipient),
	})
}

func (s *imSupervisor) setState(w *imWorker, ready bool, detail string) {
	s.mu.Lock()
	if w.ctx.Err() != nil || (w.ready == ready && w.lastError == detail) {
		s.mu.Unlock()
		return
	}
	w.ready, w.lastError, w.updated = ready, detail, time.Now().UnixMilli()
	s.mu.Unlock()
}

func (s *imSupervisor) setBotName(w *imWorker, name string) {
	s.mu.Lock()
	if w.ctx.Err() != nil || w.botName == name {
		s.mu.Unlock()
		return
	}
	w.botName = name
	s.mu.Unlock()
}

func (s *imSupervisor) statuses() []IMChannelStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []IMChannelStatus
	for _, w := range s.workers {
		for _, ch := range w.conn.Bindings {
			out = append(out, IMChannelStatus{
				ChannelKey:    ch.ChannelKey(),
				ConnectionKey: ch.ID,
				Connected:     w.ready,
				BotName:       w.botName,
				LastError:     w.lastError,
				UpdatedAt:     w.updated,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ChannelKey != out[j].ChannelKey {
			return out[i].ChannelKey < out[j].ChannelKey
		}
		return out[i].ConnectionKey < out[j].ConnectionKey
	})
	return out
}
