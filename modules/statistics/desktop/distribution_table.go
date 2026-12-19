package statisticsdesktop

// Input includes cache reads, and output already includes reasoning. A missing
// cache count leaves both input columns unknown, not an all-ordinary input.
func (item breakdownItem) distributionTokens(col int) (uint64, bool) {
	if item.tokens == nil {
		return 0, false
	}
	if col == 4 {
		return item.tokens.Output, true
	}
	if item.missingCache {
		return 0, false
	}
	if col == 2 {
		return item.tokens.Input - item.tokens.CachedInput, true
	}
	return item.tokens.CachedInput, true
}
