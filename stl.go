package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

func importSTL(path string) (*Scene, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m *Mesh
	if len(data) >= 84 {
		count := int(binary.LittleEndian.Uint32(data[80:84]))
		if count > 0 && len(data) == 84+50*count {
			m, err = parseBinarySTL(data, count)
		} else {
			m, err = parseASCIISTL(string(data))
		}
	} else {
		m, err = parseASCIISTL(string(data))
	}
	if err != nil {
		return nil, err
	}
	if m == nil || len(m.Indices) == 0 {
		return nil, errors.New("no triangles found in STL")
	}
	m.Name = strings.TrimSuffix(baseName(path), ".stl")
	scene := &Scene{Meshes: []*Mesh{m}}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	return scene, nil
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func parseBinarySTL(data []byte, count int) (*Mesh, error) {
	m := &Mesh{Pos: make([][3]float32, 0, count*3), Norm: make([][3]float32, 0, count*3), Indices: make([]uint32, 0, count*3)}
	off := 84
	for i := 0; i < count; i++ {
		var n [3]float32
		for k := 0; k < 3; k++ {
			n[k] = math.Float32frombits(binary.LittleEndian.Uint32(data[off+k*4:]))
		}
		off += 12
		start := len(m.Pos)
		for v := 0; v < 3; v++ {
			var p [3]float32
			for k := 0; k < 3; k++ {
				p[k] = math.Float32frombits(binary.LittleEndian.Uint32(data[off+k*4:]))
			}
			off += 12
			m.Pos = append(m.Pos, p)
		}
		off += 2
		if n[0] == 0 && n[1] == 0 && n[2] == 0 {
			n = faceNormal(m.Pos[start], m.Pos[start+1], m.Pos[start+2])
		} else {
			n = normalizeF32(n)
		}
		for v := 0; v < 3; v++ {
			m.Norm = append(m.Norm, n)
		}
		m.Indices = append(m.Indices, uint32(start), uint32(start+1), uint32(start+2))
	}
	return m, nil
}

func normalizeF32(v [3]float32) [3]float32 {
	n := normalize([3]float64{float64(v[0]), float64(v[1]), float64(v[2])})
	return [3]float32{float32(n[0]), float32(n[1]), float32(n[2])}
}

func parseASCIISTL(text string) (*Mesh, error) {
	m := &Mesh{}
	sc := bufio.NewScanner(strings.NewReader(text))
	var verts [][3]float32
	flush := func() {
		if len(verts) < 3 {
			verts = verts[:0]
			return
		}
		start := len(m.Pos)
		for i := 0; i < 3; i++ {
			m.Pos = append(m.Pos, verts[i])
		}
		n := faceNormal(verts[0], verts[1], verts[2])
		for i := 0; i < 3; i++ {
			m.Norm = append(m.Norm, n)
		}
		m.Indices = append(m.Indices, uint32(start), uint32(start+1), uint32(start+2))
		verts = verts[:0]
	}
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 4 && fields[0] == "vertex" {
			x, e1 := strconv.ParseFloat(fields[1], 32)
			y, e2 := strconv.ParseFloat(fields[2], 32)
			z, e3 := strconv.ParseFloat(fields[3], 32)
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("bad vertex in ASCII STL: %q", sc.Text())
			}
			verts = append(verts, [3]float32{float32(x), float32(y), float32(z)})
		} else if (len(fields) >= 1 && fields[0] == "endfacet") || (len(fields) >= 2 && fields[0] == "endloop") {
			flush()
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return m, nil
}

func writeSTL(path string, scene *Scene, ascii bool) error {
	if ascii {
		return writeSTLASCII(path, scene)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, tris := scene.Stats()
	header := make([]byte, 80)
	copy(header, "binary STL exported by glb-convert")
	if _, err := f.Write(header); err != nil {
		return err
	}
	if err := binary.Write(f, binary.LittleEndian, uint32(tris)); err != nil {
		return err
	}
	buf := new(bytes.Buffer)
	for _, m := range scene.Meshes {
		for i := 0; i+2 < len(m.Indices); i += 3 {
			a, b, c := m.Pos[m.Indices[i]], m.Pos[m.Indices[i+1]], m.Pos[m.Indices[i+2]]
			n := faceNormal(a, b, c)
			for _, v := range [][3]float32{n, a, b, c} {
				for k := 0; k < 3; k++ {
					_ = binary.Write(buf, binary.LittleEndian, math.Float32bits(v[k]))
				}
			}
			_ = binary.Write(buf, binary.LittleEndian, uint16(0))
		}
	}
	_, err = f.Write(buf.Bytes())
	return err
}

func writeSTLASCII(path string, scene *Scene) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "solid glb-convert")
	for _, m := range scene.Meshes {
		for i := 0; i+2 < len(m.Indices); i += 3 {
			a, b, c := m.Pos[m.Indices[i]], m.Pos[m.Indices[i+1]], m.Pos[m.Indices[i+2]]
			n := faceNormal(a, b, c)
			fmt.Fprintf(w, "  facet normal %g %g %g\n    outer loop\n", n[0], n[1], n[2])
			for _, v := range [][3]float32{a, b, c} {
				fmt.Fprintf(w, "      vertex %g %g %g\n", v[0], v[1], v[2])
			}
			fmt.Fprintln(w, "    endloop\n  endfacet")
		}
	}
	fmt.Fprintln(w, "endsolid glb-convert")
	return w.Flush()
}
