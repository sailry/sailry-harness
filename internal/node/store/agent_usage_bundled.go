package store

import (
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/providers"
)

// bundledUsagePrice only accepts exact supplier/model pairs. In particular,
// the same short ID can carry different rates at different resellers.
func bundledUsagePrice(suppliers []string, model string) pricedChannel {
	catalog, err := providers.BundledCatalog()
	if err != nil {
		return pricedChannel{}
	}
	// ParseCatalog sorts by supplier then ID. Keep the shared snapshot intact
	// and parse only the chosen entry, once per channel in the report.
	lookup := func(supplier, id string) pricedChannel {
		i, found := slices.BinarySearchFunc(catalog.Entries, id, func(entry providers.CatalogEntry, id string) int {
			if entry.Provider != supplier {
				return strings.Compare(entry.Provider, supplier)
			}
			return strings.Compare(entry.ID, id)
		})
		if !found {
			return pricedChannel{}
		}
		return pricedChannel{price: parseCatalogPrice(catalog.Entries[i].Body), supplier: supplier}
	}
	for _, supplier := range suppliers {
		if match := lookup(supplier, model); match.price != nil {
			return match
		}
	}
	namespace, bare, _ := strings.Cut(model, "/")
	if supplier := catalogModelNamespaces[namespace]; supplier != "" && bare != "" && !strings.Contains(bare, "/") {
		return lookup(supplier, bare)
	}
	return pricedChannel{}
}
