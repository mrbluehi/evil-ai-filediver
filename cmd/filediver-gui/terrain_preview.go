package main

import (
	"bytes"
	"slices"
	"strings"

	datalib "github.com/xypwn/filediver/datalibrary"
	"github.com/xypwn/filediver/datalibrary/enum"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// ResolveTerrainPreviewMaterial finds a real terrain projector material for the
// selected planet and region. TerrainInfo's mesh has only a synthetic
// "terrain" material slot; the game supplies its surface layers through the
// planet's lookup units and the selected zone's material generators.
func (gd *GameData) ResolveTerrainPreviewMaterial(planetName, regionName, subRegionName string, city bool) (stingray.FileID, bool) {
	if gd == nil || gd.DataDir == nil {
		return stingray.FileID{}, false
	}

	planet := gd.GetPlanet(planetName, city)
	assetPlanetName := planetName
	if planet == nil {
		assetPlanetName = "super earth"
		planet = gd.GetPlanet(assetPlanetName, city)
	}
	assetOverrides := gd.GetAssetOverrides(assetPlanetName, city)
	if planet == nil {
		return gd.findAnyTerrainProjector(assetOverrides)
	}

	regionType, ok := enum.LevelGenerationRegionVariantFriendlyMapLower[strings.ToLower(strings.TrimSpace(regionName))]
	if !ok || regionType == enum.LevelGenerationRegionVariant_none {
		for _, regionID := range []stingray.ThinHash{planet.RegionHighland.Id, planet.RegionLowland.Id} {
			region, exists := gd.PlanetRegionsMap[regionID]
			if !exists {
				continue
			}
			for _, variant := range region.Variants {
				if variant.Weight > 0 && variant.Type != enum.LevelGenerationRegionVariant_none {
					regionType = variant.Type
					ok = true
					break
				}
			}
			if ok {
				break
			}
		}
	}
	if !ok {
		if id, found := gd.findPlanetTerrainProjector(planet.MaterialLookupUnit1, planet.MaterialLookupUnit2, planet.MaterialLookupUnit3, nil, assetOverrides); found {
			return id, true
		}
		return gd.findAnyTerrainProjector(assetOverrides)
	}

	regionSettings, err := datalib.LoadRegionSettings(gd.LookupHash, gd.LookupThinHash, gd.LookupString)
	if err != nil {
		return gd.findAnyTerrainProjector(assetOverrides)
	}
	regionIndex := int(regionType) - 1
	if regionIndex < 0 || regionIndex >= len(regionSettings) {
		return gd.findAnyTerrainProjector(assetOverrides)
	}

	subRegions := regionSettings[regionIndex].SubregionSettings
	var subRegionType *enum.SubRegionType
	if selected, found := enum.SubRegionFriendlyMapLower[strings.ToLower(strings.TrimSpace(subRegionName))]; found && selected != enum.SubRegionType_None {
		subRegionType = &selected
	}
	subRegionIndex := slices.IndexFunc(subRegions, func(candidate datalib.SubRegionSettings) bool {
		return subRegionType != nil && candidate.Type == *subRegionType && candidate.Weight > 0
	})
	if subRegionIndex < 0 {
		// The game randomly selects among allowed subregions. Use the highest
		// weight deterministically for a stable preview and thumbnail.
		for i, candidate := range subRegions {
			if candidate.Weight <= 0 {
				continue
			}
			if subRegionIndex < 0 || candidate.Weight > subRegions[subRegionIndex].Weight {
				subRegionIndex = i
			}
		}
	}
	if subRegionIndex < 0 {
		return gd.findAnyTerrainProjector(assetOverrides)
	}

	zones, err := datalib.LoadZoneSettings(gd.LookupHash, gd.LookupThinHash, gd.LookupString)
	if err != nil {
		return gd.findAnyTerrainProjector(assetOverrides)
	}
	zoneIndex := int(subRegions[subRegionIndex].Zone) - 1
	if zoneIndex < 0 || zoneIndex >= len(zones) {
		return gd.findAnyTerrainProjector(assetOverrides)
	}
	if materialID, found := gd.findPlanetTerrainProjector(planet.MaterialLookupUnit1, planet.MaterialLookupUnit2, planet.MaterialLookupUnit3, zones[zoneIndex].MaterialGenerators, assetOverrides); found {
		return materialID, true
	}
	// Some older zone tables contain material indices without a matching valid
	// albedo projector. Use the first real layer available for the selected
	// planet rather than dropping back to the procedural placeholder.
	if id, found := gd.findPlanetTerrainProjector(planet.MaterialLookupUnit1, planet.MaterialLookupUnit2, planet.MaterialLookupUnit3, nil, assetOverrides); found {
		return id, true
	}
	return gd.findAnyTerrainProjector(assetOverrides)
}

// findAnyTerrainProjector is a last-resort bridge for older builds whose
// planet tables or lookup units are missing. It scans material resources once
// and only accepts real terrain projector materials with both color and NAR
// textures, so ground does not remain the untextured synthetic placeholder.
func (gd *GameData) findAnyTerrainProjector(assetOverrides map[stingray.FileID]stingray.FileID) (stingray.FileID, bool) {
	if gd == nil || gd.DataDir == nil {
		return stingray.FileID{}, false
	}
	gd.terrainProjectorScanOnce.Do(func() {
		ids := make([]stingray.FileID, 0)
		for id, records := range gd.DataDir.Files {
			if id.Type != stingray.Sum("material") {
				continue
			}
			for _, record := range records {
				if record.Files[stingray.DataMain].Exists() {
					ids = append(ids, id)
					break
				}
			}
		}
		slices.SortFunc(ids, stingray.FileID.Cmp)

		for _, id := range ids {
			materialData, err := gd.DataDir.Read(id, stingray.DataMain)
			if err != nil {
				continue
			}
			projector, err := material.LoadMain(bytes.NewReader(materialData))
			if err != nil || !isTerrainProjectorMaterial(projector) {
				continue
			}
			albedo := projector.Textures[stingray.Sum("albedo_blend_tex").Thin()]
			textureID := stingray.NewFileID(albedo, stingray.Sum("texture"))
			if len(gd.DataDir.Files[textureID]) == 0 {
				if override, ok := assetOverrides[textureID]; !ok || len(gd.DataDir.Files[override]) == 0 {
					continue
				}
			}
			gd.terrainProjectorFallback = id
			gd.terrainProjectorFound = true
			return
		}
	})
	return gd.terrainProjectorFallback, gd.terrainProjectorFound
}

func isTerrainProjectorMaterial(projector *material.Material) bool {
	if projector == nil {
		return false
	}
	_, hasAlbedo := projector.Textures[stingray.Sum("albedo_blend_tex").Thin()]
	_, hasNAR := projector.Textures[stingray.Sum("nar_tex").Thin()]
	return hasAlbedo && hasNAR
}

func (gd *GameData) findPlanetTerrainProjector(unit1, unit2, unit3 stingray.Hash, generators []datalib.ShaderProperties, assetOverrides map[stingray.FileID]stingray.FileID) (stingray.FileID, bool) {
	if gd == nil || gd.DataDir == nil {
		return stingray.FileID{}, false
	}
	lookups := [3]stingray.Hash{unit1, unit2, unit3}
	read := func(id stingray.FileID) ([]byte, bool) {
		if override, ok := assetOverrides[id]; ok {
			id = override
		}
		data, err := gd.DataDir.Read(id, stingray.DataMain)
		return data, err == nil
	}

	targetIndices := make([]int, 0, len(generators))
	if len(generators) == 0 {
		// A planet without decoded zone data still gets its first valid surface
		// layer instead of the old procedurally colored placeholder.
		targetIndices = append(targetIndices, -1)
	} else {
		for _, generator := range generators {
			setting, ok := generator.Map()[stingray.Sum("material").Thin()]
			if ok {
				targetIndices = append(targetIndices, int(setting.Value))
			}
		}
	}
	if len(targetIndices) == 0 {
		return stingray.FileID{}, false
	}

	for _, targetIndex := range targetIndices {
		for _, lookupUnit := range lookups {
			if lookupUnit.Value == 0 {
				continue
			}
			lookupID := stingray.NewFileID(lookupUnit, stingray.Sum("unit"))
			lookupData, ok := read(lookupID)
			if !ok {
				continue
			}
			lookupInfo, err := unit.LoadInfo(bytes.NewReader(lookupData))
			if err != nil {
				continue
			}
			materialHashes := make([]stingray.Hash, 0, len(lookupInfo.Materials))
			for _, hash := range lookupInfo.Materials {
				materialHashes = append(materialHashes, hash)
			}
			slices.SortFunc(materialHashes, stingray.Hash.Cmp)
			for _, materialHash := range materialHashes {
				materialID := stingray.NewFileID(materialHash, stingray.Sum("material"))
				materialData, exists := read(materialID)
				if !exists {
					continue
				}
				projector, err := material.LoadMain(bytes.NewReader(materialData))
				if err != nil {
					continue
				}
				if targetIndex >= 0 {
					indexSetting, found := projector.Settings[stingray.Sum("material_index").Thin()]
					if !found || len(indexSetting) == 0 || int(indexSetting[0]) != targetIndex {
						continue
					}
				}
				if !gd.materialHasTerrainAlbedo(projector, assetOverrides) {
					continue
				}
				return materialID, true
			}
		}
	}
	return stingray.FileID{}, false
}

func (gd *GameData) materialHasTerrainAlbedo(projector *material.Material, assetOverrides map[stingray.FileID]stingray.FileID) bool {
	for slot, textureHash := range projector.Textures {
		name := strings.ToLower(gd.LookupThinHash(slot))
		if !strings.Contains(name, "albedo") && !strings.Contains(name, "diffuse") && !strings.Contains(name, "base_color") && !strings.Contains(name, "basecolor") {
			continue
		}
		if strings.Contains(name, "normal") || strings.Contains(name, "mask") || strings.Contains(name, "rough") || strings.Contains(name, "metal") || textureHash.Value == 0 {
			continue
		}
		textureID := stingray.NewFileID(textureHash, stingray.Sum("texture"))
		if len(gd.DataDir.Files[textureID]) != 0 {
			return true
		}
		if overrideID, ok := assetOverrides[textureID]; ok && len(gd.DataDir.Files[overrideID]) != 0 {
			return true
		}
	}
	return false
}
