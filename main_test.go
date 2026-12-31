package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func within(t *testing.T, got, want float32, tol float32) {
	t.Helper()
	if float32(math.Abs(float64(got-want))) > tol {
		t.Fatalf("got %v, want %v (tol %v)", got, want, tol)
	}
}

func TestOBJToGLBRoundTrip(t *testing.T) {
	dir := t.TempDir()
	scene, err := importOBJ("testdata/cube.obj")
	if err != nil {
		t.Fatal(err)
	}
	if len(scene.Meshes) != 1 {
		t.Fatalf("meshes = %d, want 1", len(scene.Meshes))
	}
	m := scene.Meshes[0]
	if len(m.Pos) != 24 || len(m.Indices) != 36 {
		t.Fatalf("cube verts=%d tris=%d", len(m.Pos), m.TriangleCount())
	}
	if len(m.Norm) != 24 || len(m.UV) != 24 {
		t.Fatalf("normals=%d uvs=%d", len(m.Norm), len(m.UV))
	}
	glb := filepath.Join(dir, "cube.glb")
	if err := writeGLB(glb, scene); err != nil {
		t.Fatal(err)
	}
	back, err := importGLTF(glb)
	if err != nil {
		t.Fatal(err)
	}
	v, tr := back.Stats()
	if v != 24 || tr != 12 {
		t.Fatalf("round-trip verts=%d tris=%d", v, tr)
	}
	min, max, ok := back.Bounds()
	if !ok {
		t.Fatal("no bounds")
	}
	within(t, min[0], -1, 1e-6)
	within(t, max[2], 1, 1e-6)
	obj := filepath.Join(dir, "cube_back.obj")
	if err := writeOBJ(obj, back); err != nil {
		t.Fatal(err)
	}
	back2, err := importOBJ(obj)
	if err != nil {
		t.Fatal(err)
	}
	if v, tr := back2.Stats(); v != 24 || tr != 12 {
		t.Fatalf("obj round-trip verts=%d tris=%d", v, tr)
	}
}

func TestSTLImportExport(t *testing.T) {
	dir := t.TempDir()
	scene, err := importSTL("testdata/pyramid.stl")
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := scene.Stats(); tr != 6 {
		t.Fatalf("pyramid triangles = %d, want 6", tr)
	}
	min, max, _ := scene.Bounds()
	within(t, min[0], -1, 1e-6)
	within(t, max[2], 2, 1e-6)

	bin := filepath.Join(dir, "p.stl")
	if err := writeSTL(bin, scene, false); err != nil {
		t.Fatal(err)
	}
	b1, err := importSTL(bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := b1.Stats(); tr != 6 {
		t.Fatalf("binary STL triangles = %d", tr)
	}

	asc := filepath.Join(dir, "p_ascii.stl")
	if err := writeSTL(asc, scene, true); err != nil {
		t.Fatal(err)
	}
	a1, err := importSTL(asc)
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := a1.Stats(); tr != 6 {
		t.Fatalf("ascii STL triangles = %d", tr)
	}
}

func TestNodeTransformAndExternalBuffer(t *testing.T) {
	// One triangle with a node that translates by (10, 20, 30), rotates 90
	// degrees about Z and scales by 2.
	pos := []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}
	idx := []uint16{0, 1, 2}
	buf := make([]byte, 0, 64)
	for _, f := range pos {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(f))
	}
	for _, i := range idx {
		buf = binary.LittleEndian.AppendUint16(buf, i)
	}
	dir := t.TempDir()
	binPath := filepath.Join(dir, "tri.bin")
	if err := os.WriteFile(binPath, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	half := float32(math.Sqrt2 / 2)
	doc := map[string]any{
		"asset": map[string]any{"version": "2.0"},
		"scene": 0,
		"scenes": []any{
			map[string]any{"nodes": []int{0}},
		},
		"nodes": []any{
			map[string]any{
				"mesh":        0,
				"translation": []float64{10, 20, 30},
				"rotation":    []float64{0, 0, float64(half), float64(half)},
				"scale":       []float64{2, 2, 2},
			},
		},
		"meshes": []any{
			map[string]any{
				"name": "Tri",
				"primitives": []any{
					map[string]any{"attributes": map[string]int{"POSITION": 0}, "indices": 1},
				},
			},
		},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
			map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"},
		},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 36},
			map[string]any{"buffer": 0, "byteOffset": 36, "byteLength": 6},
		},
		"buffers": []any{
			map[string]any{"uri": "tri.bin", "byteLength": len(buf)},
		},
	}
	js, _ := json.Marshal(doc)
	gltfPath := filepath.Join(dir, "tri.gltf")
	if err := os.WriteFile(gltfPath, js, 0o644); err != nil {
		t.Fatal(err)
	}
	scene, err := importGLTF(gltfPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(scene.Meshes) != 1 || len(scene.Meshes[0].Pos) != 3 {
		t.Fatalf("unexpected mesh: %+v", scene.Meshes)
	}
	p := scene.Meshes[0].Pos
	// (1,0,0) scaled by 2 -> (2,0,0), rotated 90° Z -> (0,2,0), translated -> (10,22,30)
	within(t, p[1][0], 10, 1e-4)
	within(t, p[1][1], 22, 1e-4)
	within(t, p[1][2], 30, 1e-4)
	// (0,1,0) -> (0,2,0) -> (-2,0,0) -> (8,20,30)
	within(t, p[2][0], 8, 1e-4)
	within(t, p[2][1], 20, 1e-4)
}

func TestEmbeddedDataURI(t *testing.T) {
	pos := []float32{1, 2, 3, 4, 5, 6, 7, 8, 9}
	buf := make([]byte, 0, 36)
	for _, f := range pos {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(f))
	}
	uri := "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(buf)
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0"},
		"scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":  []any{map[string]any{"mesh": 0}},
		"meshes": []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}}}}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
		},
		"bufferViews": []any{
			map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 36},
		},
		"buffers": []any{map[string]any{"uri": uri, "byteLength": 36}},
	}
	js, _ := json.Marshal(doc)
	p := filepath.Join(t.TempDir(), "data.gltf")
	if err := os.WriteFile(p, js, 0o644); err != nil {
		t.Fatal(err)
	}
	scene, err := importGLTF(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := scene.Stats(); tr != 1 {
		t.Fatalf("triangles = %d", tr)
	}
	within(t, scene.Meshes[0].Pos[2][2], 9, 1e-6)
}

func TestScaleAndFlatNormals(t *testing.T) {
	scene, err := importOBJ("testdata/cube.obj")
	if err != nil {
		t.Fatal(err)
	}
	scene.Scale(2.5)
	min, max, _ := scene.Bounds()
	within(t, min[1], -2.5, 1e-6)
	within(t, max[1], 2.5, 1e-6)
	scene.RecomputeFlatNormals()
	if len(scene.Meshes[0].Norm) != len(scene.Meshes[0].Pos) {
		t.Fatal("flat normals not populated")
	}
}

func TestErrors(t *testing.T) {
	if _, err := importOBJ("testdata/missing.obj"); err == nil {
		t.Fatal("expected error for missing file")
	}
	bad := filepath.Join(t.TempDir(), "bad.obj")
	if err := os.WriteFile(bad, []byte("v 1 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := importOBJ(bad); err == nil {
		t.Fatal("expected error for bad obj")
	}
	badGLB := filepath.Join(t.TempDir(), "bad.glb")
	if err := os.WriteFile(badGLB, []byte("not a glb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := importGLTF(badGLB); err == nil {
		t.Fatal("expected error for bad glb")
	}
}

func TestReorderArgs(t *testing.T) {
	got := reorderArgs([]string{"model.glb", "-o", "out.obj", "-scale", "2"})
	want := []string{"-o", "out.obj", "-scale", "2", "model.glb"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("reorderArgs = %v, want %v", got, want)
	}
}

func TestFBXASCIIImport(t *testing.T) {
	scene, err := importFBX("testdata/cube_ascii.fbx")
	if err != nil {
		t.Fatal(err)
	}
	if len(scene.Meshes) != 1 {
		t.Fatalf("meshes = %d", len(scene.Meshes))
	}
	m := scene.Meshes[0]
	if len(m.Pos) != 24 || m.TriangleCount() != 12 {
		t.Fatalf("verts=%d tris=%d", len(m.Pos), m.TriangleCount())
	}
	if len(m.Norm) != 24 {
		t.Fatalf("normals = %d", len(m.Norm))
	}
	min, max, _ := scene.Bounds()
	within(t, min[0], 0.08, 1e-6)
	within(t, max[0], 0.12, 1e-6)
	within(t, min[1], -0.02, 1e-6)
	within(t, max[1], 0.02, 1e-6)
}

func TestFBXBinaryImport(t *testing.T) {
	scene, err := importFBX("testdata/min_binary.fbx")
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := scene.Stats(); tr != 1 {
		t.Fatalf("triangles = %d", tr)
	}
	min, max, _ := scene.Bounds()
	within(t, min[0], 2, 1e-6)
	within(t, max[0], 3, 1e-6)
	within(t, max[1], 1, 1e-6)
	dir := t.TempDir()
	out := filepath.Join(dir, "min.glb")
	if err := writeGLB(out, scene); err != nil {
		t.Fatal(err)
	}
	back, err := importGLTF(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, tr := back.Stats(); tr != 1 {
		t.Fatalf("round-trip triangles = %d", tr)
	}
}

func TestUSDAImport(t *testing.T) {
	scene, err := importUSD("testdata/pyramid.usda")
	if err != nil {
		t.Fatal(err)
	}
	if len(scene.Meshes) != 2 {
		t.Fatalf("meshes = %d", len(scene.Meshes))
	}
	v, tr := scene.Stats()
	if v != 9 || tr != 6 {
		t.Fatalf("verts=%d tris=%d", v, tr)
	}
	min, max, _ := scene.Bounds()
	within(t, min[0], 0, 1e-5)
	within(t, min[1], 1, 1e-5)
	within(t, min[2], 3, 1e-5)
	within(t, max[0], 2, 1e-5)
	within(t, max[1], 3, 1e-5)
	within(t, max[2], 6, 1e-5)
	floor := scene.Meshes[0]
	if len(floor.UV) != 4 || len(floor.Norm) != 4 {
		t.Fatalf("floor uv=%d norm=%d", len(floor.UV), len(floor.Norm))
	}
}

func TestUSDBinaryRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.usdc")
	if err := os.WriteFile(p, []byte("PXR-USDC\x00\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := importUSD(p); err == nil {
		t.Fatal("expected binary USD to be rejected with a clear error")
	}
}
