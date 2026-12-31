package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func importOBJ(path string) (*Scene, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var (
		vs, vns [][3]float32
		vts     [][2]float32
		objects []*Mesh
		cur     *Mesh
		curName string
		curKeys map[[3]int]uint32
		curUV   bool
		curNorm bool
	)
	flush := func() {
		if cur != nil && len(cur.Indices) > 0 {
			objects = append(objects, cur)
		}
		cur = nil
		curName = ""
		curKeys = nil
		curUV, curNorm = false, false
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024*1024), 64*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, fmt.Errorf("line %d: bad vertex", lineNo)
			}
			x, e1 := strconv.ParseFloat(fields[1], 32)
			y, e2 := strconv.ParseFloat(fields[2], 32)
			z, e3 := strconv.ParseFloat(fields[3], 32)
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("line %d: bad vertex number", lineNo)
			}
			vs = append(vs, [3]float32{float32(x), float32(y), float32(z)})
		case "vt":
			if len(fields) < 2 {
				return nil, fmt.Errorf("line %d: bad texture coordinate", lineNo)
			}
			u, e1 := strconv.ParseFloat(fields[1], 32)
			v := 0.0
			var e2 error
			if len(fields) > 2 {
				v, e2 = strconv.ParseFloat(fields[2], 32)
			}
			if e1 != nil || e2 != nil {
				return nil, fmt.Errorf("line %d: bad texture coordinate", lineNo)
			}
			vts = append(vts, [2]float32{float32(u), float32(v)})
		case "vn":
			if len(fields) < 4 {
				return nil, fmt.Errorf("line %d: bad normal", lineNo)
			}
			x, e1 := strconv.ParseFloat(fields[1], 32)
			y, e2 := strconv.ParseFloat(fields[2], 32)
			z, e3 := strconv.ParseFloat(fields[3], 32)
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("line %d: bad normal number", lineNo)
			}
			vns = append(vns, [3]float32{float32(x), float32(y), float32(z)})
		case "o", "g":
			name := ""
			if len(fields) > 1 {
				name = strings.Join(fields[1:], " ")
			}
			if cur != nil && len(cur.Indices) > 0 && name != curName {
				flush()
			}
			curName = name
		case "f":
			if cur == nil {
				curName = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
				cur = &Mesh{Name: curName}
				curKeys = map[[3]int]uint32{}
			}
			if len(fields) < 4 {
				continue
			}
			idx := make([]uint32, 0, len(fields)-1)
			for _, tok := range fields[1:] {
				key, err := parseOBJFaceVertex(tok, len(vs), len(vts), len(vns))
				if err != nil {
					return nil, fmt.Errorf("line %d: %w", lineNo, err)
				}
				vi, ti, ni := key[0], key[1], key[2]
				if di, ok := curKeys[key]; ok {
					idx = append(idx, di)
					continue
				}
				uvOK := ti >= 0 && ti < len(vts)
				nOK := ni >= 0 && ni < len(vns)
				if uvOK {
					curUV = true
				}
				if nOK {
					curNorm = true
				}
				cur.Pos = append(cur.Pos, vs[vi])
				if curUV {
					if uvOK {
						cur.UV = append(cur.UV, vts[ti])
					} else {
						cur.UV = append(cur.UV, [2]float32{})
					}
				}
				if curNorm {
					if nOK {
						cur.Norm = append(cur.Norm, vns[ni])
					} else {
						cur.Norm = append(cur.Norm, [3]float32{})
					}
				}
				di := uint32(len(cur.Pos) - 1)
				curKeys[key] = di
				idx = append(idx, di)
			}
			for i := 1; i+1 < len(idx); i++ {
				cur.Indices = append(cur.Indices, idx[0], idx[i], idx[i+1])
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	flush()
	if len(objects) == 0 {
		return nil, errors.New("no faces found in OBJ")
	}
	scene := &Scene{}
	for _, m := range objects {
		if len(m.UV) != len(m.Pos) {
			m.UV = nil
		}
		if len(m.Norm) != len(m.Pos) {
			m.Norm = nil
		}
		scene.Add(m)
	}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	return scene, nil
}

func parseOBJFaceVertex(tok string, nv, nt, nn int) ([3]int, error) {
	parts := strings.Split(tok, "/")
	get := func(s string, total int) (int, error) {
		if s == "" {
			return -1, nil
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("bad face index %q", s)
		}
		if n > 0 {
			n--
		} else if n < 0 {
			n = total + n
		} else {
			return 0, fmt.Errorf("invalid index 0 in %q", tok)
		}
		if n < 0 || n >= total {
			return 0, fmt.Errorf("face index %q out of range", tok)
		}
		return n, nil
	}
	vi, err := get(parts[0], nv)
	if err != nil {
		return [3]int{}, err
	}
	ti, ni := -1, -1
	if len(parts) > 1 {
		if ti, err = get(parts[1], nt); err != nil && parts[1] != "" {
			return [3]int{}, err
		}
	}
	if len(parts) > 2 {
		if ni, err = get(parts[2], nn); err != nil && parts[2] != "" {
			return [3]int{}, err
		}
	}
	if vi < 0 {
		return [3]int{}, errors.New("face without vertex index")
	}
	return [3]int{vi, ti, ni}, nil
}

func writeOBJ(path string, scene *Scene) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "# exported by glb-convert")
	base := 1
	for _, m := range scene.Meshes {
		if len(m.Pos) == 0 || len(m.Indices) == 0 {
			continue
		}
		if m.Name != "" {
			fmt.Fprintf(w, "o %s\n", m.Name)
		}
		for _, p := range m.Pos {
			fmt.Fprintf(w, "v %g %g %g\n", p[0], p[1], p[2])
		}
		hasUV := len(m.UV) == len(m.Pos)
		hasN := len(m.Norm) == len(m.Pos)
		if hasUV {
			for _, uv := range m.UV {
				fmt.Fprintf(w, "vt %g %g\n", uv[0], uv[1])
			}
		}
		if hasN {
			for _, n := range m.Norm {
				fmt.Fprintf(w, "vn %g %g %g\n", n[0], n[1], n[2])
			}
		}
		for i := 0; i+2 < len(m.Indices); i += 3 {
			a, b, c := int(m.Indices[i])+base, int(m.Indices[i+1])+base, int(m.Indices[i+2])+base
			switch {
			case hasUV && hasN:
				fmt.Fprintf(w, "f %d/%d/%d %d/%d/%d %d/%d/%d\n", a, a, a, b, b, b, c, c, c)
			case hasUV:
				fmt.Fprintf(w, "f %d/%d %d/%d %d/%d\n", a, a, b, b, c, c)
			case hasN:
				fmt.Fprintf(w, "f %d//%d %d//%d %d//%d\n", a, a, b, b, c, c)
			default:
				fmt.Fprintf(w, "f %d %d %d\n", a, b, c)
			}
		}
		base += len(m.Pos)
	}
	return w.Flush()
}
