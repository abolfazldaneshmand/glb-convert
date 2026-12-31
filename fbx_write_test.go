package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFBXPreservesObjectsAndFlipsV(t *testing.T) {
	scene := &Scene{Meshes: []*Mesh{
		{
			Name:    "hood",
			Pos:     [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
			Norm:    [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}},
			UV:      [][2]float32{{0, 0}, {1, 0}, {0, 1}},
			Indices: []uint32{0, 1, 2},
		},
		{
			Name:    "trunk",
			Pos:     [][3]float32{{0, 0, 1}, {1, 0, 1}, {0, 1, 1}},
			Norm:    [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}},
			UV:      [][2]float32{{0, 0}, {1, 0}, {0, 1}},
			Indices: []uint32{0, 1, 2},
		},
	}}
	out := filepath.Join(t.TempDir(), "car.fbx")
	if err := writeFBX(out, scene); err != nil {
		t.Fatal(err)
	}
	got, err := importFBX(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Meshes) != 2 {
		t.Fatalf("meshes=%d, want 2", len(got.Meshes))
	}
	if got.Meshes[0].Name != "hood" || got.Meshes[1].Name != "trunk" {
		t.Fatalf("names=%q,%q", got.Meshes[0].Name, got.Meshes[1].Name)
	}
	if len(got.Meshes[0].UV) != 3 {
		t.Fatalf("uvs=%d, want 3", len(got.Meshes[0].UV))
	}
	if math.Abs(float64(got.Meshes[0].UV[2][1])-0.0) > 1e-6 {
		t.Fatalf("UV V was not flipped for FBX: %v", got.Meshes[0].UV)
	}
	_ = os.Remove(out)
}

func TestFBXBinaryFooterAndModelProperties(t *testing.T) {
	scene := &Scene{Meshes: []*Mesh{{
		Name:    "cube",
		Pos:     [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
		Norm:    [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}},
		UV:      [][2]float32{{0, 0}, {1, 0}, {0, 1}},
		Indices: []uint32{0, 1, 2},
	}}}
	out := filepath.Join(t.TempDir(), "cube.fbx")
	if err := writeFBX(out, scene); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, fbxMagic) {
		t.Fatal("missing binary FBX header magic")
	}
	if !bytes.HasSuffix(data, fbxFooterMagic) {
		t.Fatal("missing FBX footer magic")
	}
	reserved := data[len(data)-len(fbxFooterMagic)-120 : len(data)-len(fbxFooterMagic)]
	if !bytes.Equal(reserved, make([]byte, 120)) {
		t.Fatal("footer reserved area is not blank")
	}
	for _, want := range []string{"DefaultAttributeIndex", "GeometryVersion", "1970-01-01 10:00:00:000"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Fatalf("FBX is missing %q", want)
		}
	}
}
