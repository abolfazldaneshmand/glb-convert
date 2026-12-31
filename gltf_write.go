package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
)

type outDoc struct {
	Asset       outAsset        `json:"asset"`
	Scene       int             `json:"scene"`
	Scenes      []outScene      `json:"scenes"`
	Nodes       []outNode       `json:"nodes"`
	Meshes      []outMesh       `json:"meshes"`
	Accessors   []outAccessor   `json:"accessors"`
	BufferViews []outBufferView `json:"bufferViews"`
	Buffers     []outBuffer     `json:"buffers"`
}

type outAsset struct {
	Version   string `json:"version"`
	Generator string `json:"generator"`
}
type outScene struct {
	Nodes []int `json:"nodes"`
}
type outNode struct {
	Name string `json:"name,omitempty"`
	Mesh int    `json:"mesh"`
}
type outMesh struct {
	Name       string         `json:"name,omitempty"`
	Primitives []outPrimitive `json:"primitives"`
}
type outPrimitive struct {
	Attributes map[string]int `json:"attributes"`
	Indices    int            `json:"indices"`
	Mode       int            `json:"mode"`
}
type outAccessor struct {
	BufferView    int       `json:"bufferView"`
	ByteOffset    int       `json:"byteOffset,omitempty"`
	ComponentType int       `json:"componentType"`
	Count         int       `json:"count"`
	Type          string    `json:"type"`
	Min           []float64 `json:"min,omitempty"`
	Max           []float64 `json:"max,omitempty"`
}
type outBufferView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	Target     int `json:"target,omitempty"`
}
type outBuffer struct {
	ByteLength int `json:"byteLength"`
}

func writeGLB(path string, scene *Scene) error {
	if err := scene.Validate(); err != nil {
		return err
	}
	if len(scene.Meshes) == 0 {
		return errors.New("nothing to export")
	}
	var bin bytes.Buffer
	writeBlob := func(data []byte, target int) outBufferView {
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		off := bin.Len()
		bin.Write(data)
		return outBufferView{Buffer: 0, ByteOffset: off, ByteLength: len(data), Target: target}
	}
	doc := outDoc{
		Asset:  outAsset{Version: "2.0", Generator: "glb-convert"},
		Scene:  0,
		Scenes: []outScene{{}},
	}

	for _, m := range scene.Meshes {
		if len(m.Pos) == 0 || len(m.Indices) == 0 {
			continue
		}
		posBytes := make([]byte, len(m.Pos)*12)
		min := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		max := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for i, p := range m.Pos {
			for k := 0; k < 3; k++ {
				v := float64(p[k])
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return errors.New("vertex contains NaN or Inf")
				}
				binary.LittleEndian.PutUint32(posBytes[i*12+k*4:], math.Float32bits(float32(v)))
				if v < min[k] {
					min[k] = v
				}
				if v > max[k] {
					max[k] = v
				}
			}
		}
		pv := writeBlob(posBytes, 34962)
		pAcc := len(doc.Accessors)
		doc.Accessors = append(doc.Accessors, outAccessor{
			BufferView: len(doc.BufferViews), ComponentType: 5126, Count: len(m.Pos), Type: "VEC3",
			Min: []float64{min[0], min[1], min[2]}, Max: []float64{max[0], max[1], max[2]},
		})
		doc.BufferViews = append(doc.BufferViews, pv)
		attrs := map[string]int{"POSITION": pAcc}

		if len(m.Norm) == len(m.Pos) {
			nb := make([]byte, len(m.Norm)*12)
			for i, n := range m.Norm {
				binary.LittleEndian.PutUint32(nb[i*12:], math.Float32bits(n[0]))
				binary.LittleEndian.PutUint32(nb[i*12+4:], math.Float32bits(n[1]))
				binary.LittleEndian.PutUint32(nb[i*12+8:], math.Float32bits(n[2]))
			}
			nv := writeBlob(nb, 34962)
			attrs["NORMAL"] = len(doc.Accessors)
			doc.Accessors = append(doc.Accessors, outAccessor{
				BufferView: len(doc.BufferViews), ComponentType: 5126, Count: len(m.Norm), Type: "VEC3",
			})
			doc.BufferViews = append(doc.BufferViews, nv)
		}
		if len(m.UV) == len(m.Pos) {
			ub := make([]byte, len(m.UV)*8)
			for i, uv := range m.UV {
				binary.LittleEndian.PutUint32(ub[i*8:], math.Float32bits(uv[0]))
				binary.LittleEndian.PutUint32(ub[i*8+4:], math.Float32bits(uv[1]))
			}
			uvv := writeBlob(ub, 34962)
			attrs["TEXCOORD_0"] = len(doc.Accessors)
			doc.Accessors = append(doc.Accessors, outAccessor{
				BufferView: len(doc.BufferViews), ComponentType: 5126, Count: len(m.UV), Type: "VEC2",
			})
			doc.BufferViews = append(doc.BufferViews, uvv)
		}
		ib := make([]byte, len(m.Indices)*4)
		for i, idx := range m.Indices {
			binary.LittleEndian.PutUint32(ib[i*4:], idx)
		}
		iv := writeBlob(ib, 34963)
		ia := len(doc.Accessors)
		doc.Accessors = append(doc.Accessors, outAccessor{
			BufferView: len(doc.BufferViews), ComponentType: 5125, Count: len(m.Indices), Type: "SCALAR",
		})
		doc.BufferViews = append(doc.BufferViews, iv)

		nodeIdx := len(doc.Nodes)
		node := outNode{Mesh: len(doc.Meshes)}
		if len(scene.Meshes) > 1 || m.Name != "" {
			name := m.Name
			if name == "" {
				name = "mesh"
			}
			node.Name = name
		}
		doc.Nodes = append(doc.Nodes, node)
		doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, nodeIdx)
		doc.Meshes = append(doc.Meshes, outMesh{
			Name: m.Name,
			Primitives: []outPrimitive{{
				Attributes: attrs,
				Indices:    ia,
				Mode:       4,
			}},
		})
	}
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	doc.Buffers = []outBuffer{{ByteLength: bin.Len()}}
	js, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	binBytes := bin.Bytes()
	var out bytes.Buffer
	out.Write([]byte("glTF"))
	_ = binary.Write(&out, binary.LittleEndian, uint32(2))
	total := 12 + 8 + len(js) + 8 + len(binBytes)
	_ = binary.Write(&out, binary.LittleEndian, uint32(total))
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(js)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(chunkJSON))
	out.Write(js)
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(binBytes)))
	_ = binary.Write(&out, binary.LittleEndian, uint32(chunkBIN))
	out.Write(binBytes)
	return os.WriteFile(path, out.Bytes(), 0o644)
}
