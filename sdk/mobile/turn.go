package mobile

// TurnResult is a terminal state with optional structured failure metadata.
// The host's user-facing message stays in Message.Text for search and copy.
type TurnResult struct {
	Status, Code, Kind, Reason string
	ElapsedMS                  int64
	ContextOverflow            bool
}

func turnResult(run Object) *TurnResult {
	status := String(run, "status")
	fault := ObjectAt(run, "error")
	if status != "failed" && status != "interrupted" && status != "cancelled" && len(fault) == 0 {
		return nil
	}
	details := ObjectAt(fault, "details")
	result := &TurnResult{Status: status, Code: String(fault, "code"), Kind: String(details, "kind"), Reason: String(details, "reason"), ContextOverflow: details["context_overflow"] == true}
	if result.Code == "cancelled" {
		result.Status = "cancelled"
	}
	start, ok := Integer(run["started_ms"])
	if finish, done := Integer(run["finished_ms"]); ok && done && start >= 0 && finish > start {
		result.ElapsedMS = finish - start
	}
	return result
}

// Retry is a reported model attempt, not an instruction to send again.
type Retry struct {
	Attempt, Limit int64
	Fallback       bool
}

func modelRetry(data Object) *Retry {
	if data["type"] != "model_retry" {
		return nil
	}
	attempt, ok := Integer(data["attempt"])
	fallback := data["fallback"] == true
	if !ok || attempt < 0 || attempt == 0 && !fallback {
		return nil
	}
	limit, hasLimit := Integer(data["limit"])
	if data["limit"] != nil && (!hasLimit || limit < attempt || limit > 100) || fallback && !hasLimit {
		return nil
	}
	return &Retry{Attempt: attempt, Limit: limit, Fallback: fallback}
}
