package unit

import (
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/extractor"
	extr_material "github.com/xypwn/filediver/extractor/material"
	"github.com/xypwn/filediver/stingray"
	stingrayunit "github.com/xypwn/filediver/stingray/unit"
)

const (
	maxMountedExportDepth = 4
	maxMountedExportCount = 64
)

type mountExportState struct {
	entities    map[stingray.Hash]datalib.Entity
	unitsByPath map[stingray.Hash][]stingray.Hash
	ancestry    map[stingray.Hash]bool
	namespaces  map[uint32]bool
	count       int
}

func newMountExportState() (*mountExportState, error) {
	entities, err := datalib.ParseEntityComponentSettings()
	if err != nil {
		return nil, err
	}
	state := &mountExportState{
		entities:    entities,
		unitsByPath: make(map[stingray.Hash][]stingray.Hash),
		ancestry:    make(map[stingray.Hash]bool),
		namespaces:  make(map[uint32]bool),
	}
	unitComponentType := datalib.Sum("UnitComponentData")
	for entityPath, entityData := range entities {
		component, ok := entityData.Components[unitComponentType].(datalib.UnitComponent)
		if !ok || component.UnitPath.Value == 0 {
			continue
		}
		state.unitsByPath[component.UnitPath] = append(state.unitsByPath[component.UnitPath], entityPath)
	}
	for unitPath := range state.unitsByPath {
		slices.SortFunc(state.unitsByPath[unitPath], stingray.Hash.Cmp)
	}
	return state, nil
}

func (state *mountExportState) entitiesForUnit(unitPath stingray.Hash) []stingray.Hash {
	unitComponentType := datalib.Sum("UnitComponentData")
	if entityData, ok := state.entities[unitPath]; ok {
		if component, ok := entityData.Components[unitComponentType].(datalib.UnitComponent); ok &&
			component.UnitPath == unitPath && hasMountExportRecords(entityData) {
			return []stingray.Hash{unitPath}
		}
	}
	var result []stingray.Hash
	for _, entityPath := range state.unitsByPath[unitPath] {
		if hasMountExportRecords(state.entities[entityPath]) {
			result = append(result, entityPath)
		}
	}
	return result
}

func hasMountExportRecords(entityData datalib.Entity) bool {
	component, ok := entityData.Components[datalib.Sum("MountComponentData")].(datalib.MountComponent)
	if !ok {
		return false
	}
	for _, mount := range component.Infos {
		if mount.Path.Value != 0 && mount.AttachNode.Value != 0 {
			return true
		}
	}
	return false
}

func (state *mountExportState) skeletonNamespace(route string) uint32 {
	for salt := uint32(0); ; salt++ {
		value := stingray.Sum(fmt.Sprintf("filediver/mounted-export/%s/%d", route, salt)).Thin().Value
		if value == 0 {
			continue
		}
		if !state.namespaces[value] {
			state.namespaces[value] = true
			return value
		}
	}
}

func exportMountedModels(
	ctx *extractor.Context,
	doc *gltf.Document,
	imgOpts *extr_material.ImageOptions,
	parentNode *uint32,
	parentInfo *stingrayunit.Info,
	state *mountExportState,
	entityPaths []stingray.Hash,
	depth int,
	route string,
) {
	if depth >= maxMountedExportDepth || state.count >= maxMountedExportCount {
		return
	}
	if parentNode == nil || *parentNode >= uint32(len(doc.Nodes)) {
		ctx.Warnf("Skipping mounted model export: parent model has no exported skeleton to attach it to")
		return
	}

	unitComponentType := datalib.Sum("UnitComponentData")
	mountComponentType := datalib.Sum("MountComponentData")
	seen := make(map[string]bool)
	for _, entityPath := range entityPaths {
		entityData, ok := state.entities[entityPath]
		if !ok {
			continue
		}
		component, ok := entityData.Components[mountComponentType].(datalib.MountComponent)
		if !ok {
			continue
		}
		for mountIndex, mount := range component.Infos {
			if mount.Path.Value == 0 || mount.AttachNode.Value == 0 {
				continue
			}
			childEntity, exists := state.entities[mount.Path]
			if !exists {
				ctx.Warnf("Skipping mounted model: entity %v was not found", ctx.LookupHash(mount.Path))
				continue
			}
			childUnit, ok := childEntity.Components[unitComponentType].(datalib.UnitComponent)
			if !ok || childUnit.UnitPath.Value == 0 {
				ctx.Warnf("Skipping mounted entity %v: it has no unit model", ctx.LookupHash(mount.Path))
				continue
			}
			mountKey := fmt.Sprintf("%016x/%08x/%08x", mount.Path.Value, mount.AttachNode.Value, mount.Name.Value)
			if seen[mountKey] {
				continue
			}
			seen[mountKey] = true
			if state.ancestry[childUnit.UnitPath] {
				ctx.Warnf("Skipping cyclic mounted model %v", ctx.LookupHash(childUnit.UnitPath))
				continue
			}
			if depth+1 > maxMountedExportDepth || state.count >= maxMountedExportCount {
				ctx.Warnf("Stopped mounted-model export at the %d-model safety limit", maxMountedExportCount)
				return
			}

			childID := stingray.NewFileID(childUnit.UnitPath, stingray.Sum("unit"))
			if !ctx.Exists(childID, stingray.DataMain) {
				ctx.Warnf("Skipping mounted model %v: unit data is missing", ctx.LookupHash(childUnit.UnitPath))
				continue
			}

			// Resolve the host bone before loading the child unit. AddSkeleton may
			// extend the shared thin-hash lookup while importing the child's rig.
			attachmentParent := findMountedBone(ctx, doc, parentNode, parentInfo, mount.AttachNode)
			var childRootTransform mgl32.Mat4
			if attachmentParent == nil {
				if parentInfo == nil {
					ctx.Warnf("Skipping mounted model %v: attachment bone %v is not in the exported skeleton", ctx.LookupHash(mount.Path), ctx.LookupThinHash(mount.AttachNode))
					continue
				}
				rawMatrix, found := mountedBoneMatrix(parentInfo, mount.AttachNode)
				if !found {
					ctx.Warnf("Skipping mounted model %v: attachment bone %v has no transform", ctx.LookupHash(mount.Path), ctx.LookupThinHash(mount.AttachNode))
					continue
				}
				childRootTransform = stingray.ToGLTFMatrix.Mul4(rawMatrix).Mul4(stingray.ToGLTFMatrix.Inv())
				attachmentParent = parentNode
			} else {
				childRootTransform = stingray.ToGLTFMatrix.Inv()
			}

			childRoute := fmt.Sprintf("%s/%016x/%d/%016x", route, entityPath.Value, mountIndex, mount.Path.Value)
			if ctx.HasVisibleModelSelection() {
				instance, visible := ctx.VisibleModelInstanceForRoute(childRoute, childID)
				if !visible || !instance.Visible {
					continue
				}
			}
			childCtx := ctx.WithFileID(childID).WithVisibleModelRoute(childRoute).WithSkeletonNamespace(state.skeletonNamespace(childRoute))
			sceneRootStart := len(doc.Scenes[0].Nodes)
			state.ancestry[childUnit.UnitPath] = true
			state.count++
			err := convertMountedOpts(childCtx, imgOpts, doc, state, []stingray.Hash{mount.Path}, depth+1, childRoute)
			delete(state.ancestry, childUnit.UnitPath)
			if err != nil {
				ctx.Warnf("Could not export mounted model %v: %v", ctx.LookupHash(childUnit.UnitPath), err)
				doc.Scenes[0].Nodes = doc.Scenes[0].Nodes[:sceneRootStart]
				continue
			}
			newRoots := slices.Clone(doc.Scenes[0].Nodes[sceneRootStart:])
			doc.Scenes[0].Nodes = doc.Scenes[0].Nodes[:sceneRootStart]
			if len(newRoots) == 0 {
				ctx.Warnf("Mounted model %v exported no scene root", ctx.LookupHash(childUnit.UnitPath))
				continue
			}

			for _, root := range newRoots {
				if root < uint32(len(doc.Nodes)) && attachmentParent != nil {
					doc.Nodes[root].Matrix = childRootTransform
					doc.Nodes[*attachmentParent].Children = append(doc.Nodes[*attachmentParent].Children, root)
				}
			}
		}
	}
}

func findMountedBone(ctx *extractor.Context, doc *gltf.Document, parent *uint32, parentInfo *stingrayunit.Info, nameHash stingray.ThinHash) *uint32 {
	if parent == nil || *parent >= uint32(len(doc.Nodes)) || parentInfo == nil {
		return nil
	}
	boneName, ok := ctx.ThinHashes()[nameHash]
	if !ok {
		boneName = fmt.Sprintf("Bone_%08x", nameHash.Value)
	}
	skeletonID := ctx.SkeletonNamespace()
	if skeletonID == 0 && len(parentInfo.Bones) > 2 {
		skeletonID = parentInfo.Bones[2].NameHash.Value
	}
	return findBoneInSkeleton(doc, *parent, boneName, skeletonID)
}

func findBoneInSkeleton(doc *gltf.Document, nodeIndex uint32, boneName string, skeletonID uint32) *uint32 {
	if nodeIndex >= uint32(len(doc.Nodes)) {
		return nil
	}
	node := doc.Nodes[nodeIndex]
	if node.Name == boneName {
		if extras, ok := node.Extras.(map[string]any); ok {
			if nodeSkeletonID, ok := extras["skeletonId"].(uint32); ok && nodeSkeletonID == skeletonID {
				return gltf.Index(nodeIndex)
			}
		}
	}
	for _, childIndex := range node.Children {
		if found := findBoneInSkeleton(doc, childIndex, boneName, skeletonID); found != nil {
			return found
		}
	}
	return nil
}

func convertMountedOpts(
	ctx *extractor.Context,
	imgOpts *extr_material.ImageOptions,
	doc *gltf.Document,
	state *mountExportState,
	entityPaths []stingray.Hash,
	depth int,
	route string,
) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic while converting mounted unit %v: %v", ctx.FileID(), recovered)
		}
	}()
	return convertOpts(ctx, imgOpts, doc, state, entityPaths, depth, route)
}

func mountedBoneMatrix(info *stingrayunit.Info, attachNode stingray.ThinHash) (mgl32.Mat4, bool) {
	if info == nil {
		return mgl32.Mat4{}, false
	}
	for i, bone := range info.Bones {
		if bone.NameHash != attachNode || i >= len(info.JointTransformMatrices) {
			continue
		}
		matrix := info.JointTransformMatrices[i]
		return mgl32.Mat4FromRows(matrix[0], matrix[1], matrix[2], matrix[3]).Transpose(), true
	}
	return mgl32.Mat4{}, false
}
