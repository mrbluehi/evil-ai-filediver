package previews

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestComputePanModelDelta_StaysInScreenPlane(t *testing.T) {
	angles := []mgl32.Vec2{
		{0, 0},
		{0.8, 0.5},
		{-1.2, -0.9},
		{2.3, 1.4},
	}
	distances := []float32{10, 500}
	vfov := mgl32.DegToRad(60)
	const viewHeight float32 = 800
	const mdX float32 = 16
	const mdY float32 = -12

	for _, rot := range angles {
		for _, dist := range distances {
			pv := UnitPreviewState{
				vfov:         vfov,
				viewDistance: dist,
				viewRotation: rot,
				model:        stingrayToGLCoords,
				animTime:     -1,
			}
			_, _, view, _ := pv.computeMVP(16.0/9.0, false)
			delta := computePanModelDelta(mdX, mdY, viewHeight, dist, vfov, view, pv.model)
			if delta.W() != 0 {
				t.Fatalf("rot=%v dist=%v: delta.W() = %v, want 0", rot, dist, delta.W())
			}

			viewDelta := view.Mul4x1(pv.model.Mul4x1(delta))
			if math.Abs(float64(viewDelta.Z())) >= 1e-4 {
				t.Fatalf("rot=%v dist=%v: viewDelta.Z() = %v, want ~0 (zoom drift)", rot, dist, viewDelta.Z())
			}

			worldPerPixel := (2.0 * dist * float32(math.Tan(float64(vfov)/2.0))) / viewHeight
			wantX := mdX * worldPerPixel
			wantY := -mdY * worldPerPixel
			if viewDelta.X() <= 0 || math.Abs(float64(viewDelta.X()-wantX)) >= 1e-4 {
				t.Fatalf("rot=%v dist=%v: viewDelta.X() = %v, want %v", rot, dist, viewDelta.X(), wantX)
			}
			if viewDelta.Y() <= 0 || math.Abs(float64(viewDelta.Y()-wantY)) >= 1e-4 {
				t.Fatalf("rot=%v dist=%v: viewDelta.Y() = %v, want %v", rot, dist, viewDelta.Y(), wantY)
			}
		}
	}
}
