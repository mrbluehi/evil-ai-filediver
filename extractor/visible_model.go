package extractor

import "github.com/xypwn/filediver/stingray"

// VisibleModelSelection is a snapshot of the unit preview's visibility tree
// taken when an export starts. Routes distinguish multiple instances of the
// same mounted unit in one preview.
type VisibleModelSelection struct {
	Root      stingray.FileID
	Instances map[string]VisibleModelInstance
}

// VisibleModelInstance describes one unit instance in a preview tree.
type VisibleModelInstance struct {
	Unit        stingray.FileID
	Visible     bool
	Meshes      map[stingray.ThinHash]bool
	NamedMeshes map[string]bool
}
