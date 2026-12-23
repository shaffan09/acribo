package visual

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"time"

	"gioui.org/op/paint"

	"looz.ws/typstify/typst"
	"looz.ws/typstify/utils"
)

// renderer creates images of formulas with Typst. It is used for the ones with functions
// which are not known here.
type renderer struct {
	queue   *utils.UIQueue
	images  map[renderKey]*paint.ImageOp // nil while it is rendered, or if it failed
	running chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
}

type renderKey struct {
	source string
	size   float32
	color  color.NRGBA
}

const (
	maxImages     = 200
	renderTimeout = 20 * time.Second
)

// image returns the image of a formula, or nil if it is not available yet.
func (r *renderer) image(key renderKey) *paint.ImageOp {
	if img, ok := r.images[key]; ok {
		return img
	}
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
		r.running = make(chan struct{}, 2)
	}
	if r.images == nil || len(r.images) > maxImages {
		r.images = make(map[renderKey]*paint.ImageOp)
	}
	r.images[key] = nil

	go func() {
		select {
		case r.running <- struct{}{}:
			defer func() { <-r.running }()
		case <-r.ctx.Done():
			return
		}
		ctx, cancel := context.WithTimeout(r.ctx, renderTimeout)
		defer cancel()
		data, err := typst.RenderFormula(ctx, key.source, typst.FormulaOptions{Display: true, Size: key.size, Color: key.color})
		if err != nil {
			return // It may use names of the document.
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		r.queue.Post(func() {
			image := paint.NewImageOp(img)
			r.images[key] = &image
		})
	}()
	return nil
}

func (r *renderer) close() {
	if r.cancel != nil {
		r.cancel()
	}
}
