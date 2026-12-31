package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func fbxEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return s
}

func writeFBXASCII(path string, scene *Scene) error {
	if err := scene.Validate(); err != nil {
		return err
	}
	if len(scene.Meshes) == 0 {
		return errors.New("nothing to export")
	}
	var b strings.Builder
	b.WriteString("; FBX 7.4.0 project file\n")
	b.WriteString("FBXHeaderExtension:  {\n")
	b.WriteString("    FBXHeaderVersion: 1003\n")
	b.WriteString("    FBXVersion: 7400\n")
	b.WriteString("    Creator: \"glb-convert\"\n")
	b.WriteString("}\n")
	b.WriteString("GlobalSettings:  {\n")
	b.WriteString("    Version: 1000\n")
	b.WriteString("    Properties70:  {\n")
	b.WriteString("        P: \"UpAxis\", \"int\", \"Integer\", \"\",1\n")
	b.WriteString("        P: \"UpAxisSign\", \"int\", \"Integer\", \"\",1\n")
	b.WriteString("        P: \"FrontAxis\", \"int\", \"Integer\", \"\",2\n")
	b.WriteString("        P: \"FrontAxisSign\", \"int\", \"Integer\", \"\",1\n")
	b.WriteString("        P: \"CoordAxis\", \"int\", \"Integer\", \"\",0\n")
	b.WriteString("        P: \"CoordAxisSign\", \"int\", \"Integer\", \"\",1\n")
	b.WriteString("        P: \"UnitScaleFactor\", \"double\", \"Number\", \"\",100\n")
	b.WriteString("    }\n")
	b.WriteString("}\n")
	b.WriteString("Documents:  {\n")
	b.WriteString("    Count: 1\n")
	b.WriteString("    Document: 1, \"\", \"Scene\" {\n")
	b.WriteString("        RootNode: 0\n")
	b.WriteString("    }\n")
	b.WriteString("}\n")
	b.WriteString("References:  {\n}\n")
	b.WriteString("Definitions:  {\n    Version: 100\n    Count: 0\n}\n")
	b.WriteString("Objects:  {\n")

	usedNames := map[string]int{}
	names := make([]string, len(scene.Meshes))
	for i, m := range scene.Meshes {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = fmt.Sprintf("mesh_%d", i)
		}
		if n, ok := usedNames[name]; ok {
			usedNames[name] = n + 1
			name = fmt.Sprintf("%s_%d", name, n+1)
		} else {
			usedNames[name] = 0
		}
		names[i] = name
	}

	for i, m := range scene.Meshes {
		gid := 100000 + i*2
		mid := 100001 + i*2
		name := fbxEscape(names[i])
		// Positions
		b.WriteString(fmt.Sprintf("    Geometry: %d, \"Geometry::%s\", \"Mesh\" {\n", gid, name))
		b.WriteString("        Version: 124\n")
		b.WriteString("        Properties70:  {\n        }\n")
		b.WriteString("        Vertices: *")
		b.WriteString(strconv.Itoa(len(m.Pos) * 3))
		b.WriteString(" {\n            a: ")
		for vi, p := range m.Pos {
			if vi > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.FormatFloat(float64(p[0]), 'g', -1, 32))
			b.WriteByte(',')
			b.WriteString(strconv.FormatFloat(float64(p[1]), 'g', -1, 32))
			b.WriteByte(',')
			b.WriteString(strconv.FormatFloat(float64(p[2]), 'g', -1, 32))
		}
		b.WriteString("\n        }\n")
		// Polygon vertex indices: each triangle is a polygon with last index inverted.
		b.WriteString("        PolygonVertexIndex: *")
		b.WriteString(strconv.Itoa(len(m.Indices)))
		b.WriteString(" {\n            a: ")
		for ti := 0; ti+2 < len(m.Indices); ti += 3 {
			if ti > 0 {
				b.WriteByte(',')
			}
			a, c, d := int(m.Indices[ti]), int(m.Indices[ti+1]), int(m.Indices[ti+2])
			b.WriteString(strconv.Itoa(a))
			b.WriteByte(',')
			b.WriteString(strconv.Itoa(c))
			b.WriteByte(',')
			b.WriteString(strconv.Itoa(-(d + 1)))
		}
		b.WriteString("\n        }\n")
		if len(m.Norm) == len(m.Pos) {
			b.WriteString("        LayerElementNormal: 0 {\n")
			b.WriteString("            Version: 101\n")
			b.WriteString("            Name: \"\"\n")
			b.WriteString("            MappingInformationType: \"ByPolygonVertex\"\n")
			b.WriteString("            ReferenceInformationType: \"Direct\"\n")
			b.WriteString("            Normals: *")
			b.WriteString(strconv.Itoa(len(m.Indices) * 3))
			b.WriteString(" {\n                a: ")
			first := true
			for ti := 0; ti+2 < len(m.Indices); ti += 3 {
				for k := 0; k < 3; k++ {
					n := m.Norm[m.Indices[ti+k]]
					if !first {
						b.WriteByte(',')
					}
					first = false
					b.WriteString(strconv.FormatFloat(float64(n[0]), 'g', -1, 32))
					b.WriteByte(',')
					b.WriteString(strconv.FormatFloat(float64(n[1]), 'g', -1, 32))
					b.WriteByte(',')
					b.WriteString(strconv.FormatFloat(float64(n[2]), 'g', -1, 32))
				}
			}
			b.WriteString("\n            }\n")
			b.WriteString("        }\n")
		}
		if len(m.UV) == len(m.Pos) {
			b.WriteString("        LayerElementUV: 0 {\n")
			b.WriteString("            Version: 101\n")
			b.WriteString("            Name: \"UVMap\"\n")
			b.WriteString("            MappingInformationType: \"ByPolygonVertex\"\n")
			b.WriteString("            ReferenceInformationType: \"IndexToDirect\"\n")
			b.WriteString("            UV: *")
			b.WriteString(strconv.Itoa(len(m.Indices) * 2))
			b.WriteString(" {\n                a: ")
			first := true
			for ti := 0; ti+2 < len(m.Indices); ti += 3 {
				for k := 0; k < 3; k++ {
					uv := m.UV[m.Indices[ti+k]]
					if !first {
						b.WriteByte(',')
					}
					first = false
					b.WriteString(strconv.FormatFloat(float64(uv[0]), 'g', -1, 32))
					b.WriteByte(',')
					// glTF texture origin is top-left; FBX/Unity use bottom-left.
					b.WriteString(strconv.FormatFloat(float64(1-uv[1]), 'g', -1, 32))
				}
			}
			b.WriteString("\n            }\n")
			b.WriteString("            UVIndex: *")
			b.WriteString(strconv.Itoa(len(m.Indices)))
			b.WriteString(" {\n                a: ")
			for i := 0; i < len(m.Indices); i++ {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(strconv.Itoa(i))
			}
			b.WriteString("\n            }\n")
			b.WriteString("        }\n")
		}
		b.WriteString("        Layer: 0 {\n")
		b.WriteString("            Version: 100\n")
		if len(m.Norm) == len(m.Pos) {
			b.WriteString("            LayerElement:  {\n                Type: \"LayerElementNormal\"\n                TypedIndex: 0\n            }\n")
		}
		if len(m.UV) == len(m.Pos) {
			b.WriteString("            LayerElement:  {\n                Type: \"LayerElementUV\"\n                TypedIndex: 0\n            }\n")
		}
		b.WriteString("        }\n")
		b.WriteString("    }\n")
		b.WriteString(fmt.Sprintf("    Model: %d, \"Model::%s\", \"Mesh\" {\n", mid, name))
		b.WriteString("        Version: 232\n")
		b.WriteString("        Properties70:  {\n            P: \"D\", \"String\", \"\", \"\", \"\"\n        }\n")
		b.WriteString("        Shading: T\n")
		b.WriteString("        Culling: \"CullingOff\"\n")
		b.WriteString("    }\n")
	}

	b.WriteString("}\n")
	b.WriteString("Connections:  {\n")
	for i := range scene.Meshes {
		gid := 100000 + i*2
		mid := 100001 + i*2
		b.WriteString(fmt.Sprintf("    C: \"OO\",%d,%d\n", gid, mid))
		b.WriteString(fmt.Sprintf("    C: \"OO\",%d,0\n", mid))
	}
	b.WriteString("}\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return nil
}

// writeFBX writes a binary FBX (7.4) — the only flavour Unity/Blender/FBX SDK
// importers accept.
func writeFBX(path string, scene *Scene) error {
	return writeFBXBinary(path, scene)
}
