package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
)

// Binary FBX (7.4) writer. Unity's importer (and most FBX SDK consumers)
// expect a binary file; the ASCII variant is rejected by them outright.

type bprop struct {
	tag byte
	i   int64
	f   float64
	s   string
	fa  []float64
	ia  []int32
}

type bnode struct {
	name     string
	props    []bprop
	children []*bnode
}

func bn(name string) *bnode { return &bnode{name: name} }

func (n *bnode) add(c *bnode) *bnode {
	n.children = append(n.children, c)
	return n
}

func pI(v int) bprop    { return bprop{tag: 'I', i: int64(int32(v))} }
func pL(v int64) bprop  { return bprop{tag: 'L', i: v} }
func pS(v string) bprop { return bprop{tag: 'S', s: v} }
func pC(v bool) bprop   { return bprop{tag: 'C', i: boolInt(v)} }
func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
func pFA(v []float64) bprop { return bprop{tag: 'd', fa: v} }
func pIA(v []int32) bprop   { return bprop{tag: 'i', ia: v} }

func (p bprop) write(w *bytes.Buffer) {
	w.WriteByte(p.tag)
	switch p.tag {
	case 'C':
		w.WriteByte(byte(p.i))
	case 'I':
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(int32(p.i)))
		w.Write(b[:])
	case 'L':
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(p.i))
		w.Write(b[:])
	case 'R':
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.s)))
		w.Write(b[:])
		w.WriteString(p.s)
	case 'S':
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.s)))
		w.Write(b[:])
		w.WriteString(p.s)
	case 'D':
		var b8 [8]byte
		binary.LittleEndian.PutUint64(b8[:], math.Float64bits(p.f))
		w.Write(b8[:])
	case 'd':
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.fa)))
		w.Write(b[:])
		binary.LittleEndian.PutUint32(b[:], 0)
		w.Write(b[:])
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.fa)*8))
		w.Write(b[:])
		for _, f := range p.fa {
			var b8 [8]byte
			binary.LittleEndian.PutUint64(b8[:], math.Float64bits(f))
			w.Write(b8[:])
		}
	case 'i':
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.ia)))
		w.Write(b[:])
		binary.LittleEndian.PutUint32(b[:], 0)
		w.Write(b[:])
		binary.LittleEndian.PutUint32(b[:], uint32(len(p.ia)*4))
		w.Write(b[:])
		for _, v := range p.ia {
			binary.LittleEndian.PutUint32(b[:], uint32(v))
			w.Write(b[:])
		}
	}
}

func encodeBNode(buf *bytes.Buffer, n *bnode) {
	start := buf.Len()
	buf.Write(make([]byte, 4))

	var props bytes.Buffer
	for _, p := range n.props {
		p.write(&props)
	}

	var hdr [4]byte
	binary.LittleEndian.PutUint32(hdr[:], uint32(len(n.props)))
	buf.Write(hdr[:])
	binary.LittleEndian.PutUint32(hdr[:], uint32(props.Len()))
	buf.Write(hdr[:])
	buf.WriteByte(byte(len(n.name)))
	buf.WriteString(n.name)
	buf.Write(props.Bytes())

	for _, c := range n.children {
		encodeBNode(buf, c)
	}
	if len(n.children) > 0 {
		buf.Write(make([]byte, 13))
	}

	binary.LittleEndian.PutUint32(buf.Bytes()[start:start+4], uint32(buf.Len()))
}

func writeFBXBinary(path string, scene *Scene) error {
	if err := scene.Validate(); err != nil {
		return err
	}
	if len(scene.Meshes) == 0 {
		return errors.New("nothing to export")
	}

	var buf bytes.Buffer
	buf.Write(fbxMagic)
	var v [4]byte
	binary.LittleEndian.PutUint32(v[:], 7400)
	buf.Write(v[:])

	// FBXHeaderExtension
	hdr := bn("FBXHeaderExtension")
	hdr.add(bn("FBXHeaderVersion").with(pI(1003)))
	hdr.add(bn("FBXVersion").with(pI(7400)))
	hdr.add(bn("Creator").with(pS("glb-convert")))
	encodeBNode(&buf, hdr)

	// FileId / CreationTime / Creator (top-level metadata Unity's SDK expects).
	// The FBX SDK derives part of its footer check from these values, so the
	// fixed pair Blender writes (and Autodesk tools accept) is used here.
	encodeBNode(&buf, bn("FileId").with(bprop{tag: 'R', s: "\x28\xb3\x2a\xeb\xb6\x24\xcc\xc2\xbf\xc8\xb0\x2a\xa9\x2b\xfc\xf1"}))
	encodeBNode(&buf, bn("CreationTime").with(pS("1970-01-01 10:00:00:000")))
	encodeBNode(&buf, bn("Creator").with(pS("glb-convert")))

	// GlobalSettings
	gs := bn("GlobalSettings")
	gsv := bn("Version").with(pI(1000))
	gs.add(gsv)
	p70 := bn("Properties70")
	p70.add(prop70("UpAxis", "int", "Integer", pI(1)))
	p70.add(prop70("UpAxisSign", "int", "Integer", pI(1)))
	p70.add(prop70("FrontAxis", "int", "Integer", pI(2)))
	p70.add(prop70("FrontAxisSign", "int", "Integer", pI(1)))
	p70.add(prop70("CoordAxis", "int", "Integer", pI(0)))
	p70.add(prop70("CoordAxisSign", "int", "Integer", pI(1)))
	p70.add(prop70("UnitScaleFactor", "double", "Number", bprop{tag: 'D', f: 100}))
	gs.add(p70)
	encodeBNode(&buf, gs)

	// Documents
	docs := bn("Documents")
	docs.add(bn("Count").with(pI(1)))
	doc := bn("Document").with(pL(1), pS(""), pS("Scene"))
	doc.add(bn("RootNode").with(pL(0)))
	docs.add(doc)
	encodeBNode(&buf, docs)

	// References / Definitions
	encodeBNode(&buf, bn("References"))
	defs := bn("Definitions")
	defs.add(bn("Version").with(pI(100)))
	defs.add(bn("Count").with(pI(len(scene.Meshes)*2 + 1)))
	defs.add(objectTypeDef("GlobalSettings", 1))
	defs.add(objectTypeDef("Geometry", len(scene.Meshes)))
	defs.add(objectTypeDef("Model", len(scene.Meshes)))
	encodeBNode(&buf, defs)

	// Objects
	objects := bn("Objects")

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

	countGeom, countModel := 0, 0
	for i, m := range scene.Meshes {
		gid := int64(100000 + i*2)
		mid := int64(100001 + i*2)
		name := names[i]

		g := bn("Geometry").with(pL(gid), pS(name+"\x00\x01"+"Geometry"), pS("Mesh"))
		g.add(bn("GeometryVersion").with(pI(124)))

		verts := make([]float64, 0, len(m.Pos)*3)
		for _, p := range m.Pos {
			verts = append(verts, float64(p[0]), float64(p[1]), float64(p[2]))
		}
		g.add(bn("Vertices").with(pFA(verts)))

		pvi := make([]int32, 0, len(m.Indices))
		for ti := 0; ti+2 < len(m.Indices); ti += 3 {
			a, c, d := int32(m.Indices[ti]), int32(m.Indices[ti+1]), int32(m.Indices[ti+2])
			pvi = append(pvi, a, c, -(d + 1))
		}
		g.add(bn("PolygonVertexIndex").with(pIA(pvi)))

		if len(m.Norm) == len(m.Pos) {
			ln := bn("LayerElementNormal").with(pI(0))
			ln.add(bn("Version").with(pI(101)))
			ln.add(bn("Name").with(pS("")))
			ln.add(bn("MappingInformationType").with(pS("ByPolygonVertex")))
			ln.add(bn("ReferenceInformationType").with(pS("Direct")))
			ns := make([]float64, 0, len(m.Indices)*3)
			for ti := 0; ti+2 < len(m.Indices); ti += 3 {
				for k := 0; k < 3; k++ {
					n := m.Norm[m.Indices[ti+k]]
					ns = append(ns, float64(n[0]), float64(n[1]), float64(n[2]))
				}
			}
			ln.add(bn("Normals").with(pFA(ns)))
			g.add(ln)
		}

		if len(m.UV) == len(m.Pos) {
			lu := bn("LayerElementUV").with(pI(0))
			lu.add(bn("Version").with(pI(101)))
			lu.add(bn("Name").with(pS("UVMap")))
			lu.add(bn("MappingInformationType").with(pS("ByPolygonVertex")))
			lu.add(bn("ReferenceInformationType").with(pS("IndexToDirect")))
			uvs := make([]float64, 0, len(m.Indices)*2)
			for ti := 0; ti+2 < len(m.Indices); ti += 3 {
				for k := 0; k < 3; k++ {
					uv := m.UV[m.Indices[ti+k]]
					uvs = append(uvs, float64(uv[0]), 1-float64(uv[1]))
				}
			}
			lu.add(bn("UV").with(pFA(uvs)))
			idxs := make([]int32, 0, len(m.Indices))
			for i := range m.Indices {
				idxs = append(idxs, int32(i))
			}
			lu.add(bn("UVIndex").with(pIA(idxs)))
			g.add(lu)
		}

		layer := bn("Layer").with(pI(0))
		layer.add(bn("Version").with(pI(100)))
		if len(m.Norm) == len(m.Pos) {
			le := bn("LayerElement")
			le.add(bn("Type").with(pS("LayerElementNormal")))
			le.add(bn("TypedIndex").with(pI(0)))
			layer.add(le)
		}
		if len(m.UV) == len(m.Pos) {
			le := bn("LayerElement")
			le.add(bn("Type").with(pS("LayerElementUV")))
			le.add(bn("TypedIndex").with(pI(0)))
			layer.add(le)
		}
		g.add(layer)
		objects.add(g)
		countGeom++

		mo := bn("Model").with(pL(mid), pS(name+"\x00\x01"+"Model"), pS("Mesh"))
		mo.add(bn("Version").with(pI(232)))
		m70 := bn("Properties70")
		m70.add(bn("P").with(pS("Lcl Translation"), pS("Lcl Translation"), pS(""), pS("A"), bprop{tag: 'D', f: 0}, bprop{tag: 'D', f: 0}, bprop{tag: 'D', f: 0}))
		m70.add(prop70("RotationActive", "bool", "", pI(1)))
		m70.add(prop70("InheritType", "enum", "", pI(1)))
		m70.add(bn("P").with(pS("ScalingMax"), pS("Vector3D"), pS("Vector"), pS(""), bprop{tag: 'D', f: 0}, bprop{tag: 'D', f: 0}, bprop{tag: 'D', f: 0}))
		m70.add(prop70("DefaultAttributeIndex", "int", "Integer", pI(0)))
		mo.add(m70)
		mo.add(bn("Shading").with(pC(true)))
		mo.add(bn("Culling").with(pS("CullingOff")))
		objects.add(mo)
		countModel++
	}
	encodeBNode(&buf, objects)

	// Connections
	conns := bn("Connections")
	for i := range scene.Meshes {
		gid := int64(100000 + i*2)
		mid := int64(100001 + i*2)
		c1 := bn("C").with(pS("OO"), pL(gid), pL(mid))
		conns.add(c1)
		c2 := bn("C").with(pS("OO"), pL(mid), pL(0))
		conns.add(c2)
	}
	encodeBNode(&buf, conns)

	// Root null record
	buf.Write(make([]byte, 13))

	// FBX binary footer: the FBX SDK validates the file against it and refuses
	// to load the geometry without it.
	buf.Write(fbxFooterID)
	buf.Write(make([]byte, 4))
	if pad := 16 - buf.Len()%16; pad > 0 {
		buf.Write(make([]byte, pad))
	} else {
		buf.Write(make([]byte, 16))
	}
	binary.LittleEndian.PutUint32(v[:], 7400)
	buf.Write(v[:])
	buf.Write(make([]byte, 120))
	buf.Write(fbxFooterMagic)

	_ = countGeom
	_ = countModel
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return nil
}

var (
	fbxFooterID    = []byte{0xfa, 0xbc, 0xab, 0x09, 0xd0, 0xc8, 0xd4, 0x66, 0xb1, 0x76, 0xfb, 0x83, 0x1c, 0xf7, 0x26, 0x7e}
	fbxFooterMagic = []byte{0xf8, 0x5a, 0x8c, 0x6a, 0xde, 0xf5, 0xd9, 0x7e, 0xec, 0xe9, 0x0c, 0xe3, 0x75, 0x8f, 0x29, 0x0b}
)

func (n *bnode) with(props ...bprop) *bnode {
	n.props = append(n.props, props...)
	return n
}

func prop70(name, typ, label string, val bprop) *bnode {
	p := bn("P").with(pS(name), pS(typ), pS(label), pS(""), val)
	return p
}

func objectTypeDef(name string, count int) *bnode {
	ot := bn("ObjectType").with(pS(name))
	ot.add(bn("Count").with(pI(count)))
	return ot
}
