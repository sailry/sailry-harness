package plugins

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestHeatmapDrawsSquareCells(t *testing.T) {
	for _, sample := range []struct {
		name           string
		width, columns int
	}{
		{name: "short range on desktop", width: 900, columns: 5},
		{name: "short range in narrow space", width: 80, columns: 5},
		{name: "year on desktop", width: 900, columns: 53},
	} {
		t.Run(sample.name, func(t *testing.T) {
			binding := NewNativeBinding(t.Context())
			var renderErr error
			tester := ui.NewTester(func() {
				view := ui.Current()
				theme.Apply(view, "", theme.Dark)
				ui.Column().Style(sty.Size(sty.Fill)).Children(func() {
					renderErr = renderTestHeatmap(&binding, view, map[string]json.RawMessage{
						"rows":    json.RawMessage("7"),
						"columns": json.RawMessage(fmt.Sprint(sample.columns)),
						"cells":   json.RawMessage(`[{"column":0,"row":0,"intensity":1}]`),
					})
				})
			}, float32(sample.width), 230)
			tester.Frame()
			if renderErr != nil {
				t.Fatal(renderErr)
			}
			frame := tester.Image()
			fill := frame.RGBAAt(5, 5)
			var bounds image.Rectangle
			for y := range frame.Bounds().Dy() {
				for x := range frame.Bounds().Dx() {
					if frame.RGBAAt(x, y) == fill {
						bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			slot := min(float64(sample.width)/float64(sample.columns), 24)
			if expected := slot * 0.8; math.Abs(float64(bounds.Dx())-expected) > 1 || math.Abs(float64(bounds.Dy())-expected) > 1 {
				t.Fatalf("visible cell bounds %v, want about %.1f square", bounds, expected)
			}
		})
	}
}

func TestHeatmapFillsMeasuredWidth(t *testing.T) {
	for _, width := range []int{250, 900} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			const rows = 7
			columns := (width + 17) / 18
			cells := fmt.Sprintf(`[{"column":0,"row":0,"intensity":0},{"column":%d,"row":6,"intensity":1}]`, columns-1)
			binding := NewNativeBinding(t.Context())
			var renderErr error
			tester := ui.NewTester(func() {
				view := ui.Current()
				theme.Apply(view, "", theme.Dark)
				ui.Column().Style(sty.Size(sty.Fill)).Children(func() {
					renderErr = renderTestHeatmap(&binding, view, map[string]json.RawMessage{
						"rows":    json.RawMessage(fmt.Sprint(rows)),
						"columns": json.RawMessage(fmt.Sprint(columns)),
						"cells":   json.RawMessage(cells),
					})
				})
			}, float32(width), 230)
			tester.Frame()
			if renderErr != nil {
				t.Fatal(renderErr)
			}
			frame := tester.Image()
			pitch := float64(width) / float64(columns)
			first := frame.RGBAAt(int(0.4*pitch), int(0.4*pitch))
			last := frame.RGBAAt(int(float64(width)-0.6*pitch), int((rows-0.6)*pitch))
			background := frame.RGBAAt(width-1, 0)
			if first == background || last == background || first == last {
				t.Fatalf("gray first and active last cells do not span the plot: %v, %v, background %v", first, last, background)
			}
		})
	}
}

func renderTestHeatmap(binding *NativeBinding, view *ui.Context, props map[string]json.RawMessage) error {
	source, err := parseHeatmap(props)
	if err == nil {
		ui.Dynamic(func() {
			binding.renderHeatmap(view, source)
		})
	}
	return err
}

func TestLineChartBounds(t *testing.T) {
	for _, body := range []string{
		`{"points":[]}`,
		`{"points":[{"value":null}]}`,
		`{"points":[{"value":-1}]}`,
		`{"points":[{"value":1e309}]}`,
		`{"points":[{"value":1}],"height":95}`,
		`{"points":[{"value":1}],"height":481}`,
		`{"points":[{"value":1}],"color":"chart_9"}`,
		`{"points":[` + strings.Repeat(`{"value":0},`, 256) + `{"value":0}]}`,
	} {
		var props map[string]json.RawMessage
		if err := json.Unmarshal([]byte(body), &props); err != nil {
			t.Fatal(err)
		}
		if _, err := parseLineChart(props); err == nil {
			t.Errorf("unexpectedly accepted %.120s", body)
		}
	}
	source, err := parseLineChart(map[string]json.RawMessage{"points": json.RawMessage(`[{"value":0}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if got := source.Points[0]; got.x != .5 || got.y != 0 || got.Tooltip != "0" {
		t.Errorf("single zero should sit at baseline center: %+v", got)
	}
}

func TestLineChart(t *testing.T) {
	binding := NewNativeBinding(t.Context())
	element := NativeElement{ID: 1, Module: "sailry/ui", Export: "LineChart", Props: json.RawMessage(`["trend",{"height":100,"points":[
    {"label":"12/9","value":12},{"label":"12/10","value":64},{"label":"12/11","value":33},
    {"label":"12/12","value":92,"tooltip":"92 samples"},{"label":"12/13","value":71},{"label":"12/14","value":41},{"label":"Today","value":100}]}]`)}
	element.cached()
	var renderErr error
	tester := ui.NewTester(func() {
		view := ui.Current()
		theme.Apply(view, "", theme.Dark)
		ui.Dynamic(func() {
			ui.Column().Style(sty.Size(sty.Fill), sty.Padding(30, 0), sty.Background(theme.Of(view).Surface)).Children(func() {
				_, renderErr = binding.renderChart(view, element, nil, nil)
			})
		})
	}, 700, 250)
	tester.Frame()
	if renderErr != nil {
		t.Fatal(renderErr)
	}
	for _, label := range []string{"12/9", "12/12", "Today"} {
		if !tester.HasText(label) {
			t.Fatalf("missing label %q in %v", label, tester.Texts())
		}
	}
	frame := tester.Image()
	// The stroke and shaded area under the central peak both carry
	// the default blue series color. The area fades toward the baseline.
	var blueStroke bool
	for y := 30; y < 75; y++ {
		c := frame.RGBAAt(325, y)
		if int(c.B)-int(c.R) > 60 {
			blueStroke = true
		}
	}
	high, low := frame.RGBAAt(325, 60), frame.RGBAAt(325, 95)
	if !blueStroke || high.B <= low.B {
		t.Fatalf("missing stroke or gradient: stroke=%v, high=%v, low=%v", blueStroke, high, low)
	}
	for _, hover := range []struct {
		x, y  float32
		value string
	}{{350, 70, "92 samples"}, {676, 39, "100"}} {
		tester.MoveTo(ui.Point{X: hover.x, Y: hover.y})
		tester.Frame()
		tester.Advance(time.Second)
		if !tester.HasText(hover.value) {
			t.Fatalf("missing tooltip %q: %v", hover.value, tester.Texts())
		}
	}
}

func TestStackedChartResizesWithoutRebuildingMarks(t *testing.T) {
	binding := NewNativeBinding(t.Context())
	var buckets []string
	for i := range 64 {
		buckets = append(buckets, fmt.Sprintf(`{"label":"%d","values":[2,1],"tooltip":{"heading":"Day %d","rows":[{"label":"Sent","value":"2"},{"label":"Received","value":"1"}]}}`, i, i))
	}
	source, err := parseStackedChart(map[string]json.RawMessage{
		"series":  json.RawMessage(`[{"id":"sent","color":"chart_1"},{"id":"received","color":"chart_2"}]`),
		"maximum": json.RawMessage("3"),
		"buckets": json.RawMessage("[" + strings.Join(buckets, ",") + "]"),
	})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(sty.Size(sty.Fill)).Children(func() {
			ui.Dynamic(func() { binding.renderStackedChart(c, source) })
		})
	}, 640, 300)
	defer tt.Close()
	tt.Frame()
	start := len(tt.Remakes())
	for _, width := range []float32{704, 768, 832, 2560} {
		tt.Resize(width, 300)
		tt.Frame()
		for _, i := range []int{0, 31, 63} {
			mark, ok := tt.Find(fmt.Sprintf("%d 2", i))
			wantX := (float32(i) + .5) * width / 64
			if !ok || math.Abs(float64(mark.Center().X-wantX)) > 1 || math.Abs(float64(mark.W-min(width/80, 28))) > 1 {
				t.Fatalf("width %.0f mark %d has bounds %+v", width, i, mark)
			}
		}
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && r.Made >= len(buckets) {
			t.Errorf("resize rebuilt %d nodes at %s", r.Made, r.At)
		}
	}
	mark, _ := tt.Find("31 2")
	tt.MoveTo(mark.Center())
	tt.Advance(time.Second)
	if !tt.HasText("Day 31") {
		t.Fatal("resized mark lost its tooltip")
	}
}
