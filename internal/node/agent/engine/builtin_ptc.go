package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
)

type ptcFeedbackCollector struct {
	mu    sync.Mutex
	items []map[string]string
}

func (c *ptcFeedbackCollector) add(tool, feedback string) {
	if c == nil || feedback == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) >= 16 {
		return
	}
	c.items = append(c.items, map[string]string{"tool": tool, "feedback": feedback})
}

func (c *ptcFeedbackCollector) list() []map[string]string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.items) == 0 {
		return nil
	}
	out := make([]map[string]string, len(c.items))
	copy(out, c.items)
	return out
}

func (c *ptcFeedbackCollector) summary() string {
	items := c.list()
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = it["tool"] + ": " + it["feedback"]
	}
	return strings.Join(parts, "; ")
}

const (
	runToolPipelineToolName  = "run_tool_pipeline"
	maxPTCSteps              = 16
	maxPTCSubCalls           = 32
	maxPTCForEachItems       = 24
	maxPTCConcurrency        = 4
	maxPTCTimeout            = 30 * time.Second
	maxPTCWorkingBytes       = 256 * 1024
	maxPTCOutputBytes        = 32 * 1024
	maxPTCExactDecimalDigits = 1000
)

const runToolPipelineSchema = `{"type":"object","additionalProperties":false,"required":["steps"],"properties":{"steps":{"type":"array","minItems":1,"maxItems":16,"items":{"type":"object","additionalProperties":false,"required":["id","kind"],"properties":{"id":{"type":"string","minLength":1,"maxLength":64},"kind":{"type":"string","enum":["call","for_each","transform","aggregate"]},"tool":{"type":"string","description":"Read-only tool name for call or for_each."},"arguments":{"type":"object","description":"Tool arguments; string values may reference $steps.<id>.<path>, $item.<path>, $index, or interpolate {{$steps.<id>.<path>}}."},"from":{"type":"string","description":"Reference to an array in a prior step, e.g. $steps.list.items."},"filter":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["field","op"],"properties":{"field":{"type":"string"},"op":{"type":"string","enum":["eq","neq","contains","prefix","suffix","gt","gte","lt","lte","exists","in"]},"value":{}}}},"pick":{"type":"array","items":{"type":"string"},"description":"Fields or dot-paths to project from each object."},"sort_by":{"type":"object","additionalProperties":false,"required":["field"],"properties":{"field":{"type":"string"},"desc":{"type":"boolean"}}},"limit":{"type":"integer","minimum":1,"maximum":500},"group_by":{"type":"string"},"sum":{"type":"string"},"min":{"type":"string"},"max":{"type":"string"},"unique":{"type":"string"}}}},"return":{"type":"string","description":"Optional step ID or $steps.<id>.<path> expression to return; defaults to the last step."}}}`

type ptcArgs struct {
	Steps  []ptcStep `json:"steps"`
	Return string    `json:"return"`
}

type ptcFilter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type ptcSort struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc"`
}

type ptcStep struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	From      string         `json:"from"`
	Filter    []ptcFilter    `json:"filter"`
	Pick      []string       `json:"pick"`
	SortBy    *ptcSort       `json:"sort_by"`
	Limit     int            `json:"limit"`
	GroupBy   string         `json:"group_by"`
	Sum       string         `json:"sum"`
	Min       string         `json:"min"`
	Max       string         `json:"max"`
	Unique    string         `json:"unique"`
}

func (r *Runtime) runToolPipelineTool(x *execution) Tool {
	tool := jsonTool(
		runToolPipelineToolName,
		"Programmatic Tool Calling (Code Mode): run a multi-step read-only tool pipeline in one turn (call, concurrent for_each fan-out, in-memory filter/pick/sort/limit, and exact aggregate count/group_by/sum/min/max/unique) so large intermediate JSON never pollutes conversation context.",
		runToolPipelineSchema,
		true,
		false,
		func(ctx context.Context, call canonical.ToolRequest) ToolResult {
			if ctx.Err() != nil || x.ctx.Err() != nil {
				return invalidTool("pipeline invocation is no longer active")
			}
			var args ptcArgs
			dec := json.NewDecoder(bytes.NewReader(call.Arguments))
			dec.UseNumber()
			if err := dec.Decode(&args); err != nil {
				return invalidTool("invalid run_tool_pipeline arguments")
			}
			if len(args.Steps) == 0 || len(args.Steps) > maxPTCSteps {
				return invalidTool("run_tool_pipeline requires 1 to 16 steps")
			}
			pipeCtx, cancel := context.WithTimeout(ctx, maxPTCTimeout)
			defer cancel()

			env := map[string]any{}
			seenIDs := make(map[string]bool, len(args.Steps))
			var subCalls atomic.Int32
			feedbacks := &ptcFeedbackCollector{}
			workingBytes := 0
			var lastID string

			for _, step := range args.Steps {
				if pipeCtx.Err() != nil {
					return invalidTool("pipeline timed out or was cancelled")
				}
				id := strings.TrimSpace(step.ID)
				if id == "" || len(id) > 64 || seenIDs[id] {
					return invalidTool(fmt.Sprintf("invalid or duplicate step id %q", step.ID))
				}
				seenIDs[id] = true
				lastID = id

				var (
					val any
					err error
				)
				switch step.Kind {
				case "call":
					val, err = r.ptcRunCall(pipeCtx, x, call.ID+":"+id, step.Tool, step.Arguments, env, nil, -1, &subCalls, feedbacks)
				case "for_each":
					val, err = r.ptcRunForEach(pipeCtx, x, call.ID+":"+id, step, env, &subCalls, feedbacks, maxPTCWorkingBytes-workingBytes)
				case "transform":
					val, err = ptcRunTransform(step, env)
				case "aggregate":
					val, err = ptcRunAggregate(step, env)
				default:
					return invalidTool(fmt.Sprintf("unsupported step kind %q", step.Kind))
				}
				if err != nil {
					msg := fmt.Sprintf("step %q failed: %v", id, err)
					if fb := feedbacks.summary(); fb != "" {
						msg += "\nhook_feedback: " + fb
					}
					return invalidTool(msg)
				}
				encoded, err := json.Marshal(val)
				if err != nil {
					return invalidTool(fmt.Sprintf("step %q result is not JSON-serializable", id))
				}
				workingBytes += len(encoded)
				if workingBytes > maxPTCWorkingBytes {
					return invalidTool(fmt.Sprintf("pipeline intermediate data exceeded %d bytes; add transform/pick/filter earlier", maxPTCWorkingBytes))
				}
				env[id] = val
			}

			var finalVal any
			if ret := strings.TrimSpace(args.Return); ret != "" {
				if strings.HasPrefix(ret, "$steps.") {
					v, ok := ptcResolveRef(ret, env, nil, -1)
					if !ok {
						return invalidTool(fmt.Sprintf("return reference %q could not be resolved", ret))
					}
					finalVal = v
				} else if v, ok := env[ret]; ok {
					finalVal = v
				} else {
					return invalidTool(fmt.Sprintf("return step %q not found", ret))
				}
			} else {
				finalVal = env[lastID]
			}

			out := map[string]any{
				"steps_executed": len(args.Steps),
				"sub_calls":      int(subCalls.Load()),
				"result":         finalVal,
			}
			if fbs := feedbacks.list(); len(fbs) > 0 {
				out["hook_feedback"] = fbs
			}
			encoded, err := json.Marshal(out)
			if err != nil {
				return invalidTool("pipeline output could not be encoded")
			}
			if len(encoded) > maxPTCOutputBytes {
				return invalidTool(fmt.Sprintf("pipeline output (%d bytes) exceeds %d byte limit; narrow with pick/limit/aggregate", len(encoded), maxPTCOutputBytes))
			}
			return ToolResult{Value: out}
		},
	)
	tool.SearchLabels = []string{"code mode", "ptc", "pipeline", "batch", "loop", "filter", "aggregate", "批量调用", "编排", "聚合", "过滤"}
	return tool
}

func (r *Runtime) ptcRunCall(
	ctx context.Context,
	x *execution,
	callID, toolName string,
	rawArgs map[string]any,
	env map[string]any,
	item any,
	index int,
	subCalls *atomic.Int32,
	feedbacks *ptcFeedbackCollector,
) (resultVal any, callErr error) {
	if subCalls.Add(1) > maxPTCSubCalls {
		return nil, fmt.Errorf("exceeded max %d sub-tool invocations", maxPTCSubCalls)
	}
	name := strings.TrimSpace(toolName)
	switch name {
	case "", runToolPipelineToolName, manageContextToolName, "ask_user", "tool_search", callToolName:
		return nil, fmt.Errorf("tool %q cannot be invoked inside %s", toolName, runToolPipelineToolName)
	}
	target := findTool(x.tools, name)
	if target == nil {
		return nil, fmt.Errorf("tool %q is unavailable in this turn", name)
	}
	if !target.ReadOnly || target.Approval || target.Delegation || target.Confirm != nil {
		return nil, fmt.Errorf("tool %q is not read-only; %s only executes read-only non-delegation tools", name, runToolPipelineToolName)
	}

	resolved := ptcResolveValue(rawArgs, env, item, index)
	if resolved == nil {
		resolved = map[string]any{}
	}
	argBytes, err := json.Marshal(resolved)
	if err != nil {
		return nil, fmt.Errorf("marshal arguments: %w", err)
	}
	req := canonical.ToolRequest{
		ID:        callID,
		Name:      name,
		Arguments: argBytes,
	}
	// Enforce target tool schema and inherited delegation parentSchema before
	// hooks, Prepare, or Execute so pipeline arguments cannot bypass bounds.
	if schemasFor(target).Local != nil {
		if vRes := validateToolArguments(target, req); vRes.Failure != nil {
			return nil, fmt.Errorf("%s", vRes.Failure.Message)
		}
	} else if schemasFor(target).Parent != nil {
		var decoded any
		if err := json.Unmarshal(req.Arguments, &decoded); err != nil {
			return nil, fmt.Errorf("invalid tool arguments")
		}
		if schemasFor(target).Parent.Validate(decoded) != nil {
			return nil, fmt.Errorf("tool arguments exceed the parent turn capture")
		}
	}

	if err := x.turnHooks().Before(ctx, name, callID); err != nil {
		return nil, err
	}
	succeeded := false
	defer func() {
		if fb := x.turnHooks().AfterWithFeedback(ctx, name, callID, succeeded); fb != "" {
			feedbacks.add(name, fb)
		}
	}()
	if target.ReleasePrepared != nil {
		defer target.ReleasePrepared(req)
	}
	defer func() {
		if p := recover(); p != nil {
			resultVal = nil
			callErr = fmt.Errorf("tool %q panicked: %v", name, p)
		}
	}()
	if target.Prepare != nil {
		if err := target.Prepare(ctx, req); err != nil {
			return nil, err
		}
	}
	res := target.Execute(ctx, req)
	succeeded = res.Failure == nil && !res.Error && !res.ReturnedError
	if res.Failure != nil {
		return nil, fmt.Errorf("%s", res.Failure.Message)
	}
	if res.Error || res.ReturnedError {
		return nil, fmt.Errorf("tool %q returned an error", name)
	}
	return ptcNormalizeJSON(res.Value)
}

func (r *Runtime) ptcRunForEach(
	ctx context.Context,
	x *execution,
	baseCallID string,
	step ptcStep,
	env map[string]any,
	subCalls *atomic.Int32,
	feedbacks *ptcFeedbackCollector,
	remainingBytes int,
) (any, error) {
	items, err := ptcResolveArray(step.From, env)
	if err != nil {
		return nil, err
	}
	if len(items) > maxPTCForEachItems {
		return nil, fmt.Errorf("for_each input has %d items (max %d); filter or limit first", len(items), maxPTCForEachItems)
	}
	concurrency := maxPTCConcurrency
	if target := findTool(x.tools, strings.TrimSpace(step.Tool)); target != nil && (!target.Concurrent || x.turnHooks().WrapsTool(target.Definition.Name)) {
		concurrency = 1
	}
	feCtx, feCancel := context.WithCancel(ctx)
	defer feCancel()

	results := make([]any, len(items))
	var firstErr error
	var errMu sync.Mutex
	recordErr := func(err error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
		feCancel()
	}
	var stepBytes atomic.Int64
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, it := range items {
		wg.Add(1)
		go func(idx int, item any) {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					recordErr(fmt.Errorf("item %d: tool panicked: %v", idx, p))
				}
			}()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-feCtx.Done():
				return
			}
			if feCtx.Err() != nil {
				return
			}
			val, err := r.ptcRunCall(feCtx, x, fmt.Sprintf("%s[%d]", baseCallID, idx), step.Tool, step.Arguments, env, item, idx, subCalls, feedbacks)
			if err != nil {
				recordErr(fmt.Errorf("item %d: %w", idx, err))
				return
			}
			if raw, mErr := json.Marshal(val); mErr == nil {
				if stepBytes.Add(int64(len(raw))) > int64(remainingBytes) {
					recordErr(fmt.Errorf("pipeline intermediate data exceeded %d bytes during for_each", maxPTCWorkingBytes))
					return
				}
			}
			results[idx] = val
		}(i, it)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}

func ptcRunTransform(step ptcStep, env map[string]any) (any, error) {
	items, err := ptcResolveArray(step.From, env)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(items))
	for _, it := range items {
		if ptcMatchesAll(it, step.Filter) {
			out = append(out, it)
		}
	}
	if step.SortBy != nil && step.SortBy.Field != "" {
		field, desc := step.SortBy.Field, step.SortBy.Desc
		slices.SortStableFunc(out, func(a, b any) int {
			va, _ := ptcLookupPath(a, field)
			vb, _ := ptcLookupPath(b, field)
			c := ptcCompareValues(va, vb)
			if desc {
				return -c
			}
			return c
		})
	}
	if step.Limit > 0 && len(out) > step.Limit {
		out = out[:step.Limit]
	}
	if len(step.Pick) > 0 {
		picked := make([]any, len(out))
		for i, it := range out {
			obj := make(map[string]any, len(step.Pick))
			for _, field := range step.Pick {
				if val, ok := ptcLookupPath(it, field); ok {
					obj[field] = val
				}
			}
			picked[i] = obj
		}
		out = picked
	}
	return out, nil
}

func ptcRunAggregate(step ptcStep, env map[string]any) (any, error) {
	items, err := ptcResolveArray(step.From, env)
	if err != nil {
		return nil, err
	}
	res := map[string]any{
		"count": len(items),
	}
	if step.GroupBy != "" {
		groups := map[string]int{}
		for _, it := range items {
			v, _ := ptcLookupPath(it, step.GroupBy)
			key := ptcStringify(v)
			groups[key]++
		}
		res["groups"] = groups
	}
	if step.Sum != "" {
		total := new(big.Rat)
		for _, it := range items {
			if v, ok := ptcLookupPath(it, step.Sum); ok {
				if r, ok := ptcRat(v); ok {
					total.Add(total, r)
				}
			}
		}
		res["sum"] = ptcFormatRat(total)
	}
	if step.Min != "" {
		var minVal *big.Rat
		for _, it := range items {
			if v, ok := ptcLookupPath(it, step.Min); ok {
				if r, ok := ptcRat(v); ok && (minVal == nil || r.Cmp(minVal) < 0) {
					minVal = new(big.Rat).Set(r)
				}
			}
		}
		if minVal != nil {
			res["min"] = ptcFormatRat(minVal)
		}
	}
	if step.Max != "" {
		var maxVal *big.Rat
		for _, it := range items {
			if v, ok := ptcLookupPath(it, step.Max); ok {
				if r, ok := ptcRat(v); ok && (maxVal == nil || r.Cmp(maxVal) > 0) {
					maxVal = new(big.Rat).Set(r)
				}
			}
		}
		if maxVal != nil {
			res["max"] = ptcFormatRat(maxVal)
		}
	}
	if step.Unique != "" {
		seen := map[string]bool{}
		var vals []string
		for _, it := range items {
			if v, ok := ptcLookupPath(it, step.Unique); ok {
				s := ptcStringify(v)
				if !seen[s] {
					seen[s] = true
					vals = append(vals, s)
				}
			}
		}
		slices.Sort(vals)
		res["unique"] = vals
	}
	return res, nil
}

func ptcNormalizeJSON(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var normalized any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func ptcResolveArray(from string, env map[string]any) ([]any, error) {
	val, ok := ptcResolveRef(strings.TrimSpace(from), env, nil, -1)
	if !ok {
		return nil, fmt.Errorf("reference %q not found", from)
	}
	arr, ok := val.([]any)
	if !ok {
		return nil, fmt.Errorf("reference %q is not an array", from)
	}
	return arr, nil
}

func ptcResolveValue(v any, env map[string]any, item any, index int) any {
	switch val := v.(type) {
	case string:
		if strings.HasPrefix(val, "$steps.") || val == "$item" || strings.HasPrefix(val, "$item.") || val == "$index" {
			if resolved, ok := ptcResolveRef(val, env, item, index); ok {
				return resolved
			}
		}
		if strings.Contains(val, "{{") && strings.Contains(val, "}}") {
			return ptcInterpolate(val, env, item, index)
		}
		return val
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			out[k] = ptcResolveValue(elem, env, item, index)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = ptcResolveValue(elem, env, item, index)
		}
		return out
	default:
		return v
	}
}

func ptcInterpolate(tpl string, env map[string]any, item any, index int) string {
	var b strings.Builder
	rest := tpl
	for {
		start := strings.Index(rest, "{{")
		if start < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:start])
		rest = rest[start+2:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			b.WriteString("{{")
			b.WriteString(rest)
			break
		}
		expr := strings.TrimSpace(rest[:end])
		if resolved, ok := ptcResolveRef(expr, env, item, index); ok {
			b.WriteString(ptcStringify(resolved))
		}
		rest = rest[end+2:]
	}
	return b.String()
}

func ptcResolveRef(ref string, env map[string]any, item any, index int) (any, bool) {
	if ref == "$index" && index >= 0 {
		return float64(index), true
	}
	if ref == "$item" {
		return item, item != nil
	}
	if path, ok := strings.CutPrefix(ref, "$item."); ok {
		return ptcLookupPath(item, path)
	}
	if path, ok := strings.CutPrefix(ref, "$steps."); ok {
		stepID, sub, hasSub := strings.Cut(path, ".")
		base, exists := env[stepID]
		if !exists {
			return nil, false
		}
		if !hasSub {
			return base, true
		}
		return ptcLookupPath(base, sub)
	}
	return nil, false
}

func ptcLookupPath(root any, path string) (any, bool) {
	if path == "" {
		return root, true
	}
	cur := root
	for _, seg := range strings.Split(path, ".") {
		if seg == "" {
			continue
		}
		// Support optional bracket index like items[0].
		key := seg
		indexStr := ""
		if idx := strings.IndexByte(seg, '['); idx >= 0 && strings.HasSuffix(seg, "]") {
			key = seg[:idx]
			indexStr = seg[idx+1 : len(seg)-1]
		}
		if key != "" {
			obj, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			next, exists := obj[key]
			if !exists {
				return nil, false
			}
			cur = next
		}
		if indexStr != "" {
			n, err := strconv.Atoi(indexStr)
			arr, ok := cur.([]any)
			if err != nil || !ok || n < 0 || n >= len(arr) {
				return nil, false
			}
			cur = arr[n]
		}
	}
	return cur, true
}

func ptcMatchesAll(item any, filters []ptcFilter) bool {
	for _, f := range filters {
		val, exists := ptcLookupPath(item, f.Field)
		switch f.Op {
		case "exists":
			want := true
			if b, ok := f.Value.(bool); ok {
				want = b
			}
			if (exists && val != nil) != want {
				return false
			}
		case "eq":
			if !exists || ptcCompareValues(val, f.Value) != 0 {
				return false
			}
		case "neq":
			if exists && ptcCompareValues(val, f.Value) == 0 {
				return false
			}
		case "contains":
			if !exists || !strings.Contains(strings.ToLower(ptcStringify(val)), strings.ToLower(ptcStringify(f.Value))) {
				return false
			}
		case "prefix":
			if !exists || !strings.HasPrefix(ptcStringify(val), ptcStringify(f.Value)) {
				return false
			}
		case "suffix":
			if !exists || !strings.HasSuffix(ptcStringify(val), ptcStringify(f.Value)) {
				return false
			}
		case "gt":
			if !exists || ptcCompareValues(val, f.Value) <= 0 {
				return false
			}
		case "gte":
			if !exists || ptcCompareValues(val, f.Value) < 0 {
				return false
			}
		case "lt":
			if !exists || ptcCompareValues(val, f.Value) >= 0 {
				return false
			}
		case "lte":
			if !exists || ptcCompareValues(val, f.Value) > 0 {
				return false
			}
		case "in":
			arr, ok := f.Value.([]any)
			if !exists || !ok {
				return false
			}
			matched := false
			for _, candidate := range arr {
				if ptcCompareValues(val, candidate) == 0 {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func ptcRat(v any) (*big.Rat, bool) {
	switch n := v.(type) {
	case json.Number:
		r, ok := new(big.Rat).SetString(string(n))
		return r, ok
	case int:
		return big.NewRat(int64(n), 1), true
	case int64:
		return big.NewRat(n, 1), true
	case uint64:
		var bi big.Int
		bi.SetUint64(n)
		return new(big.Rat).SetInt(&bi), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		r := new(big.Rat).SetFloat64(n)
		return r, r != nil
	}
	return nil, false
}

func ptcFormatRat(r *big.Rat) json.Number {
	if r.IsInt() {
		return json.Number(r.Num().String())
	}
	if prec, exact := r.FloatPrec(); exact && prec <= maxPTCExactDecimalDigits {
		s := strings.TrimRight(strings.TrimRight(r.FloatString(prec), "0"), ".")
		if s == "" || s == "-0" {
			return json.Number("0")
		}
		return json.Number(s)
	}
	// Extreme negative exponents (e.g. 1e-5000) or non-terminating rationals:
	// format in high-precision scientific notation instead of rounding to 0.
	f := new(big.Float).SetPrec(256).SetRat(r)
	s := f.Text('g', 34)
	if s == "" || s == "-0" {
		return json.Number("0")
	}
	return json.Number(s)
}

func ptcCompareValues(a, b any) int {
	if ra, ok := ptcRat(a); ok {
		if rb, ok := ptcRat(b); ok {
			return ra.Cmp(rb)
		}
	}
	return strings.Compare(ptcStringify(a), ptcStringify(b))
}

func ptcStringify(v any) string {
	switch s := v.(type) {
	case nil:
		return ""
	case string:
		return s
	case json.Number:
		return string(s)
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(s)
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}
