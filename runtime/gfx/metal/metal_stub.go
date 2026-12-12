//go:build !(darwin && arm64)

package metal

import (
	"errors"

	"github.com/Mahoo12138/tynel/runtime/gfx/raster"
	"github.com/Mahoo12138/tynel/runtime/gfx/scene"
	"github.com/Mahoo12138/tynel/runtime/text/atlas"
)

var errUnsupported = errors.New("metal: 仅支持 darwin/arm64 平台")

type Renderer struct{}

func NewRenderer() (*Renderer, error) { return nil, errUnsupported }
func (r *Renderer) DeviceName() string { return "" }
func (r *Renderer) LastStats() FrameStats { return FrameStats{} }
func (r *Renderer) Close() {}
func (r *Renderer) SyncAtlas(atlases *atlas.Set) error { return errUnsupported }
func (r *Renderer) PresentToLayer(layerPtr uintptr, sc *scene.Scene, physW, physH int, scale float32, syncTransaction bool) error {
	return errUnsupported
}
func (r *Renderer) PresentDisplayList(layerPtr uintptr, data []byte, physW, physH int, scale float32, syncTransaction bool) error {
	return errUnsupported
}
func (r *Renderer) RenderOffscreen(sc *scene.Scene, physW, physH int, scale float32) (*raster.Image, error) {
	return nil, errUnsupported
}
