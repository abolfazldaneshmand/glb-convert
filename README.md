# glb-convert

**One-binary 3D model converter.** Convert from **GLB/glTF**, **OBJ**, **STL**, **FBX**, and **USD** into **GLB**, **OBJ**, **STL**, or **FBX** — with node transforms applied, normals and UVs preserved, separate objects, and zero dependencies.

```
glb-convert model.glb -o model.stl
```

## Features

- Reads `.glb`, `.gltf` (external buffers & data URIs), `.obj`, `.stl` (binary + ASCII), `.fbx` (binary + ASCII), `.usda`
- Writes `.glb`, `.obj`, `.stl` (binary or ASCII), `.fbx` (binary)
- Applies full node hierarchy transforms (matrix or TRS, including rotation/scale)
- Preserves normals and UVs through GLB/OBJ round trips
- Guided interactive mode plus a scriptable CLI
- Pure Go, no external libraries
- Handles big models fast (tested on 2M+ vertex scenes)

## Install

Grab a prebuilt binary from the [Releases](https://github.com/abolfazldaneshmand/glb-convert/releases) page, or build:

```bash
go build -o glb-convert .
```

## Interactive mode

Run with no arguments for the guided UI — banner, file prompt (drag & drop works), detected format and stats, numbered format picker, output path, optional scale, then a conversion summary and an option to convert another:

```bash
./glb-convert
#   File> ./model.glb
#   Format [1-4] (default 1)> 2
#   Output> ./model.obj
#   Scale [1]> 1
```

## Usage

```bash
glb-convert model.glb -o model.obj        # GLB -> OBJ
glb-convert model.obj -o model.glb        # OBJ -> GLB
glb-convert model.glb -o model.stl        # GLB -> binary STL
glb-convert model.stl -o model.glb        # STL -> GLB
glb-convert model.fbx -o model.glb        # FBX (binary or ASCII) -> GLB
glb-convert model.usda -o model.glb       # USDA -> GLB
glb-convert model.glb -f stl-ascii        # ASCII STL
glb-convert model.glb -o model.fbx        # GLB -> FBX (binary)
glb-convert model.glb -info               # stats only
glb-convert model.glb -scale 0.01 -o small.glb
```

| Flag | Description |
|---|---|
| `-o <file>` | Output path (default: same name with target extension) |
| `-f <fmt>` | Output format: `glb`, `obj`, `stl`, `stl-ascii` |
| `-scale <n>` | Uniform scale factor |
| `-flat` | Recompute flat normals |
| `-info` | Print mesh stats and exit |
| `-q` | Quiet mode |

## Notes

- Materials and textures are not carried across conversions; geometry, UVs, and normals are.
- FBX input supports binary and ASCII files, applies Lcl Translation/Rotation/Scaling and `UnitScaleFactor`.
- USD input is ASCII `.usda` only; binary `.usdc`/`.usdz` are not supported yet.
- STL has no concept of indexed vertices, so vertex count grows to 3× triangles after STL round trips.

## License

MIT
