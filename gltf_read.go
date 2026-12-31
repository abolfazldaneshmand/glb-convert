package main

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

type gltfNode struct {
	Name        string    `json:"name"`
	Mesh        *int      `json:"mesh"`
	Children    []int     `json:"children"`
	Matrix      []float64 `json:"matrix"`
	Translation []float64 `json:"translation"`
	Rotation    []float64 `json:"rotation"`
	Scale       []float64 `json:"scale"`
}

type gltfPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    *int           `json:"indices"`
	Mode       *int           `json:"mode"`
}

type gltfMesh struct {
	Name       string          `json:"name"`
	Primitives []gltfPrimitive `json:"primitives"`
}

type gltfAccessor struct {
	BufferView    *int   `json:"bufferView"`
	ByteOffset    int    `json:"byteOffset"`
	ComponentType int    `json:"componentType"`
	Normalized    bool   `json:"normalized"`
	Count         int    `json:"count"`
	Type          string `json:"type"`
}

type gltfBufferView struct {
	Buffer     int  `json:"buffer"`
	ByteOffset int  `json:"byteOffset"`
	ByteLength int  `json:"byteLength"`
	ByteStride *int `json:"byteStride"`
}

type gltfBuffer struct {
	URI        string `json:"uri"`
	ByteLength int    `json:"byteLength"`
}

type gltfDoc struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	Scene  *int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes       []gltfNode       `json:"nodes"`
	Meshes      []gltfMesh       `json:"meshes"`
	Accessors   []gltfAccessor   `json:"accessors"`
	BufferViews []gltfBufferView `json:"bufferViews"`
	Buffers     []gltfBuffer     `json:"buffers"`
	bin         []byte
	dir         string
}

const (
	magicGLB  = 0x46546C67
	chunkJSON = 0x4E4F534A
	chunkBIN  = 0x004E4942
)

func readGLBData(data []byte) (jsonChunk, binChunk []byte, err error) {
	if len(data) < 12 {
		return nil, nil, errors.New("not a GLB file: too short")
	}
	if binary.LittleEndian.Uint32(data[0:4]) != magicGLB {
		return nil, nil, errors.New("not a GLB file: bad magic")
	}
	if v := binary.LittleEndian.Uint32(data[4:8]); v != 2 {
		return nil, nil, fmt.Errorf("unsupported GLB version %d", v)
	}
	total := int(binary.LittleEndian.Uint32(data[8:12]))
	if total > len(data) {
		total = len(data)
	}
	off := 12
	for off+8 <= total {
		clen := int(binary.LittleEndian.Uint32(data[off : off+4]))
		ctype := binary.LittleEndian.Uint32(data[off+4 : off+8])
		off += 8
		if off+clen > total {
			return nil, nil, errors.New("truncated GLB chunk")
		}
		chunk := data[off : off+clen]
		off += clen
		switch ctype {
		case chunkJSON:
			jsonChunk = chunk
		case chunkBIN:
			binChunk = chunk
		}
	}
	if jsonChunk == nil {
		return nil, nil, errors.New("GLB has no JSON chunk")
	}
	return jsonChunk, binChunk, nil
}

func loadGLTF(path string) (*gltfDoc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc := &gltfDoc{dir: filepath.Dir(path)}
	if len(data) >= 4 && binary.LittleEndian.Uint32(data[:4]) == magicGLB {
		js, bin, err := readGLBData(data)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(js, doc); err != nil {
			return nil, fmt.Errorf("parse GLB JSON: %w", err)
		}
		doc.bin = bin
	} else {
		if err := json.Unmarshal(data, doc); err != nil {
			return nil, fmt.Errorf("parse glTF JSON: %w", err)
		}
	}
	if doc.Asset.Version != "" && !strings.HasPrefix(doc.Asset.Version, "2.") {
		return nil, fmt.Errorf("unsupported glTF version %q", doc.Asset.Version)
	}
	return doc, nil
}

func (d *gltfDoc) bufferData(i int) ([]byte, error) {
	if i < 0 || i >= len(d.Buffers) {
		return nil, fmt.Errorf("buffer %d out of range", i)
	}
	b := d.Buffers[i]
	if b.URI == "" {
		if i == 0 && d.bin != nil {
			return d.bin, nil
		}
		return nil, fmt.Errorf("buffer %d has no URI and no GLB BIN chunk", i)
	}
	if strings.HasPrefix(b.URI, "data:") {
		comma := strings.IndexByte(b.URI, ',')
		if comma < 0 {
			return nil, errors.New("malformed data URI")
		}
		raw, err := base64.StdEncoding.DecodeString(b.URI[comma+1:])
		if err != nil {
			return nil, fmt.Errorf("decode data URI: %w", err)
		}
		return raw, nil
	}
	p := filepath.Join(d.dir, b.URI)
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("read buffer %q: %w", b.URI, err)
	}
	return raw, nil
}

var componentSize = map[int]int{
	5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4,
}

var componentCount = map[string]int{
	"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT2": 4, "MAT3": 9, "MAT4": 16,
}

func (d *gltfDoc) readAccessor(idx int) ([]float64, int, error) {
	if idx < 0 || idx >= len(d.Accessors) {
		return nil, 0, fmt.Errorf("accessor %d out of range", idx)
	}
	a := d.Accessors[idx]
	ncomp, ok := componentCount[a.Type]
	if !ok {
		return nil, 0, fmt.Errorf("accessor %d: unknown type %q", idx, a.Type)
	}
	csize, ok := componentSize[a.ComponentType]
	if !ok {
		return nil, 0, fmt.Errorf("accessor %d: unknown component type %d", idx, a.ComponentType)
	}
	if a.BufferView == nil {
		return make([]float64, a.Count*ncomp), ncomp, nil
	}
	if *a.BufferView < 0 || *a.BufferView >= len(d.BufferViews) {
		return nil, 0, fmt.Errorf("accessor %d: bad bufferView", idx)
	}
	bv := d.BufferViews[*a.BufferView]
	buf, err := d.bufferData(bv.Buffer)
	if err != nil {
		return nil, 0, err
	}
	start := bv.ByteOffset + a.ByteOffset
	stride := csize * ncomp
	if bv.ByteStride != nil && *bv.ByteStride > 0 {
		stride = *bv.ByteStride
	}
	if start < 0 || a.Count > 0 && start+stride*(a.Count-1)+csize*ncomp > len(buf) {
		return nil, 0, fmt.Errorf("accessor %d: data out of buffer bounds", idx)
	}
	out := make([]float64, a.Count*ncomp)
	for i := 0; i < a.Count; i++ {
		base := start + i*stride
		for j := 0; j < ncomp; j++ {
			p := base + j*csize
			var v float64
			switch a.ComponentType {
			case 5120:
				v = float64(int8(buf[p]))
			case 5121:
				v = float64(buf[p])
			case 5122:
				v = float64(int16(binary.LittleEndian.Uint16(buf[p:])))
			case 5123:
				v = float64(binary.LittleEndian.Uint16(buf[p:]))
			case 5125:
				v = float64(binary.LittleEndian.Uint32(buf[p:]))
			case 5126:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[p:])))
			}
			if a.Normalized {
				switch a.ComponentType {
				case 5120:
					v = math.Max(v/127, -1)
				case 5121:
					v /= 255
				case 5122:
					v = math.Max(v/32767, -1)
				case 5123:
					v /= 65535
				}
			}
			out[i*ncomp+j] = v
		}
	}
	return out, ncomp, nil
}

// embeddedGLB reports whether path is a GLB or JSON glTF.
func isGLTF(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".glb" || ext == ".gltf"
}

func importGLTF(path string) (*Scene, error) {
	doc, err := loadGLTF(path)
	if err != nil {
		return nil, err
	}
	scene := &Scene{}

	var visit func(nodeIdx int, parent mat4, depth int) error
	visit = func(nodeIdx int, parent mat4, depth int) error {
		if depth > 512 {
			return errors.New("node hierarchy too deep")
		}
		if nodeIdx < 0 || nodeIdx >= len(doc.Nodes) {
			return fmt.Errorf("node %d out of range", nodeIdx)
		}
		n := doc.Nodes[nodeIdx]
		local := matIdentity()
		if len(n.Matrix) == 16 {
			for i := 0; i < 16; i++ {
				local[i] = n.Matrix[i]
			}
		} else {
			t, r, s := [3]float64{}, [4]float64{0, 0, 0, 1}, [3]float64{1, 1, 1}
			if len(n.Translation) == 3 {
				copy(t[:], n.Translation)
			}
			if len(n.Rotation) == 4 {
				copy(r[:], n.Rotation)
			}
			if len(n.Scale) == 3 {
				copy(s[:], n.Scale)
			}
			local = matFromTRS(t, r, s, len(n.Translation) == 3, len(n.Rotation) == 4, len(n.Scale) == 3)
		}
		world := matMul(parent, local)
		if n.Mesh != nil && *n.Mesh >= 0 && *n.Mesh < len(doc.Meshes) {
			gm := doc.Meshes[*n.Mesh]
			nm := normalMatrix(world)
			for pi, prim := range gm.Primitives {
				mode := 4
				if prim.Mode != nil {
					mode = *prim.Mode
				}
				if mode != 4 {
					continue
				}
				posRaw, pcomp, err := doc.readAccessor(prim.Attributes["POSITION"])
				if err != nil {
					return fmt.Errorf("mesh %q primitive %d: %w", gm.Name, pi, err)
				}
				if pcomp != 3 {
					return fmt.Errorf("mesh %q: POSITION is not VEC3", gm.Name)
				}
				count := len(posRaw) / 3
				m := &Mesh{Name: gm.Name}
				if m.Name == "" {
					m.Name = n.Name
				}
				m.Pos = make([][3]float32, count)
				for i := 0; i < count; i++ {
					v := world.point([3]float64{posRaw[i*3], posRaw[i*3+1], posRaw[i*3+2]})
					m.Pos[i] = [3]float32{float32(v[0]), float32(v[1]), float32(v[2])}
				}
				if ni, ok := prim.Attributes["NORMAL"]; ok {
					normRaw, ncomp, err := doc.readAccessor(ni)
					if err == nil && ncomp == 3 && len(normRaw) == count*3 {
						m.Norm = make([][3]float32, count)
						for i := 0; i < count; i++ {
							v := applyNormal(nm, [3]float64{normRaw[i*3], normRaw[i*3+1], normRaw[i*3+2]})
							v = normalize(v)
							m.Norm[i] = [3]float32{float32(v[0]), float32(v[1]), float32(v[2])}
						}
					}
				}
				if ui, ok := prim.Attributes["TEXCOORD_0"]; ok {
					uvRaw, ucomp, err := doc.readAccessor(ui)
					if err == nil && ucomp == 2 && len(uvRaw) == count*2 {
						m.UV = make([][2]float32, count)
						for i := 0; i < count; i++ {
							m.UV[i] = [2]float32{float32(uvRaw[i*2]), float32(uvRaw[i*2+1])}
						}
					}
				}
				if prim.Indices != nil {
					idxRaw, icomp, err := doc.readAccessor(*prim.Indices)
					if err != nil {
						return err
					}
					if icomp != 1 {
						return fmt.Errorf("mesh %q: indices are not SCALAR", gm.Name)
					}
					m.Indices = make([]uint32, len(idxRaw))
					for i, v := range idxRaw {
						if v < 0 || int(v) >= count || math.IsNaN(v) {
							return fmt.Errorf("mesh %q: index %d out of range", gm.Name, int(v))
						}
						m.Indices[i] = uint32(v)
					}
				} else {
					m.Indices = make([]uint32, count)
					for i := range m.Indices {
						m.Indices[i] = uint32(i)
					}
				}
				if len(m.Indices) > 0 {
					scene.Add(m)
				}
			}
		}
		for _, c := range n.Children {
			if err := visit(c, world, depth+1); err != nil {
				return err
			}
		}
		return nil
	}

	roots := []int(nil)
	if doc.Scene != nil && *doc.Scene >= 0 && *doc.Scene < len(doc.Scenes) {
		roots = doc.Scenes[*doc.Scene].Nodes
	} else if len(doc.Scenes) > 0 {
		roots = doc.Scenes[0].Nodes
	} else {
		child := make(map[int]bool)
		for _, n := range doc.Nodes {
			for _, c := range n.Children {
				child[c] = true
			}
		}
		for i := range doc.Nodes {
			if !child[i] {
				roots = append(roots, i)
			}
		}
	}
	for _, r := range roots {
		if err := visit(r, matIdentity(), 0); err != nil {
			return nil, err
		}
	}
	if len(scene.Meshes) == 0 {
		return nil, errors.New("no triangle meshes found")
	}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	return scene, nil
}
