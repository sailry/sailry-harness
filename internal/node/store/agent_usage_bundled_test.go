package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAgentUsageBundledPriceFallback(t *testing.T) {
	t.Parallel()
	storage, _, _, _, _ := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	const model = "gpt-6.3-astra"
	usage := canonical.Usage{Input: ptr(uint64(61_815)), CacheRead: ptr(uint64(56_400)), Output: ptr(uint64(1_772)), Pricing: &canonical.UsagePricing{}}
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		check := func(id string, want *uint64) error {
			cost, err := readAgentCost(ctx, db, &modelPrices{}, "", "", "responses", id, usage, nil)
			if err != nil {
				return err
			}
			if (cost == nil) != (want == nil) || cost != nil && cost.UsdMicros != *want {
				return fmt.Errorf("unexpected estimate for %q: %+v (expected price: %t)", id, cost, want != nil)
			}
			return nil
		}
		// Pinned rates: 5,415 ordinary input, 56,400 cache reads and 1,772 output.
		for _, id := range []string{model, "openai/" + model} {
			if err := check(id, ptr(uint64(5_415*8+56_400*4/10+1_772*40))); err != nil {
				return err
			}
		}
		if err := check("unknown/"+model, nil); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO model_catalog(provider,id,body) VALUES ('openai',?1,?2)`, model, []byte(`{"cost":{"input":1,"cache_read":0,"output":1}}`)); err != nil {
			return err
		}
		if err := check(model, ptr(uint64(7_187))); err != nil {
			return err
		}
		for _, test := range []struct {
			body string
			want *uint64
		}{
			{`{"cost":{"input":1,"cache_read":0,"output":1,"input_audio":1.0,"output_audio":1}}`, ptr(uint64(7_187))},
			{`{"cost":{"input":1,"cache_read":0,"output":1,"input_audio":2}}`, nil},
			{`{"cost":{"input":1,"cache_read":0,"output":1,"output_audio":0}}`, nil},
			{`{"cost":{"input":1,"cache_read":0,"output":1,"input_audio":null}}`, nil},
			{`{}`, nil},
		} {
			if _, err := db.ExecContext(ctx, `UPDATE model_catalog SET body=?2 WHERE id=?1`, model, []byte(test.body)); err != nil {
				return err
			}
			if err := check(model, test.want); err != nil {
				return fmt.Errorf("%s: %w", test.body, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
