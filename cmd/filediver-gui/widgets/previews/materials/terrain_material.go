package materials

import (
	"fmt"

	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/unit/material"
)

// Texture slots used by the generated planet ground projector material.
var terrainProjectorTextureNames = []string{
	"albedo_blend_tex",
	"displacement_tex",
	"nar_tex",
	"ibl_brdf_lut",
}

var terrainProjectorShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/terrain_projector.frag",
}

var terrainShaderSources = []string{
	"shaders/object.vert",
	"shaders/object.geom",
	"shaders/terrain.frag",
}

// TerrainMaterial shades generated level terrain with a neutral procedural
// surface. The per-level terrain resources currently available to Filediver
// are R16 control maps rather than RGB albedo textures.
type TerrainMaterial struct {
	*BaseMaterial
}

func NewTerrainMaterial(id stingray.FileID, name string, shown bool) *TerrainMaterial {
	return &TerrainMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *TerrainMaterial) Generate() error {
	return mat.generate(terrainShaderSources, 0, baseUniforms)
}

var _ Material = &TerrainMaterial{}

// TerrainProjectorMaterial renders synthesized terrain using the planet's
// selected projector textures. The NAR map carries tangent-space normals,
// ambient occlusion, and roughness; displacement_tex adds shallow bump detail.
type TerrainProjectorMaterial struct {
	*BaseMaterial
}

func NewTerrainProjectorMaterial(id stingray.FileID, name string, shown bool) *TerrainProjectorMaterial {
	return &TerrainProjectorMaterial{
		BaseMaterial: &BaseMaterial{
			id:       id.Name,
			override: id,
			name:     name,
			shown:    shown,
		},
	}
}

func (mat *TerrainProjectorMaterial) Generate() error {
	return mat.generate(
		terrainProjectorShaderSources,
		0,
		append(append(append([]string{}, baseUniforms...), terrainProjectorTextureNames...), "gradingGroupId", "normalIntensity", "hasDisplacement"),
	)
}

var _ Material = &TerrainProjectorMaterial{}

func isTerrainProjector(mat *material.Material) bool {
	if mat == nil {
		return false
	}
	_, hasAlbedo := mat.Textures[stingray.Sum("albedo_blend_tex").Thin()]
	_, hasNAR := mat.Textures[stingray.Sum("nar_tex").Thin()]
	return hasAlbedo && hasNAR
}

func (ml *MaterialManager) updateTerrainProjectorMaterial(preview *TerrainProjectorMaterial, mat *material.Material) {
	ml.addAssetGradingLut(preview.BaseMaterial)
	ml.setupMaterialCommon(terrainProjectorTextureNames, preview, mat)
	ml.handleGlobalBlocks(preview.BaseMaterial)

	gradingGroup := float32(0)
	if values, ok := mat.Settings[stingray.Sum("grading_group_id").Thin()]; ok && len(values) > 0 {
		gradingGroup = values[0]
	}
	if err := preview.SetUniform("gradingGroupId", 1, &gradingGroup); err != nil {
		fmt.Printf("[warning] terrain grading setting: %v\n", err)
	}

	normalIntensity := float32(1.35)
	if values, ok := mat.Settings[stingray.Sum("normal_intensity_ground").Thin()]; ok && len(values) > 0 {
		normalIntensity = values[0]
	}
	if err := preview.SetUniform("normalIntensity", 1, &normalIntensity); err != nil {
		fmt.Printf("[warning] terrain normal intensity setting: %v\n", err)
	}

	displacementHash, hasDisplacement := mat.Textures[stingray.Sum("displacement_tex").Thin()]
	displacementEnabled := int32(0)
	if hasDisplacement && displacementHash.Value != 0 {
		displacementEnabled = 1
	}
	if err := preview.SetUniform("hasDisplacement", 1, &displacementEnabled); err != nil {
		fmt.Printf("[warning] terrain displacement setting: %v\n", err)
	}
}
