package previews

import (
	"fmt"
	"math"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/unit"
)

type boneOverlayPoint struct {
	Name      string
	Hash      stingray.ThinHash
	Index     int
	Position  mgl32.Vec3
	ExtraBone bool
}

type projectedBonePoint struct {
	Point  boneOverlayPoint
	Screen imgui.Vec2
	Depth  float32
}

func resolveBoneOverlayName(h stingray.ThinHash, bonesInfo *bones.Info, lookupThinHash func(stingray.ThinHash) string) string {
	if bonesInfo != nil {
		if name := bonesInfo.NameMap[h]; name != "" {
			return name
		}
	}
	if lookupThinHash != nil {
		return lookupThinHash(h)
	}
	return h.String()
}

func collectBoneOverlayPoints(
	info *unit.Info,
	bonesInfo *bones.Info,
	animationGlobals []mgl32.Mat4,
	animPositions []mgl32.Vec3,
	animBoneMap []int,
	lookupThinHash func(stingray.ThinHash) string,
) []boneOverlayPoint {
	if lookupThinHash == nil {
		lookupThinHash = func(h stingray.ThinHash) string { return h.String() }
	}

	var points []boneOverlayPoint
	seenUnitHashes := make(map[stingray.ThinHash]bool)

	if info != nil {
		useAnimGlobals := len(animationGlobals) == len(info.Bones) && len(info.Bones) > 0
		points = make([]boneOverlayPoint, 0, len(info.Bones))
		for i, bone := range info.Bones {
			pos := bone.Matrix.Col(3).Vec3()
			if useAnimGlobals {
				pos = animationGlobals[i].Col(3).Vec3()
			}
			points = append(points, boneOverlayPoint{
				Name:      resolveBoneOverlayName(bone.NameHash, bonesInfo, lookupThinHash),
				Hash:      bone.NameHash,
				Index:     i,
				Position:  pos,
				ExtraBone: false,
			})
			seenUnitHashes[bone.NameHash] = true
		}
	}

	if bonesInfo != nil && len(animPositions) > 0 {
		for animIdx := 0; animIdx < len(bonesInfo.Hashes) && animIdx < len(animPositions); animIdx++ {
			if animIdx < len(animBoneMap) && animBoneMap[animIdx] >= 0 {
				continue
			}
			h := bonesInfo.Hashes[animIdx]
			if seenUnitHashes[h] {
				continue
			}
			points = append(points, boneOverlayPoint{
				Name:      resolveBoneOverlayName(h, bonesInfo, lookupThinHash),
				Hash:      h,
				Index:     animIdx,
				Position:  animPositions[animIdx],
				ExtraBone: true,
			})
		}
	}

	return points
}

func projectAndPickHoveredBone(
	points []boneOverlayPoint,
	mvp mgl32.Mat4,
	viewPos, viewSize, mousePos imgui.Vec2,
	hoverRadius float32,
) ([]projectedBonePoint, int, []int) {
	if viewSize.X <= 0 || viewSize.Y <= 0 || len(points) == 0 {
		return nil, -1, nil
	}

	projected := make([]projectedBonePoint, 0, len(points))
	hoveredIdx := -1
	bestDistSq := hoverRadius * hoverRadius
	bestDepth := float32(math.Inf(1))

	for _, pt := range points {
		clip := mvp.Mul4x1(pt.Position.Vec4(1))
		if clip.W() <= 0 || math.IsNaN(float64(clip.W())) || math.IsInf(float64(clip.W()), 0) {
			continue
		}
		ndc := clip.Vec3().Mul(1 / clip.W())
		if ndc[2] < -1 || ndc[2] > 1 {
			continue
		}
		screen := imgui.NewVec2(
			viewPos.X+(ndc[0]+1)*0.5*viewSize.X,
			viewPos.Y+(1-ndc[1])*0.5*viewSize.Y,
		)
		if screen.X < viewPos.X || screen.X > viewPos.X+viewSize.X || screen.Y < viewPos.Y || screen.Y > viewPos.Y+viewSize.Y {
			continue
		}

		projIdx := len(projected)
		projected = append(projected, projectedBonePoint{
			Point:  pt,
			Screen: screen,
			Depth:  ndc[2],
		})

		dx := screen.X - mousePos.X
		dy := screen.Y - mousePos.Y
		distSq := dx*dx + dy*dy
		if distSq <= bestDistSq {
			if distSq < bestDistSq-1e-3 || (math.Abs(float64(distSq-bestDistSq)) <= 1e-3 && ndc[2] < bestDepth) {
				hoveredIdx = projIdx
				bestDistSq = distSq
				bestDepth = ndc[2]
			}
		}
	}

	var overlapping []int
	if hoveredIdx >= 0 {
		center := projected[hoveredIdx].Screen
		const overlapRadiusSq = float32(4.0 * 4.0)
		for i, cand := range projected {
			if i == hoveredIdx {
				continue
			}
			dx := cand.Screen.X - center.X
			dy := cand.Screen.Y - center.Y
			if dx*dx+dy*dy <= overlapRadiusSq {
				overlapping = append(overlapping, i)
			}
		}
	}

	return projected, hoveredIdx, overlapping
}

func (pv *UnitPreviewState) drawBoneHoverOverlay(dl *imgui.DrawList, pos, size imgui.Vec2) {
	if !pv.showSkeleton || pv.captureMode || size.X <= 0 || size.Y <= 0 || (pv.rootUnitInfo == nil && pv.rootBonesInfo == nil) {
		return
	}

	modelPos, _, view, projection := pv.computeMVP(size.X/size.Y, false)
	sceneModel := pv.previewSceneModelMatrix(modelPos)
	mvp := projection.Mul4(view).Mul4(sceneModel)

	var animPositions []mgl32.Vec3
	if pv.animationPlayer.clip != nil {
		animPositions, _, _ = pv.animationPlayer.sample()
	}
	var animGlobals []mgl32.Mat4
	if pv.rootUnitInfo != nil && pv.animationPlayer.clip != nil && len(pv.animationGlobals) == len(pv.rootUnitInfo.Bones) {
		animGlobals = pv.animationGlobals
	}

	points := collectBoneOverlayPoints(
		pv.rootUnitInfo,
		pv.rootBonesInfo,
		animGlobals,
		animPositions,
		pv.animationBoneMap,
		pv.lookupThinHash,
	)
	if len(points) == 0 {
		return
	}

	mousePos := imgui.MousePos()
	mouseInView := mousePos.X >= pos.X && mousePos.X <= pos.X+size.X && mousePos.Y >= pos.Y && mousePos.Y <= pos.Y+size.Y
	projected, hoveredIdx, overlapping := projectAndPickHoveredBone(points, mvp, pos, size, mousePos, 10.0)
	if len(projected) == 0 {
		return
	}

	unitFill := imgui.ColorU32Vec4(imgui.NewVec4(0.20, 0.90, 0.35, 0.95))
	extraFill := imgui.ColorU32Vec4(imgui.NewVec4(0.15, 0.85, 0.95, 0.95))
	outlineCol := imgui.ColorU32Vec4(imgui.NewVec4(0.05, 0.05, 0.05, 0.95))
	hoverRingCol := imgui.ColorU32Vec4(imgui.NewVec4(1.0, 0.90, 0.15, 1.0))

	for _, p := range projected {
		fill := unitFill
		if p.Point.ExtraBone {
			fill = extraFill
		}
		dl.AddCircleFilled(p.Screen, 3.5, fill)
		dl.AddCircleV(p.Screen, 3.8, outlineCol, 12, 1.0)
	}

	if !mouseInView || hoveredIdx < 0 {
		return
	}

	hovered := projected[hoveredIdx]
	dl.AddCircleV(hovered.Screen, 6.5, hoverRingCol, 16, 2.0)

	kindLabel := "unit joint"
	if hovered.Point.ExtraBone {
		kindLabel = ".bones track"
	}
	lines := []string{
		hovered.Point.Name,
		fmt.Sprintf("0x%08x · #%d · %s · (%.2f, %.2f, %.2f)",
			hovered.Point.Hash.Value,
			hovered.Point.Index,
			kindLabel,
			hovered.Point.Position[0],
			hovered.Point.Position[1],
			hovered.Point.Position[2],
		),
	}
	if len(overlapping) > 0 {
		const maxOverlaps = 6
		limit := min(len(overlapping), maxOverlaps)
		for i := 0; i < limit; i++ {
			other := projected[overlapping[i]].Point
			otherKind := "joint"
			if other.ExtraBone {
				otherKind = ".bones"
			}
			lines = append(lines, fmt.Sprintf("  + %s (%s #%d)", other.Name, otherKind, other.Index))
		}
		if len(overlapping) > maxOverlaps {
			lines = append(lines, fmt.Sprintf("  +%d more overlapping bones", len(overlapping)-maxOverlaps))
		}
	}

	font := imgui.CurrentFont()
	fontSize := max(11.0, imgui.FontSize()*0.88)
	const padX = float32(6)
	const padY = float32(4)
	const lineGap = float32(2)

	maxWidth := float32(0)
	for _, line := range lines {
		sz := font.CalcTextSizeA(fontSize, math.MaxFloat32, 0, line)
		if sz.X > maxWidth {
			maxWidth = sz.X
		}
	}
	boxW := maxWidth + padX*2
	boxH := float32(len(lines))*fontSize + float32(max(0, len(lines)-1))*lineGap + padY*2

	boxPos := hovered.Screen.Add(imgui.NewVec2(12, -boxH*0.5))
	if boxPos.X+boxW > pos.X+size.X-4 {
		boxPos.X = hovered.Screen.X - boxW - 12
	}
	if boxPos.X < pos.X+4 {
		boxPos.X = pos.X + 4
	}
	if boxPos.Y+boxH > pos.Y+size.Y-4 {
		boxPos.Y = pos.Y + size.Y - boxH - 4
	}
	if boxPos.Y < pos.Y+4 {
		boxPos.Y = pos.Y + 4
	}

	backdrop := imgui.ColorU32Vec4(imgui.NewVec4(0.06, 0.07, 0.09, 0.90))
	border := imgui.ColorU32Vec4(imgui.NewVec4(1.0, 0.90, 0.15, 0.85))
	titleCol := imgui.ColorU32Vec4(imgui.NewVec4(1.0, 0.95, 0.65, 1.0))
	detailCol := imgui.ColorU32Vec4(imgui.NewVec4(0.86, 0.90, 0.96, 1.0))

	dl.AddRectFilled(boxPos, boxPos.Add(imgui.NewVec2(boxW, boxH)), backdrop)
	dl.AddRect(boxPos, boxPos.Add(imgui.NewVec2(boxW, boxH)), border)
	for i, line := range lines {
		col := detailCol
		if i == 0 {
			col = titleCol
		}
		textPos := imgui.NewVec2(boxPos.X+padX, boxPos.Y+padY+float32(i)*(fontSize+lineGap))
		dl.AddTextFontPtr(font, fontSize, textPos, col, line)
	}
}
