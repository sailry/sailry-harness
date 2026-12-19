//go:build !mygo1

package live

type commandDetailMount struct{ seen bool }

func (*commandDetailMount) publish() {}
func (m *commandDetailMount) visible() bool {
	seen := m.seen
	m.seen = false
	return seen
}
func (*Runtime) observeCommandDetail(_ commandDetailKey, read *commandDetailRead) { read.seen = true }
