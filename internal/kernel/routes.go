package kernel

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
)

// Route describes a registered endpoint. Order is one-based within a broadcast.
// Contract contains type names only. Direct bus listeners may have no owner.
type Route struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Owner    string `json:"owner,omitempty"`
	Listener string `json:"listener,omitempty"`
	Contract string `json:"contract,omitempty"`
	Priority int    `json:"priority,omitempty"`
	Isolated bool   `json:"isolated,omitempty"`
	Order    int    `json:"order,omitempty"`
}

type Registry struct {
	Scope   string       `json:"scope"`
	Modules []ModuleInfo `json:"modules"`
	Routes  []Route      `json:"routes"`
}

// Listeners returns a consistent metadata-only copy in dispatch order.
// The lock is released before consumers can perform formatting or I/O.
func (b *EventBus) Listeners() []Route {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	var routes []Route
	for event, list := range b.listeners {
		for i, l := range list {
			contract := l.contract
			if l.raw != nil {
				contract = "raw JSON"
			} else if contract == "" {
				contract = "any"
			}
			routes = append(routes, Route{Kind: "event", Name: event, Owner: l.owner, Listener: l.name, Contract: contract, Priority: l.priority, Isolated: l.isolate, Order: i + 1})
		}
	}
	slices.SortStableFunc(routes, func(a, b Route) int { return cmp.Compare(a.Name, b.Name) })
	return routes
}

func (handler[I, O]) requestContract() string {
	return fmt.Sprintf("%s -> %s", reflect.TypeFor[I](), reflect.TypeFor[O]())
}

// Registry combines the current listeners with the frozen service graph.
// extras are host-owned command, topic and wake routes.
func (k *Kit) Registry(scope string, extras ...Route) Registry {
	r := Registry{Scope: scope, Modules: k.Inspect(), Routes: k.bus.Listeners()}
	for t, entries := range k.services {
		for name, v := range entries {
			route := Route{Kind: "service", Name: name, Owner: v.owner, Contract: t.String()}
			if h, ok := v.value.(interface{ requestContract() string }); ok {
				route.Kind = "request"
				route.Contract = h.requestContract()
			}
			r.Routes = append(r.Routes, route)
		}
	}
	r.Routes = append(r.Routes, extras...)
	slices.SortFunc(r.Routes, func(a, b Route) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Order, b.Order), cmp.Compare(a.Owner, b.Owner), cmp.Compare(a.Contract, b.Contract))
	})
	return r
}

// Capture writes a private startup snapshot only when explicitly enabled.
// A failed diagnostic export must not prevent an application from starting.
func (k *Kit) Capture(scope string, extra func() []Route) {
	dir := os.Getenv("SAILRY_EVENT_DIR")
	if dir == "" {
		return
	}
	var routes []Route
	if extra != nil {
		routes = extra()
	}
	if err := k.Registry(scope, routes...).write(dir); err != nil {
		slog.Warn("cannot write event registry", "error", err)
	}
}

func (r Registry) write(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "events-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(r)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), strings.TrimSuffix(f.Name(), ".tmp")+".json")
}
