package previews

import (
	"github.com/xypwn/filediver/extractor"
	"github.com/xypwn/filediver/stingray"
)

// VisibleModelSelection snapshots the current unit preview's tree and per-mesh
// visibility so an export uses the same set of rendered model parts.
func (pv *UnitPreviewState) VisibleModelSelection() *extractor.VisibleModelSelection {
	if pv == nil || pv.rootHash.Type != UNIT || pv.rootHash.Name.Value == 0 {
		return nil
	}

	selection := &extractor.VisibleModelSelection{
		Root:      pv.rootHash,
		Instances: make(map[string]extractor.VisibleModelInstance),
	}
	rootRoute := pv.rootHash.Name.String()
	var visit func(unitPreviewNode, stingray.FileID, string, bool)
	visit = func(node unitPreviewNode, nodeID stingray.FileID, route string, parentVisible bool) {
		visible := parentVisible && node.shown
		for _, childID := range node.children {
			if child, isNode := pv.nodes[childID.Name]; isNode && childID != nodeID {
				childRoute := route
				if child.mountRoute != "" {
					childRoute = child.mountRoute
				}
				visit(child, childID, childRoute, visible)
				continue
			}

			objects, hasObjects := pv.objects[childID]
			if !hasObjects || childID.Type != UNIT {
				continue
			}
			instance := extractor.VisibleModelInstance{
				Unit:        childID,
				Visible:     visible,
				Meshes:      make(map[stingray.ThinHash]bool, len(objects)),
				NamedMeshes: make(map[string]bool, len(objects)),
			}
			for name, object := range objects {
				meshVisible, exists := pv.objectsShown[childID][name]
				if !exists {
					meshVisible = true
				}
				meshVisible = meshVisible && visible
				instance.NamedMeshes[name] = meshVisible
				if object.sourceMeshName.Value != 0 {
					instance.Meshes[object.sourceMeshName] = meshVisible
				}
			}
			selection.Instances[route] = instance
		}
	}
	visit(pv.root, pv.rootHash, rootRoute, true)
	if len(selection.Instances) == 0 {
		return nil
	}
	return selection
}
