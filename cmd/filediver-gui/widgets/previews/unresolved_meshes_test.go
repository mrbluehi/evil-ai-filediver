package previews

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
)

func makeTestMeshInfo(name stingray.ThinHash, meshType unit.MeshHeaderType, numIndices uint32, materials ...stingray.ThinHash) unit.MeshInfo {
	return unit.MeshInfo{
		Header: unit.MeshHeader{
			MeshType: meshType,
			MeshName: name,
		},
		Materials: materials,
		Groups: []unit.MeshGroup{
			{NumIndices: numIndices},
		},
	}
}

func TestSelectUnitMeshesForPreview_UnresolvedLODGroups(t *testing.T) {
	cullingHash := stingray.Sum("c_culling").Thin()
	cullingMat := stingray.Sum("culling").Thin()
	shadowMat := stingray.Sum("m_shadow").Thin()
	hullSlotA := stingray.ThinHash{Value: 0x981919a4}
	hullSlotB := stingray.ThinHash{Value: 0xd57fa073}

	thinLookup := map[stingray.ThinHash]string{
		cullingHash: "c_culling",
		cullingMat:  "culling",
		shadowMat:   "m_shadow",
	}
	lookupThin := func(h stingray.ThinHash) string {
		if s, ok := thinLookup[h]; ok {
			return s
		}
		return h.String()
	}

	meshInfos := []unit.MeshInfo{
		makeTestMeshInfo(cullingHash, unit.MeshTypeUnknown00, 36, cullingMat),
		makeTestMeshInfo(stingray.ThinHash{Value: 0xd0cdb04d}, 0x00a, 1248, shadowMat),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x54c660a6}, 0x00a, 13290, shadowMat),
		makeTestMeshInfo(stingray.ThinHash{Value: 0xdb71722d}, 0x009, 885, hullSlotB),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x1d67b9a3}, 0x089, 2034, hullSlotB),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x71b77572}, 0x089, 3732, hullSlotB),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x0ba96548}, 0x089, 5388, hullSlotB),
		makeTestMeshInfo(stingray.ThinHash{Value: 0xc5fe6b43}, 0x009, 11304, hullSlotA),
		makeTestMeshInfo(stingray.ThinHash{Value: 0xaac9c604}, 0x089, 27984, hullSlotA),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x39bba4f0}, 0x089, 70491, hullSlotA),
		makeTestMeshInfo(stingray.ThinHash{Value: 0x54bd855f}, 0x089, 157548, hullSlotA),
	}

	lodGroups := []unit.LODGroup{
		{
			Entries: []unit.LODEntry{
				{Detail: struct{ Max, Min float32 }{Max: 1.0, Min: 0.5216}, Indices: []uint32{10, 6}},
				{Detail: struct{ Max, Min float32 }{Max: 0.5216, Min: 0.2341}, Indices: []uint32{5, 9}},
				{Detail: struct{ Max, Min float32 }{Max: 0.2341, Min: 0.0469}, Indices: []uint32{4, 8}},
				{Detail: struct{ Max, Min float32 }{Max: 0.0469, Min: 0.0}, Indices: []uint32{3, 7}},
			},
		},
		{
			Entries: []unit.LODEntry{
				{Detail: struct{ Max, Min float32 }{Max: 1.0, Min: 0.4664}, Indices: []uint32{1}},
				{Detail: struct{ Max, Min float32 }{Max: 0.4664, Min: 0.0}, Indices: []uint32{2}},
			},
		},
	}

	expectedVisibleByLOD := [][]string{
		{"0x54bd855f", "0x0ba96548"},
		{"0x39bba4f0", "0x71b77572"},
		{"0xaac9c604", "0x1d67b9a3"},
		{"0xc5fe6b43", "0xdb71722d"},
	}

	for lod, wantVisible := range expectedVisibleByLOD {
		selected, shownDefault, maxLOD := selectUnitMeshesForPreview(cyFleetShip01UnitHash, meshInfos, lodGroups, lod, lookupThin, nil, nil)
		if maxLOD != 3 {
			t.Fatalf("LOD %d: maxLOD = %d, want 3", lod, maxLOD)
		}
		for _, name := range wantVisible {
			if _, ok := selected[name]; !ok {
				t.Fatalf("LOD %d: missing expected visible mesh %s (got %v)", lod, name, selected)
			}
			if !shownDefault[name] {
				t.Fatalf("LOD %d: expected %s to be shown by default", lod, name)
			}
		}
		if shown, ok := shownDefault["c_culling"]; !ok || shown {
			t.Fatalf("LOD %d: expected c_culling to be selected and hidden by default, got shown=%v ok=%v", lod, shown, ok)
		}
		shadowName := "0xd0cdb04d"
		if lod > 0 {
			shadowName = "0x54c660a6"
		}
		if shown, ok := shownDefault[shadowName]; !ok || shown {
			t.Fatalf("LOD %d: expected %s to be selected and hidden by default, got shown=%v ok=%v", lod, shadowName, shown, ok)
		}
	}

	// Non-edge-case unit with the exact same layout: all active LOD0 sub-meshes stay
	// in selected (toggleable in tree) and maxLOD stays 3, while only the single
	// largest visible mesh is shown by default.
	selected, shownDefault, maxLOD := selectUnitMeshesForPreview(stingray.Hash{Value: 0x1111}, meshInfos, lodGroups, 0, lookupThin, nil, nil)
	if maxLOD != 3 {
		t.Fatalf("generic unit LOD0: maxLOD = %d, want 3", maxLOD)
	}
	for _, name := range []string{"c_culling", "0xd0cdb04d", "0x54bd855f", "0x0ba96548"} {
		if _, ok := selected[name]; !ok {
			t.Fatalf("generic unit LOD0: missing mesh %s in selected (got %v)", name, selected)
		}
	}
	if !shownDefault["0x54bd855f"] {
		t.Fatalf("generic unit LOD0: expected largest unresolved mesh 0x54bd855f to be shown by default")
	}
	for _, hidden := range []string{"0x0ba96548", "c_culling", "0xd0cdb04d"} {
		if shownDefault[hidden] {
			t.Fatalf("generic unit LOD0: expected %s to be hidden by default", hidden)
		}
	}
}

func TestSelectUnitMeshesForPreview_MixedNamedAndUnresolved(t *testing.T) {
	bodyHash := stingray.Sum("g_body").Thin()
	unresolvedHash := stingray.ThinHash{Value: 0x12345678}
	mainMat := stingray.ThinHash{Value: 0xaaaaaaaa}

	lookupThin := func(h stingray.ThinHash) string {
		if h == bodyHash {
			return "g_body"
		}
		return h.String()
	}

	meshInfos := []unit.MeshInfo{
		makeTestMeshInfo(bodyHash, unit.MeshTypeUnknown02, 300, mainMat),
		makeTestMeshInfo(unresolvedHash, unit.MeshTypeUnknown02, 150, mainMat),
	}

	selected, shownDefault, maxLOD := selectUnitMeshesForPreview(stingray.Hash{Value: 0x2222}, meshInfos, nil, 0, lookupThin, nil, nil)
	if maxLOD != 0 {
		t.Fatalf("maxLOD = %d, want 0", maxLOD)
	}
	if _, ok := selected["body"]; !ok || !shownDefault["body"] {
		t.Fatalf("expected named mesh 'body' to be selected and shown, got selected=%v shown=%v", selected, shownDefault)
	}
	if _, ok := selected["0x12345678"]; !ok || shownDefault["0x12345678"] {
		t.Fatalf("expected unresolved mesh '0x12345678' to be selected and hidden by default, got selected=%v shown=%v", selected, shownDefault)
	}
}

func TestSelectUnitMeshesForPreview_RealCyFleetShip01(t *testing.T) {
	const gameDir = "C:/Program Files (x86)/Steam/steamapps/common/Helldivers 2/data"
	if _, err := os.Stat(gameDir); err != nil {
		t.Skipf("installed HD2 data directory not present: %v", err)
	}

	dataDir, err := stingray.OpenDataDir(context.Background(), gameDir, nil)
	if err != nil {
		t.Fatalf("OpenDataDir: %v", err)
	}

	raw, err := dataDir.Read(stingray.NewFileID(stingray.Hash{Value: 0x99cb7f36f9a951f9}, stingray.Sum("unit")), stingray.DataMain)
	if err != nil {
		t.Fatalf("Read cy_fleet_ship_01.unit: %v", err)
	}
	info, err := unit.LoadInfo(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("LoadInfo: %v", err)
	}

	hashLookup := make(map[stingray.Hash]string)
	thinLookup := make(map[stingray.ThinHash]string)
	for _, s := range hashes.ParseHashes(hashes.Hashes) {
		h := stingray.Sum(s)
		hashLookup[h] = s
		thinLookup[h.Thin()] = s
	}
	for _, s := range hashes.ParseHashes(hashes.ThinHashes) {
		thinLookup[stingray.Sum(s).Thin()] = s
	}

	lookupHash := func(h stingray.Hash) string {
		if s, ok := hashLookup[h]; ok {
			return s
		}
		return h.String()
	}
	lookupThin := func(h stingray.ThinHash) string {
		if s, ok := thinLookup[h]; ok {
			return s
		}
		return h.String()
	}

	selected, shownDefault, maxLOD := selectUnitMeshesForPreview(cyFleetShip01UnitHash, info.MeshInfos, info.LODGroups, 0, lookupThin, info.Materials, lookupHash)
	if maxLOD != 3 {
		t.Fatalf("cy_fleet_ship_01 maxLOD = %d, want 3", maxLOD)
	}
	for _, want := range []string{"0x54bd855f", "0x0ba96548"} {
		if _, ok := selected[want]; !ok || !shownDefault[want] {
			t.Fatalf("cy_fleet_ship_01 LOD0 missing visible mesh %s (selected=%v shown=%v)", want, selected, shownDefault)
		}
	}
	for _, hidden := range []string{"c_culling", "0xd0cdb04d"} {
		if shown, ok := shownDefault[hidden]; !ok || shown {
			t.Fatalf("cy_fleet_ship_01 expected %s selected & hidden by default, got ok=%v shown=%v", hidden, ok, shown)
		}
	}
}
