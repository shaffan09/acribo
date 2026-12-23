package visual

import (
	"bytes"
	"context"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/op/paint"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"looz.ws/typstify/typst"
	"looz.ws/typstify/utils"
)

// renderer creates images in the background: the ones of the document, and formulas with
// functions which are not known here. The latter are rendered with Typst.
type renderer struct {
	queue   *utils.UIQueue
	images  map[renderKey]*paint.ImageOp // nil while it is rendered, or if it failed
	files   map[string]*fileImage
	running chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
}

type renderKey struct {
	source string
	size   float32
	color  color.NRGBA
}

// fileImage is an image of the document.
type fileImage struct {
	op *paint.ImageOp
	// points is the size of a pixel.
	points float32
	// modTime is the time of the last change of the file, and version the number of times
	// it was loaded.
	modTime int64
	version int64
	done    bool
}

const (
	maxImages     = 200
	maxImageSize  = 2000
	renderTimeout = 20 * time.Second
)

// run executes a task in the background. Its result is used in the user interface.
func (r *renderer) run(task func(ctx context.Context) func()) {
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
		r.running = make(chan struct{}, 2)
	}
	go func() {
		select {
		case r.running <- struct{}{}:
			defer func() { <-r.running }()
		case <-r.ctx.Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.ctx, renderTimeout)
		defer cancel()
		if done := task(ctx); done != nil {
			r.queue.Post(done)
		}
	}()
}

// image returns the image of a formula, or nil if it is not available yet.
func (r *renderer) image(key renderKey) *paint.ImageOp {
	if img, ok := r.images[key]; ok {
		return img
	}
	if r.images == nil || len(r.images) > maxImages {
		r.images = make(map[renderKey]*paint.ImageOp)
	}
	r.images[key] = nil
	r.run(func(ctx context.Context) func() {
		data, err := typst.RenderFormula(ctx, key.source, typst.FormulaOptions{Display: true, Size: key.size, Color: key.color})
		if err != nil {
			return nil // It may use names of the document.
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		return func() {
			image := paint.NewImageOp(img)
			r.images[key] = &image
		}
	})
	return nil
}

// file returns an image of the document, or nil while it is loaded for the first time. It
// has no content if the file can't be displayed.
func (r *renderer) file(path string) *fileImage {
	f := r.files[path]
	if f == nil || !f.done {
		return nil
	}
	return f
}

// stamp loads an image if it was changed. The result is different for every version of it.
func (r *renderer) stamp(path string) int64 {
	changed := modTime(path)
	f := r.files[path]
	if f == nil {
		if r.files == nil || len(r.files) > maxImages {
			r.files = make(map[string]*fileImage)
		}
		f = &fileImage{modTime: -1}
		r.files[path] = f
	}
	if f.modTime != changed {
		f.modTime = changed
		r.run(func(ctx context.Context) func() {
			img, points := loadImage(ctx, path)
			return func() {
				if f.modTime != changed {
					return // It was changed again.
				}
				f.op, f.points, f.done = nil, points, true
				f.version++
				if img != nil {
					image := paint.NewImageOp(img)
					f.op = &image
				}
			}
		})
	}
	return f.version
}

// loadImage returns the image in a file, or nil, and the size of its pixels in points.
func loadImage(ctx context.Context, path string) (image.Image, float32) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0
	}
	points := float32(1)
	if slices.Contains([]string{".svg", ".pdf"}, strings.ToLower(filepath.Ext(path))) {
		if data, err = typst.RenderImage(ctx, path); err != nil {
			return nil, 0
		}
		points = 1.0 / typst.ImageScale
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0
	}
	size := img.Bounds().Size()
	if larger := max(size.X, size.Y); larger > maxImageSize {
		small := image.NewRGBA(image.Rect(0, 0, max(size.X*maxImageSize/larger, 1), max(size.Y*maxImageSize/larger, 1)))
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
		return small, points * float32(larger) / maxImageSize
	}
	return img, points
}

func (r *renderer) close() {
	if r.cancel != nil {
		r.cancel()
	}
}
