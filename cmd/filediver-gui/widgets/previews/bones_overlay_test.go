package previews

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/bones"
	"github.com/xypwn/filediver/stingray/unit"
)

func TestCollectBoneOverlayPoints_UnitAndExtraBones(t *testing.T) {
	jointHash := stingray.Sum("root").Thin()
	extraHash := stingray.Sum("g_destroyer_broken_front").Thin()

	info := &unit.Info{
		Bones: []unit.Bone{
			{
				NameHash: jointHash,
				Index:    0,
				Matrix:   mgl32.Translate3D(1, 2, 3),
			},
		},
	}
	bonesInfo := &bones.Info{
		NameMap: map[stingray.ThinHash]string{
			jointHash: "root",
			extraHash: "g_destroyer_broken_front",
		},
		Hashes: []stingray.ThinHash{jointHash, extraHash},
	}
	animPositions := []mgl32.Vec3{
		{1, 2, 3},
		{10, 20, 30},
	}
	animBoneMap := []int{0, -1}

	points := collectBoneOverlayPoints(info, bonesInfo, nil, animPositions, animBoneMap, nil)
	if len(points) != 2 {
		t.Fatalf("got %d overlay points, want 2: %+v", len(points), points)
	}
	if points[0].Name != "root" || points[0].ExtraBone || points[0].Position != (mgl32.Vec3{1, 2, 3}) {
		t.Fatalf("unexpected unit joint point: %+v", points[0])
	}
	if points[1].Name != "g_destroyer_broken_front" || !points[1].ExtraBone || points[1].Position != (mgl32.Vec3{10, 20, 30}) {
		t.Fatalf("unexpected extra .bones point: %+v", points[1])
	}
}

func TestProjectAndPickHoveredBone(t *testing.T) {
	view := mgl32.LookAt(0, 0, 10, 0, 0, 0, 0, 1, 0)
	proj := mgl32.Perspective(mgl32.DegToRad(60), 1.0, 0.1, 100.0)
	mvp := proj.Mul4(view)

	viewPos := imgui.NewVec2(100, 50)
	viewSize := imgui.NewVec2(800, 800)

	points := []boneOverlayPoint{
		{Name: "center_bone", Index: 0, Position: mgl32.Vec3{0, 0, 0}},
		{Name: "overlap_bone", Index: 1, Position: mgl32.Vec3{0.01, 0, 0}},
		{Name: "far_bone", Index: 2, Position: mgl32.Vec3{3, 2, 0}},
	}

	// Hovering right at center of viewport (500, 450) should pick center_bone and report overlap_bone.
	projected, hoveredIdx, overlapping := projectAndPickHoveredBone(points, mvp, viewPos, viewSize, imgui.NewVec2(500, 450), 10.0)
	if len(projected) != 3 {
		t.Fatalf("got %d projected points, want 3", len(projected))
	}
	if hoveredIdx != 0 || projected[hoveredIdx].Point.Name != "center_bone" {
		t.Fatalf("hoveredIdx = %d (%v), want 0 (center_bone)", hoveredIdx, projected[hoveredIdx].Point.Name)
	}
	if len(overlapping) != 1 || overlapping[0] != 1 {
		t.Fatalf("overlapping = %v, want [1]", overlapping)
	}

	// Hovering far away from any projected bone should return -1.
	_, missIdx, missOverlap := projectAndPickHoveredBone(points, mvp, viewPos, viewSize, imgui.NewVec2(110, 60), 10.0)
	if missIdx != -1 || len(missOverlap) != 0 {
		t.Fatalf("expected no hover hit, got idx=%d overlap=%v", missIdx, missOverlap)
	}
}

func TestCollectBoneOverlayPoints_RealCyFleetShip01(t *testing.T) {
	const gameDir = "C:/Program Files (x86)/Steam/steamapps/common/Helldivers 2/data"
	if _, err := os.Stat(gameDir); err != nil {
		t.Skipf("installed HD2 data directory not present: %v", err)
	}

	dataDir, err := stingray.OpenDataDir(context.Background(), gameDir, nil)
	if err != nil {
		t.Fatalf("OpenDataDir: %v", err)
	}

	shipHash := stingray.Hash{Value: 0x99cb7f36f9a951f9}
	unitRaw, err := dataDir.Read(stingray.NewFileID(shipHash, stingray.Sum("unit")), stingray.DataMain)
	if err != nil {
		t.Fatalf("Read unit: %v", err)
	}
	unitInfo, err := unit.LoadInfo(bytes.NewReader(unitRaw))
	if err != nil {
		t.Fatalf("LoadInfo: %v", err)
	}

	bonesRaw, err := dataDir.Read(stingray.NewFileID(shipHash, stingray.Sum("bones")), stingray.DataMain)
	if err != nil {
		t.Fatalf("Read bones: %v", err)
	}
	bonesInfo, err := bones.LoadBones(bytes.NewReader(bonesRaw))
	if err != nil {
		t.Fatalf("LoadBones: %v", err)
	}

	animRaw, err := dataDir.Read(stingray.NewFileID(stingray.Hash{Value: 0x9fb3d71c17434915}, stingray.Sum("animation")), stingray.DataMain)
	if err != nil {
		t.Fatalf("Read crash animation: %v", err)
	}
	clip, err := animation.LoadAnimation(bytes.NewReader(animRaw))
	if err != nil {
		t.Fatalf("LoadAnimation: %v", err)
	}

	tracks := makeAnimationTracks(clip)
	animPositions, _, _ := sampleAnimation(clip, tracks, 0)

	unitBonesByHash := make(map[stingray.ThinHash]int, len(unitInfo.Bones))
	for i, b := range unitInfo.Bones {
		unitBonesByHash[b.NameHash] = i
	}
	animBoneMap := make([]int, len(bonesInfo.Hashes))
	for i, h := range bonesInfo.Hashes {
		animBoneMap[i] = -1
		if idx, ok := unitBonesByHash[h]; ok {
			animBoneMap[i] = idx
		}
	}

	points := collectBoneOverlayPoints(unitInfo, bonesInfo, nil, animPositions, animBoneMap, nil)
	found := make(map[string]boneOverlayPoint)
	for _, pt := range points {
		found[pt.Name] = pt
	}
	for _, want := range []string{"g_destroyer_broken_front", "g_destroyer_broken_back"} {
		pt, ok := found[want]
		if !ok {
			t.Fatalf("missing expected bone overlay point %s", want)
		}
		if !pt.ExtraBone {
			t.Fatalf("expected %s to have ExtraBone=true, got %+v", want, pt)
		}
	}
}
