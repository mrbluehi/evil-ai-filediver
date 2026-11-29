package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/speedtree"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

type textureUsage uint8

const (
	textureUsedByModel textureUsage = 1 << iota
	textureIsNormal
	textureHasKnownSlot
	textureUsedByParticles
)

// Each gallery source keeps its own index because the same texture may be
// referenced by different materials in different builds.
type textureUsageScan struct {
	dir     *stingray.DataDir
	cancel  context.CancelFunc
	pending <-chan map[stingray.Hash]textureUsage
	usage   map[stingray.Hash]textureUsage
}

func (scan *textureUsageScan) reset() {
	if scan.cancel != nil {
		scan.cancel()
	}
	*scan = textureUsageScan{}
}

func (scan *textureUsageScan) get(ctx context.Context, dir *stingray.DataDir, data *GameData) (map[stingray.Hash]textureUsage, bool) {
	if scan.dir != dir {
		scan.reset()
	}
	if dir == nil {
		return nil, false
	}
	if scan.dir == nil {
		ctx, cancel := context.WithCancel(ctx)
		result := make(chan map[stingray.Hash]textureUsage, 1)
		scan.dir, scan.cancel, scan.pending = dir, cancel, result
		go func() {
			defer cancel()
			result <- indexTextureUsage(ctx, dir, data)
		}()
	}
	if scan.pending != nil {
		select {
		case scan.usage = <-scan.pending:
			scan.pending, scan.cancel = nil, nil
		default:
		}
	}
	return scan.usage, scan.pending != nil
}

func indexTextureUsage(ctx context.Context, dir *stingray.DataDir, data *GameData) map[stingray.Hash]textureUsage {
	uses := make(map[stingray.Hash]textureUsage)
	textureType := stingray.Sum("texture")
	materialType := stingray.Sum("material")
	modelMaterials := make(map[stingray.Hash]bool)
	particleMaterials := make(map[stingray.Hash]bool)
	particleType := stingray.Sum("particles")
	var metadata map[stingray.FileID]app.FileMetadata
	if dir == data.DataDir {
		metadata = data.Metadata
	}

	addBinding := func(slot stingray.ThinHash, texture stingray.Hash, usage textureUsage) {
		if _, exists := dir.Files[stingray.NewFileID(texture, textureType)]; !exists {
			return
		}
		flags := uses[texture] | usage
		if name := data.LookupThinHash(slot); name != slot.String() {
			flags |= textureHasKnownSlot
			if name == "base_data" || isNormalTextureName(name) {
				flags |= textureIsNormal
			}
		}
		uses[texture] = flags
	}

	for id := range dir.Files {
		if ctx.Err() != nil {
			return nil
		}
		switch id.Type {
		case stingray.Sum("unit"):
			if dir.IsHelldivers1 {
				indexHD1ModelTextures(dir, id, textureType, func(slot stingray.ThinHash, texture stingray.Hash) {
					addBinding(slot, texture, textureUsedByModel)
				})
				continue
			}
			if meta, ok := metadata[id]; ok {
				for _, name := range meta.MeshMaterials {
					modelMaterials[name] = true
				}
				for _, texture := range meta.TextureNames {
					addBinding(stingray.ThinHash{}, texture, textureUsedByModel)
				}
				continue
			}
			main, err := dir.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			info, err := unit.LoadInfo(bytes.NewReader(main))
			if err != nil {
				continue
			}
			for _, name := range info.Materials {
				modelMaterials[name] = true
			}
			for _, terrain := range info.TerrainInfos {
				for _, texture := range terrain.Textures {
					addBinding(stingray.ThinHash{}, texture.Path, textureUsedByModel)
				}
			}
		case stingray.Sum("speedtree"):
			main, err := dir.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			// The Stingray material list may be valid even if the optional
			// SpeedTree SDK section could not be decoded.
			tree, _ := speedtree.LoadSpeedTree(bytes.NewReader(main))
			if tree != nil {
				for _, definition := range tree.StingrayMaterials {
					modelMaterials[definition.Path] = true
				}
			}
		case particleType:
			main, err := dir.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			// Effect records store resource hashes on four-byte boundaries.
			// Resolve complete hashes against the current build's index so
			// this also works on emitter layouts the preview cannot decode.
			for offset := 0; offset+8 <= len(main); offset += 4 {
				name := stingray.Hash{Value: binary.LittleEndian.Uint64(main[offset:])}
				if _, exists := dir.Files[stingray.NewFileID(name, materialType)]; exists {
					particleMaterials[name] = true
				}
				if _, exists := dir.Files[stingray.NewFileID(name, textureType)]; exists {
					uses[name] |= textureUsedByParticles
				}
			}
		}
	}

	materialUsage := func(id stingray.FileID, shader stingray.Hash) (usage textureUsage) {
		if modelMaterials[id.Name] {
			usage |= textureUsedByModel
		}
		if particleMaterials[id.Name] || isParticleShader(data.LookupHash(shader)) {
			usage |= textureUsedByParticles
		}
		return usage
	}
	if !dir.IsHelldivers1 {
		for id := range dir.Files {
			if ctx.Err() != nil {
				return nil
			}
			if id.Type != materialType {
				continue
			}
			if meta, ok := metadata[id]; ok {
				usage := materialUsage(id, meta.BaseMaterial)
				for i, slot := range meta.TextureSlots {
					addBinding(slot, meta.TextureNames[i], usage)
				}
				continue
			}
			main, err := dir.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			mat, err := material.LoadMain(bytes.NewReader(main))
			if err == nil {
				usage := materialUsage(id, mat.BaseMaterial)
				for slot, texture := range mat.Textures {
					addBinding(slot, texture, usage)
				}
			}
		}
	}

	for id := range dir.Files {
		if ctx.Err() != nil {
			return nil
		}
		if id.Type != textureType {
			continue
		}
		name := data.LookupHash(id.Name)
		if isNamedParticleTexture(name) {
			uses[id.Name] |= textureUsedByParticles
		}
		if uses[id.Name]&textureIsNormal != 0 {
			continue
		}
		if isNormalTextureName(name) {
			uses[id.Name] |= textureIsNormal
		} else if name == id.Name.String() && uses[id.Name]&textureHasKnownSlot == 0 {
			// BC5 is commonly used for XY normals. Use it only when neither
			// the texture name nor its material slots describe its role.
			format := metadata[id].Format
			if format == "" && (metadata == nil || dir.IsHelldivers1) {
				if info, err := app.ReadTextureInfo(dir, id); err == nil {
					if info.DXT10Header != nil {
						format = info.DXT10Header.DXGIFormat.String()
					} else if info.Header.PixelFormat.FourCC == [4]byte{'A', 'T', 'I', '2'} {
						format = "BC5"
					}
				}
			}
			if strings.HasPrefix(format, "BC5") {
				uses[id.Name] |= textureIsNormal
			}
		}
	}
	return uses
}

func indexHD1ModelTextures(dir *stingray.DataDir, id stingray.FileID, textureType stingray.Hash, addBinding func(stingray.ThinHash, stingray.Hash)) {
	main, err := dir.Read(id, stingray.DataMain)
	if err != nil {
		return
	}
	info, _, err := unit.LoadHelldivers1(main)
	if err != nil {
		return
	}
	textureExists := func(name stingray.Hash) bool {
		_, exists := dir.Files[stingray.NewFileID(name, textureType)]
		return exists
	}
	aliases := make([]stingray.ThinHash, 0, len(info.MaterialNames))
	for name := range info.MaterialNames {
		aliases = append(aliases, name)
	}
	for name := range info.Materials {
		_, raw, err := dir.ResolveHelldivers1Material(id, name)
		if err != nil {
			continue
		}
		mat, err := material.LoadHelldivers1Main(raw, name, aliases, textureExists)
		if err == nil && mat != nil {
			for slot, texture := range mat.Textures {
				addBinding(slot, texture)
			}
		}
	}
}

func isParticleShader(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "particle") &&
		(strings.Contains(name, "/base_shaders/") || strings.HasPrefix(name, "core/stingray_renderer/shaders/particle_"))
}

func isNamedParticleTexture(name string) bool {
	name = strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	if !strings.HasPrefix(name, "content/effects/textures/") {
		return false
	}
	return strings.Contains(name, "/particle") || strings.Contains(name, "_particle") ||
		strings.Contains(name, "flipbook") || strings.Contains(name, "/cloud_master_atlas_")
}

func isNormalTextureName(name string) bool {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	for part := range strings.FieldsFuncSeq(strings.ToLower(name), func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || r == ' '
	}) {
		switch part {
		case "normal", "normals", "normalmap", "normalmaps", "nrm", "bump", "bumpmap",
			"nac", "nad", "nan", "nar", "nms":
			return true
		}
	}
	return false
}
