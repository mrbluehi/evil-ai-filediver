#version 430 core

#include "lighting.frag"
#include "grading.frag"

out vec4 fragColor;

in vec3 fragPosition;
in vec3 fragInstPosition;
in vec3 fragTangentLightPosition;
in vec3 fragTangentViewPosition;
in vec3 fragTangentFragmentPosition;
in mat3 dbg_fragTBN;
in mat3 dbg_fragITBN;

uniform sampler2D albedo_blend_tex;
uniform sampler2D displacement_tex;
uniform sampler2D nar_tex;
uniform float gradingGroupId;
uniform float normalIntensity;
uniform bool hasDisplacement;

const float terrainTextureWorldSize = 18.0;

void main() {
    // Projector textures repeat in world units, keeping the ground detail at a
    // consistent scale across small and large terrain patches.
    vec2 uv = fragInstPosition.xz / terrainTextureWorldSize;
    float height = 0.5;
    if (hasDisplacement) {
        height = texture(displacement_tex, uv).r;

        // A small parallax offset gives the height map visible relief at
        // grazing angles without changing the generated terrain geometry.
        vec3 tangentView = normalize(fragTangentViewPosition - fragTangentFragmentPosition);
        vec2 parallax = -tangentView.xy / max(abs(tangentView.z), 0.3) * (height - 0.5) * 0.012;
        uv += clamp(parallax, vec2(-0.012), vec2(0.012));
    }

    vec3 albedo = texture(albedo_blend_tex, uv).rgb;
    if (gradingGroupId > 0.0) {
        albedo = gradeColor(albedo, gradingMatrix(gradingPixel(gradingGroupId)));
    }
    albedo = clamp(albedo, 0.0, 1.0);

    vec4 nar = texture(nar_tex, uv);
    vec3 baseNormal = normalize(dbg_fragTBN[2]);
    vec3 tangent = normalize(dbg_fragTBN[0]);
    vec3 bitangent = normalize(dbg_fragTBN[1]);

    // Helldivers' packed NAR maps store normal XY in RG, ambient occlusion in
    // B, and roughness in A. Keep the same green-channel convention as the
    // game's vista/rock shaders.
    vec2 normalXY = (nar.rg * 2.0 - 1.0) * vec2(-1.0, 1.0);
    float normalZ = inversesqrt(max(
        max(dot(normalXY, normalXY) / 16384.0, 1.0 - dot(normalXY, normalXY)),
        1e-5
    ));
    normalXY *= -normalZ;
    vec3 worldNormal = normalize(baseNormal + normalIntensity * (normalXY.x * tangent + normalXY.y * bitangent));

    float selfShadow = 1.0;
    if (hasDisplacement) {
        // Derive a shallow bump normal from the height map and add a restrained
        // local self-shadow. The viewer has no scene shadow map, so this keeps
        // fine ground relief legible without darkening the whole patch.
        vec2 uvDx = dFdx(uv);
        vec2 uvDy = dFdy(uv);
        float hDx = dFdx(height);
        float hDy = dFdy(height);
        float determinant = uvDx.x * uvDy.y - uvDx.y * uvDy.x;
        if (abs(determinant) > 1e-7) {
            vec2 heightGradient = vec2(
                (hDx * uvDy.y - hDy * uvDx.y) / determinant,
                (hDy * uvDx.x - hDx * uvDy.x) / determinant
            );
            vec3 bump = (tangent * heightGradient.x + bitangent * heightGradient.y) * (0.45 / terrainTextureWorldSize);
            worldNormal = normalize(worldNormal - bump);
        }

        vec3 tangentLight = normalize(fragTangentLightPosition - fragTangentFragmentPosition);
        for (int step = 1; step <= 5; ++step) {
            float distanceAlongRay = float(step);
            vec2 sampleUV = uv + tangentLight.xy * (distanceAlongRay * 0.003);
            float sampleHeight = texture(displacement_tex, sampleUV).r;
            if (sampleHeight > height + distanceAlongRay * 0.045) {
                selfShadow = 0.84;
                break;
            }
        }
    }

    vec3 tangentNormal = normalize(dbg_fragITBN * worldNormal);
    float ao = mix(1.0, nar.b, 0.8) * selfShadow;
    // Terrain is a broad, dusty surface. A minimum roughness prevents low or
    // uninitialized packed-alpha values from making the whole ground patch
    // look polished in Filediver's preview lighting.
    float roughness = max(nar.a, 0.88);
    fragColor = calculateLighting(vec4(sqrt(max(albedo, vec3(0.0))), 1.0), roughness, 0.0, 0.0, ao, tangentNormal, 1.0, 1.0);
}
