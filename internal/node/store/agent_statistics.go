package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ReadAgentStatistics derives session totals from canonical turn membership.
// The caller's transaction keeps usage, observation and policy reads consistent.
func ReadAgentStatistics(ctx context.Context, db *sql.Conn, session protocol.SessionID) (protocol.ConversationStatistics, error) {
	result, _, err := ReadAgentStatisticsReusing(ctx, db, session, nil)
	return result, err
}

// Frozen execution sources override the original turn's provider for helper
// requests. Inherited turns keep their original capture, never the fork's model.
// Ranges come from exact own and delegated membership in the same snapshot.
// The canonical predicate controls membership, including legacy events
// without a usage record. Prefer indexed facts when available. The trimmed
// provider object still includes the TTL split for Anthropic cache writes.
const agentStatisticsUsageRows = `WITH selected AS (
 SELECT json_extract(value,'$.turn') AS turn,json_extract(value,'$.after') AS start_seq FROM json_each(?1)),
 usage_rows AS (
 SELECT e.turn,
 coalesce(u.usage,json_extract(e.body,'$.usage'),json_extract(e.body,'$.summary.usage')) AS usage,
 CASE WHEN u.sequence IS NOT NULL THEN u.source ELSE json_extract(e.body,'$.metadata.execution.source') END AS origin,
 CASE WHEN u.sequence IS NOT NULL THEN u.elapsed_us ELSE json_extract(e.body,'$.metadata.execution.timing.elapsed_us') END AS elapsed,
 CASE WHEN u.sequence IS NOT NULL THEN u.first_token_us ELSE json_extract(e.body,'$.metadata.execution.timing.first_token_us') END AS first,
 coalesce(u.reasoning_streamed,json_extract(e.body,'$.metadata.execution.observation.attempts[0].reasoning_streamed'),0) AS reasoning_streamed,
 CASE WHEN u.sequence IS NOT NULL THEN u.media ELSE json_extract(e.body,'$.metadata.execution.media') END AS media,
 json_extract(u.source,'$.pricing') AS basis
 FROM selected h CROSS JOIN agent_events e ON e.turn=h.turn AND e.sequence>h.start_seq
 LEFT JOIN agent_usage_records u ON u.sequence=e.sequence
 WHERE ` + agentReportableUsage + `),
 responses AS (
 SELECT u.usage,
 coalesce(json_extract(u.origin,'$.model'),CASE WHEN m.value IS NULL THEN json_extract(coalesce(t.config_override,r.config),'$.model') ELSE json_extract(m.value,'$.model') END) AS model,
 coalesce(u.origin,CASE WHEN m.value IS NULL THEN a.provider ELSE json_extract(m.value,'$.provider') END) AS provider,
 u.elapsed,u.first,u.reasoning_streamed,u.media,
 a.provider AS captured,json_extract(m.value,'$.provider') AS assigned,u.basis
 FROM usage_rows u JOIN turns t ON t.id=u.turn JOIN agent_runs a ON a.turn=t.id
 JOIN session_revisions r ON r.session=t.session AND r.revision=t.revision
 LEFT JOIN session_media media ON media.session=t.session
 LEFT JOIN json_each(media.body) m ON m.key=u.media)
 SELECT CASE WHEN json_extract(provider,'$.api') IN ('anthropic','bedrock') AND json_extract(usage,'$.cache_write')>0
  AND json_extract(usage,'$.pricing.estimate') IS NULL
  THEN usage ELSE json_remove(usage,'$.provider') END,model,json_extract(provider,'$.api'),elapsed,first,reasoning_streamed,media,
 json_extract(provider,'$.id'),coalesce(json_extract(basis,'$.preset'),
 CASE WHEN json_extract(captured,'$.id')=json_extract(provider,'$.id') AND json_extract(captured,'$.preset.source.kind')='builtin' THEN json_extract(captured,'$.preset.id') END,
 CASE WHEN json_extract(assigned,'$.id')=json_extract(provider,'$.id') AND json_extract(assigned,'$.preset.source.kind')='builtin' THEN json_extract(assigned,'$.preset.id') END),
 coalesce(json_extract(basis,'$.billing_rate_bps'),
 CASE WHEN json_extract(provider,'$.authentication')='api_key' AND json_type(usage,'$.pricing.estimate')='null' THEN coalesce(
  CASE WHEN json_extract(captured,'$.id')=json_extract(provider,'$.id') AND json_extract(captured,'$.api')=json_extract(provider,'$.api')
   AND json_extract(captured,'$.authentication')='api_key' THEN json_extract(captured,'$.billing_rate_bps') END,
  CASE WHEN json_extract(assigned,'$.id')=json_extract(provider,'$.id') AND json_extract(assigned,'$.api')=json_extract(provider,'$.api')
   AND json_extract(assigned,'$.authentication')='api_key' THEN json_extract(assigned,'$.billing_rate_bps') END) END)
 FROM responses`

type agentStatisticsPriceKey struct {
	api, model       string
	provider, preset sql.NullString
}

type agentStatisticsPrice struct {
	preset  string
	channel pricedChannel
}

type agentStatisticsPricing struct {
	models  modelPrices
	presets map[string]sql.NullString
	prices  map[agentStatisticsPriceKey]agentStatisticsPrice
}

func (p *agentStatisticsPricing) read(ctx context.Context, db *sql.Conn, key agentStatisticsPriceKey) (agentStatisticsPrice, error) {
	if value, exists := p.prices[key]; exists {
		return value, nil
	}
	preset := key.preset
	if !preset.Valid && key.provider.Valid {
		var exists bool
		if preset, exists = p.presets[key.provider.String]; !exists {
			err := db.QueryRowContext(ctx, `SELECT json_extract(body,'$.provider.preset.id') FROM providers
 WHERE id=?1 AND json_extract(body,'$.provider.preset.source.kind')='builtin'`, key.provider.String).Scan(&preset)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return agentStatisticsPrice{}, err
			}
			p.presets[key.provider.String] = preset
		}
	}
	price, supplier, err := p.models.channel(ctx, db, preset.String, key.api, key.model)
	value := agentStatisticsPrice{preset: preset.String, channel: pricedChannel{price: price, supplier: supplier}}
	if err == nil {
		p.prices[key] = value
	}
	return value, err
}

type agentStatisticsUsage struct {
	metrics protocol.UsageMetrics
	// Track even missing catalog prices until a response has a locked estimate.
	prices map[agentStatisticsPriceKey]pricedChannel
}

func (usage agentStatisticsUsage) valid(ctx context.Context, db *sql.Conn, prices *agentStatisticsPricing) (bool, error) {
	for key, previous := range usage.prices {
		current, err := prices.read(ctx, db, key)
		if err != nil || !reflect.DeepEqual(previous, current.channel) {
			return false, err
		}
	}
	return true, nil
}

func (usage *agentStatisticsUsage) extend(ctx context.Context, db *sql.Conn, ranges []agentStatisticsRange, prices *agentStatisticsPricing, work *agentStatisticsWork) error {
	if len(ranges) == 0 {
		return nil
	}
	type row struct {
		usage             canonical.Usage
		model             string
		api, media        sql.NullString
		elapsed, first    sql.NullInt64
		reasoningStreamed bool
		provider, preset  sql.NullString
		billingRateBps    *uint32
	}
	keys, err := json.Marshal(ranges)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, agentStatisticsUsageRows, string(keys))
	if err != nil {
		return err
	}
	// Price lookups use the same connection after these rows close. Keep the
	// scanned rows themselves without repeatedly copying their full structs.
	var records []*row
	for rows.Next() {
		var value row
		var body sql.RawBytes
		if err = rows.Scan(&body, &value.model, &value.api, &value.elapsed, &value.first, &value.reasoningStreamed, &value.media, &value.provider, &value.preset, &value.billingRateBps); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(body, &value.usage); err != nil {
			rows.Close()
			return err
		}
		records = append(records, &value)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	work.usageRows += len(records)
	usage.metrics = cloneAgentStatisticsUsage(usage.metrics)
	usage.prices = maps.Clone(usage.prices)
	if usage.prices == nil {
		usage.prices = map[agentStatisticsPriceKey]pricedChannel{}
	}
	for _, row := range records {
		preset := row.preset.String
		tokens := agentUsageTokens(row.usage)
		var complete *protocol.ConversationUsage
		if row.usage.Input != nil && row.usage.Output != nil {
			complete = &tokens
		}
		if (row.usage.Pricing == nil || row.usage.Pricing.Estimate == nil) && tokenPricedMedia(row.media.String) && complete != nil {
			key := agentStatisticsPriceKey{api: row.api.String, model: row.model, preset: row.preset}
			if !key.preset.Valid {
				key.provider = row.provider
			}
			price, err := prices.read(ctx, db, key)
			if err != nil {
				return err
			}
			preset, usage.prices[key] = price.preset, price.channel
		}
		cost, err := readAgentCost(ctx, db, &prices.models, row.media.String, preset, row.api.String, row.model, row.usage, row.billingRateBps)
		if err != nil {
			return err
		}
		var generation *protocol.UsageGeneration
		if row.usage.Output != nil {
			generation = tokens.DecodeGeneration(usageTime(row.elapsed), usageTime(row.first), row.reasoningStreamed)
		}
		throughput := usageThroughput(row.usage.Output, row.elapsed, row.first, row.media)
		if err = addUsageMetrics(&usage.metrics, complete, row.usage.CacheRead, cost, generation, throughput); err != nil {
			return err
		}
	}
	return nil
}

func cloneAgentStatisticsUsage(result protocol.UsageMetrics) protocol.UsageMetrics {
	if result.UnpricedTokens != nil {
		count := *result.UnpricedTokens
		result.UnpricedTokens = &count
	}
	if result.Tokens != nil {
		tokens := *result.Tokens
		result.Tokens = &tokens
	}
	if result.Generation != nil {
		generation := *result.Generation
		result.Generation = &generation
	}
	if result.Throughput != nil {
		throughput := *result.Throughput
		result.Throughput = &throughput
	}
	if result.Cost != nil {
		cost := *result.Cost
		if cost.Breakdown != nil {
			breakdown := *cost.Breakdown
			cost.Breakdown = &breakdown
		}
		result.Cost = &cost
	}
	return result
}

// AgentCompactionBudget describes the same captured threshold used by execution.
func AgentCompactionBudget(selected protocol.ConversationModel, policy CompactionPolicy) *protocol.ConversationCompactionBudget {
	if selected.Context == 0 {
		return nil
	}
	trigger := policy.WindowTrigger(selected.Context)
	if selected.CompactionTokens != nil {
		trigger = uint64(*selected.CompactionTokens)
	}
	if selected.Output > 0 && selected.Output < selected.Context {
		trigger = min(trigger, uint64(selected.Context-selected.Output))
	}
	binding := model.Binding{Config: protocol.SessionConfig{Model: selected.ID}, Provider: protocol.ConversationProvider{Models: []protocol.ConversationModel{selected}}}
	output := uint32(model.OutputLimit(binding, true))
	return &protocol.ConversationCompactionBudget{Model: selected.ID, ContextLimit: selected.Context, TriggerTokens: trigger, OutputReserve: selected.Output, SummaryInput: uint64(selected.Context - min(selected.Context, output)), SummaryOutput: output}
}

func agentStatisticsBudget(ctx context.Context, db *sql.Conn, session protocol.Session) (*protocol.ConversationCompactionBudget, error) {
	var provider, config []byte
	var policy CompactionPolicy
	err := db.QueryRowContext(ctx, `SELECT r.provider,coalesce(t.config_override,revision.config),r.compaction_percent,r.compaction_default FROM agent_runs r JOIN turns t ON t.id=r.turn
 JOIN session_revisions revision ON revision.session=t.session AND revision.revision=t.revision
 LEFT JOIN agent_pending pending ON pending.turn=r.turn
 WHERE t.session=?1 AND json_extract(r.body,'$.status') IN ('running','stopping','queued')
 ORDER BY CASE WHEN json_extract(r.body,'$.status')='queued' THEN 1 ELSE 0 END,pending.position,t.rowid LIMIT 1`, session.ID.String()).Scan(&provider, &config, &policy.Percent, &policy.UseDefault)
	var selected *protocol.ConversationProvider
	if err == nil {
		if len(provider) > 0 {
			if err = json.Unmarshal(provider, &selected); err != nil {
				return nil, err
			}
		}
		if err = json.Unmarshal(config, &session.Config); err != nil {
			return nil, err
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		if session.Profile != nil {
			selected = &session.Profile.Provider
		} else {
			session.Config = resolveStatisticsSessionConfig(ctx, db, session)
			saved, e := readProviderConfiguration(ctx, db, session.Config.Provider)
			if e != nil {
				return nil, e
			}
			if saved != nil && saved.Listed {
				selected = saved.Provider
			}
		}
		if policy, err = readCompactionPolicy(ctx, db); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	if selected != nil {
		if i := slices.IndexFunc(selected.Models, func(m protocol.ConversationModel) bool { return m.ID == session.Config.Model }); i >= 0 {
			return AgentCompactionBudget(selected.Models[i], policy), nil
		}
		if len(selected.Models) == 0 && session.Config.Model != "" {
			// A provider without a model list runs any name on a derived window.
			unlisted := protocol.DefaultConversationModel()
			unlisted.ID, unlisted.Context = session.Config.Model, model.ContextLimit(model.Binding{Provider: *selected, Config: session.Config})
			return AgentCompactionBudget(unlisted, policy), nil
		}
	}
	return nil, nil
}

func agentStatisticsCompaction(ctx context.Context, db *sql.Conn, session protocol.SessionID) (*protocol.ConversationCompactionRecord, error) {
	var result protocol.ConversationCompactionRecord
	var body []byte
	err := db.QueryRowContext(ctx, `SELECT h.sequence,e.body,t.rowid FROM conversation_events h
 JOIN agent_events e ON e.sequence=h.sequence JOIN turns t ON t.id=e.turn WHERE h.session=?1 AND
 (json_extract(e.body,'$.kind')='compaction' OR json_type(e.body,'$.metadata.compaction.failure')='object')
 ORDER BY h.sequence DESC LIMIT 1`, session.String()).Scan(&result.Sequence, &body, &result.TurnSequence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record canonical.Record
	if err = json.Unmarshal(body, &record); err != nil {
		return nil, err
	}
	result.ID, result.Turn, result.TimestampMs = record.ID, record.Turn, record.Created.UnixMilli()
	result.Outcome.Kind = "succeeded"
	if record.Kind != "compaction" {
		if record.Metadata.Compaction == nil || record.Metadata.Compaction.Failure == nil {
			return nil, invalid("compaction record is missing its failure")
		}
		result.Outcome = protocol.ConversationCompactionOutcome{Kind: "failed", Data: record.Metadata.Compaction.Failure}
	}
	return &result, nil
}
