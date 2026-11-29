package memorynode

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMemoryVisibilityRequiresBothProjectAndExecutingBot(t *testing.T) {
	a, b := protocol.NewRoleID().String(), protocol.NewRoleID().String()
	p, q := protocol.NewProjectID().String(), protocol.NewProjectID().String()
	for _, tc := range []struct {
		name        string
		owner, area *string
		project, as *string
		want        bool
	}{
		{"global without Bot", nil, nil, nil, nil, true},
		{"global to another Bot", nil, nil, &p, &b, true},
		{"project to any Bot", nil, &p, &p, &b, true},
		{"project outside its workspace", nil, &p, &q, &b, false},
		{"personal outside a project", &a, nil, nil, &a, true},
		{"personal in any project", &a, nil, &q, &a, true},
		{"personal to another Bot", &a, nil, nil, &b, false},
		{"personal to Sailry", &a, nil, &p, nil, false},
		{"personal in its project", &a, &p, &p, &a, true},
		{"wrong Bot in same project", &a, &p, &p, &b, false},
		{"right Bot in another project", &a, &p, &q, &a, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := visibleTo(memorySummary{Bot: tc.owner, Project: tc.area}, tc.project, tc.as); got != tc.want {
				t.Fatalf("visible = %v, want %v", got, tc.want)
			}
		})
	}
}
