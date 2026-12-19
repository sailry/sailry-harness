package creativenode

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/sailry/sailry-harness/modules/creative-space/model"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

var (
	previewInk   = color.RGBA{30, 45, 67, 255}
	previewPaper = color.RGBA{248, 250, 254, 255}
	previewBlue  = color.RGBA{55, 103, 183, 255}
)

func previewFill(img *image.RGBA, r image.Rectangle, ink color.RGBA) {
	draw.Draw(img, r, image.NewUniform(ink), image.Point{}, draw.Src)
}

func previewText(img *image.RGBA, x, y, width int, s string, ink color.RGBA) {
	columns := width / 7
	if columns < 1 {
		return
	}
	var text strings.Builder
	for _, r := range s {
		if text.Len() >= columns {
			break
		}
		if r < 32 || r > 126 {
			r = '?'
		}
		text.WriteByte(byte(r))
	}
	d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
	d.DrawString(text.String())
}

func previewLine(img *image.RGBA, a, b image.Point, ink color.RGBA) {
	dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
	steps := max(1, int(max(math.Abs(dx), math.Abs(dy))))
	for i := 0; i <= steps; i++ {
		x := a.X + int(dx*float64(i)/float64(steps))
		y := a.Y + int(dy*float64(i)/float64(steps))
		img.SetRGBA(x, y, ink)
		img.SetRGBA(x, y+1, ink)
	}
}

func previewFit(src, dst image.Rectangle) image.Rectangle {
	scale := min(float64(dst.Dx())/float64(src.Dx()), float64(dst.Dy())/float64(src.Dy()))
	w, h := max(1, int(float64(src.Dx())*scale)), max(1, int(float64(src.Dy())*scale))
	x, y := dst.Min.X+(dst.Dx()-w)/2, dst.Min.Y+(dst.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

func drawPreview(ctx context.Context, nodes []model.Node, edges []model.Edge, result *previewResult, load func(string) image.Image) (*image.RGBA, error) {
	img := image.NewRGBA(image.Rect(0, 0, previewWidth, previewHeight))
	previewFill(img, img.Bounds(), previewPaper)
	previewFill(img, image.Rect(0, 0, previewWidth, 40), previewInk)
	previewText(img, 18, 25, 680, result.Canvas.Name, previewPaper)
	previewText(img, 714, 25, 300, fmt.Sprintf("%s   %d/%d nodes   rev %d", result.Scope, len(nodes), result.Matched, result.Canvas.Revision), previewPaper)
	if len(nodes) == 0 {
		previewText(img, 410, 360, 300, "No nodes in this view", previewInk)
		return img, nil
	}
	view := image.Rect(18, 58, previewWidth-18, previewHeight-40)
	b := result.Bounds
	scale := min(float64(view.Dx())/max(1, b.W), float64(view.Dy())/max(1, b.H))
	x0 := (float64(previewWidth) - b.W*scale) / 2
	y0 := float64(view.Min.Y) + (float64(view.Dy())-b.H*scale)/2
	boxes := make(map[string]image.Rectangle, len(nodes))
	for i, n := range nodes {
		// Clip in world space before projecting, including extreme zooms.
		x := int(x0 + max(0, n.X-b.X)*scale)
		y := int(y0 + max(0, n.Y-b.Y)*scale)
		x2 := int(x0 + min(b.W, n.X+n.W-b.X)*scale)
		y2 := int(y0 + min(b.H, n.Y+n.H-b.Y)*scale)
		r := image.Rect(x, y, max(x+3, x2), max(y+3, y2)).Intersect(view)
		boxes[n.ID] = r
		if i < 32 {
			result.Titles = append(result.Titles, n.Name)
		}
		if n.Kind == "frame" {
			previewFill(img, r, previewBlue)
			previewFill(img, r.Inset(2), color.RGBA{226, 236, 252, 255})
			if r.Dy() >= 20 {
				previewText(img, x+6, y+15, r.Dx()-12, fmt.Sprintf("%d FRAME  %s", i+1, n.Name), previewBlue)
			}
		}
	}
	cache := map[string]image.Image{}
	for i, n := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if n.Kind == "frame" {
			continue
		}
		r := boxes[n.ID]
		accent := previewInk
		if n.Kind == "image" {
			accent = color.RGBA{26, 120, 109, 255}
		} else if n.Kind == "text" {
			accent = color.RGBA{145, 89, 31, 255}
		}
		previewFill(img, r, accent)
		body := r.Inset(2)
		if r.Dy() >= 20 {
			previewText(img, r.Min.X+5, r.Min.Y+14, r.Dx()-10, fmt.Sprintf("%d %s  %s", i+1, strings.ToUpper(n.Kind), n.Name), previewPaper)
			body.Min.Y += 18
		}
		if body.Empty() {
			continue
		}
		previewFill(img, body, color.RGBA{255, 255, 255, 255})
		if n.Kind == "image" && load != nil && body.Dx() >= 16 && body.Dy() >= 16 {
			thumb, ok := cache[n.Path]
			if !ok && len(cache) < previewMaxImages {
				thumb = load(n.Path)
				cache[n.Path] = thumb
			}
			if thumb != nil {
				xdraw.ApproxBiLinear.Scale(img, previewFit(thumb.Bounds(), body), thumb, thumb.Bounds(), draw.Over, nil)
				result.Thumbnails++
				continue
			}
		}
		if body.Dy() >= 20 {
			label := n.Name
			if n.Kind == "text" && n.Text != "" {
				label = n.Text
			}
			previewText(img, body.Min.X+4, body.Min.Y+15, body.Dx()-8, label, previewInk)
		}
	}
	// Edges are graphical annotations only. Never fetch endpoints outside the view.
	for _, e := range edges {
		from, to := boxes[e.From], boxes[e.To]
		if from.Empty() || to.Empty() {
			continue
		}
		a, b := from.Min.Add(from.Max).Div(2), to.Min.Add(to.Max).Div(2)
		if a == b {
			continue
		}
		ink := previewBlue
		switch e.Kind {
		case "derived":
			ink = color.RGBA{145, 73, 167, 255}
		case "sequence":
			ink = color.RGBA{192, 100, 27, 255}
		}
		previewLine(img, a, b, ink)
		theta := math.Atan2(float64(a.Y-b.Y), float64(a.X-b.X))
		for _, angle := range []float64{theta - 0.5, theta + 0.5} {
			previewLine(img, b, b.Add(image.Pt(int(10*math.Cos(angle)), int(10*math.Sin(angle)))), ink)
		}
		result.Edges++
		if result.Edges == previewMaxEdges {
			break
		}
	}
	previewText(img, 18, previewHeight-14, 900, "Blue: reference     Purple: derived     Orange: sequence", previewInk)
	return img, ctx.Err()
}
