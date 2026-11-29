import bpy

from .filediver_material_loader_interface import FilediverMaterialLoaderInterface


class CyTrimMaterialLoader(FilediverMaterialLoaderInterface):
    """Recreate the layered trim material used by the FileDiver preview."""

    @classmethod
    def key(cls):
        return "CyTrim"

    @classmethod
    def can_configure(cls, config):
        extras = config.get("extras", {})
        return extras.get("fd_cy_trim") is True and all(
            type(extras.get(slot)) is int
            for slot in ("albedo", "albedo_wear", "albedo_color", "mask", "mra", "normal")
        )

    def load_material(self, resource_path):
        pass

    def preprocess_config(self, data, gltf, materialTextures, config):
        return config

    def get_material(self, config, index):
        name = f"HD2 {self.key()} {config['name']}"
        suffix = 1
        while (material := bpy.data.materials.get(name)) is not None:
            if material.get("gltfId") == index:
                return material
            name = f"HD2 {self.key()} {config['name']}.{suffix:03d}"
            suffix += 1
        return None

    def add_material(self, config, textures):
        material = bpy.data.materials.new(f"HD2 {self.key()} {config['name']}")
        material.use_nodes = True
        tree = material.node_tree
        extras = config["extras"]

        def node(kind, label, x, y):
            result = tree.nodes.new(kind)
            result.label = label
            result.location = (x, y)
            return result

        def bind(value, socket):
            if isinstance(value, bpy.types.NodeSocket):
                tree.links.new(value, socket)
            else:
                socket.default_value = value

        def math(op, a, b, label, x, y, clamp=False):
            result = node("ShaderNodeMath", label, x, y)
            result.operation = op
            result.use_clamp = clamp
            bind(a, result.inputs[0])
            bind(b, result.inputs[1])
            return result.outputs[0]

        def mix(op, factor, a, b, label, x, y):
            result = node("ShaderNodeMixRGB", label, x, y)
            result.blend_type = op
            for value, socket in zip((factor, a, b), result.inputs):
                bind(value, socket)
            return result.outputs[0]

        def channels(color, label, x, y):
            result = node("ShaderNodeSeparateColor", label, x, y)
            bind(color, result.inputs[0])
            return result.outputs

        uv0 = node("ShaderNodeUVMap", "Base UVs", 0, 0)
        uv0.uv_map = "UVMap"
        uv1 = node("ShaderNodeUVMap", "Paint and wear UVs", 0, -220)
        uv1.uv_map = "UVMap.001"

        def sample(slot, uv, y, data=False):
            result = node("ShaderNodeTexImage", slot, 210, y)
            result.image = textures[slot]
            result.image.colorspace_settings.name = "Non-Color" if data else "sRGB"
            bind(uv.outputs[0], result.inputs["Vector"])
            return result.outputs["Color"]

        base = sample("albedo", uv0, 420)
        paint = sample("albedo_color", uv1, 100)
        wear = sample("albedo_wear", uv1, -220)
        mask = channels(sample("mask", uv1, -540, data=True), "Trim mask", 510, -540)
        mra = channels(sample("mra", uv0, -870, data=True), "Metallic and roughness", 510, -870)
        normal = sample("normal", uv0, -1190, data=True)

        paint_red = channels(paint, "Paint coverage", 510, 170)[0]
        coverage = math("MULTIPLY", paint_red, 10.0, "Paint weight", 710, 170, clamp=True)
        layered = mix("MIX", coverage, wear, paint, "Blend paint and wear", 910, 230)
        surface = mix("OVERLAY", 1.0, base, layered, "Overlay on base color", 1110, 320)

        intensity = extras.get("emissive_intensity", [0.0])[0]
        multiplier = extras.get("emissive_multiplier", [0.0])[0]
        tint = extras.get("emissive_color", [0.0, 0.0, 0.0])[:3]
        masked_tint = tuple(0.4 + (c - 0.4) * intensity for c in tint) + (1.0,)
        tinted = mix("MIX", mask[0], surface, masked_tint, "Trim tint", 1310, 320)
        emissive = tuple(c * intensity * multiplier for c in tint) + (1.0,)
        color = mix("ADD", mask[0], tinted, emissive, "Trim color", 1510, 320)

        wear_green = channels(wear, "Wear response", 510, -210)[1]
        wear_power = math("POWER", wear_green, 0.4, "Wear curve", 710, -210)
        wear_roughness = math("MULTIPLY", wear_power, 2.0, "Wear roughness", 910, -210, clamp=True)
        rough_mask = math("MULTIPLY_ADD", mask[1], -0.3, "Mask roughness", 710, -550)
        rough_mask.node.inputs[2].default_value = 1.0
        roughness_delta = math("SUBTRACT", mra[1], 1.0, "Material roughness delta", 710, -850)
        material_roughness = math("MULTIPLY_ADD", mask[2], roughness_delta, "Blend material roughness", 910, -850)
        material_roughness.node.inputs[2].default_value = 1.0
        masked_roughness = math("MULTIPLY", material_roughness, rough_mask, "Masked roughness", 1110, -550)
        roughness = math("MULTIPLY", masked_roughness, wear_roughness, "Surface roughness", 1310, -550, clamp=True)
        roughness = math("MULTIPLY_ADD", roughness, 0.955, "Roughness range", 1510, -550)
        roughness.node.inputs[2].default_value = 0.045

        normal_map = node("ShaderNodeNormalMap", "Base normal", 1510, -900)
        normal_map.uv_map = uv0.uv_map
        bind(normal, normal_map.inputs["Color"])
        bsdf = tree.nodes["Principled BSDF"]
        bsdf.location = (1730, 320)
        tree.nodes["Material Output"].location = (2050, 320)
        bind(color, bsdf.inputs["Base Color"])
        bind(mra[0], bsdf.inputs["Metallic"])
        bind(roughness, bsdf.inputs["Roughness"])
        bind(normal_map.outputs["Normal"], bsdf.inputs["Normal"])
        return material
