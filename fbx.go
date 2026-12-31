package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// FBX node tree (shared between the binary and ASCII readers)
// ---------------------------------------------------------------------------

type fbxProp struct {
	kind byte // one of "YCIFDLfdlilbSR"
	num  float64
	i    int64
	s    string
	f    []float64
	iv   []int64
}

type fbxNode struct {
	Name     string
	Props    []fbxProp
	Children []*fbxNode
}

func (n *fbxNode) child(name string) *fbxNode {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (n *fbxNode) str(i int) string {
	if n == nil || i >= len(n.Props) {
		return ""
	}
	return n.Props[i].s
}

func (n *fbxNode) intVal(i int) int64 {
	if n == nil || i >= len(n.Props) {
		return 0
	}
	p := n.Props[i]
	if p.kind == 'S' {
		v, _ := strconv.ParseInt(p.s, 10, 64)
		return v
	}
	if p.kind == 'D' || p.kind == 'F' {
		return int64(p.num)
	}
	return p.i
}

func parseFloatList(s string) []float64 {
	parts := strings.Split(s, ",")
	out := make([]float64, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return out
		}
		out = append(out, v)
	}
	return out
}

func collectFloats(props []fbxProp) []float64 {
	var out []float64
	for _, p := range props {
		switch {
		case len(p.f) > 0:
			out = append(out, p.f...)
		case len(p.iv) > 0:
			for _, v := range p.iv {
				out = append(out, float64(v))
			}
		case p.kind == 'S':
			out = append(out, parseFloatList(p.s)...)
		default:
			out = append(out, p.num)
		}
	}
	return out
}

func collectInts(props []fbxProp) []int64 {
	var out []int64
	for _, p := range props {
		switch {
		case len(p.iv) > 0:
			out = append(out, p.iv...)
		case len(p.f) > 0:
			for _, v := range p.f {
				out = append(out, int64(v))
			}
		case p.kind == 'S':
			for _, part := range strings.Split(p.s, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				if v, err := strconv.ParseInt(part, 10, 64); err == nil {
					out = append(out, v)
					continue
				}
				if f, err := strconv.ParseFloat(part, 64); err == nil {
					out = append(out, int64(f))
				}
			}
		default:
			out = append(out, p.i)
		}
	}
	return out
}

func (n *fbxNode) floats() []float64 {
	if n == nil {
		return nil
	}
	if a := n.child("a"); a != nil && len(a.Props) > 0 {
		return collectFloats(a.Props)
	}
	return collectFloats(n.Props)
}

func (n *fbxNode) ints() []int64 {
	if n == nil {
		return nil
	}
	if a := n.child("a"); a != nil && len(a.Props) > 0 {
		return collectInts(a.Props)
	}
	return collectInts(n.Props)
}

// ---------------------------------------------------------------------------
// Binary FBX
// ---------------------------------------------------------------------------

var fbxMagic = []byte("Kaydara FBX Binary  \x00\x1a\x00")

func parseFBXBinary(data []byte) ([]*fbxNode, error) {
	if len(data) < 27 || !bytes.HasPrefix(data, fbxMagic) {
		return nil, errors.New("not a binary FBX file")
	}
	version := binary.LittleEndian.Uint32(data[23:27])
	off := 27
	var nodes []*fbxNode
	for off+8 <= len(data) {
		n, next, err := readFBXNode(data, off, version)
		if err != nil {
			return nil, err
		}
		off = next
		if n == nil {
			break
		}
		nodes = append(nodes, n)
	}
	return nodes, nil
}

func readFBXNode(data []byte, off int, version uint32) (*fbxNode, int, error) {
	wide := version >= 7500
	var endOffset, numProps, propLen uint64
	if wide {
		if off+25 > len(data) {
			return nil, off, io.ErrUnexpectedEOF
		}
		endOffset = binary.LittleEndian.Uint64(data[off:])
		numProps = binary.LittleEndian.Uint64(data[off+8:])
		propLen = binary.LittleEndian.Uint64(data[off+16:])
		off += 24
	} else {
		if off+13 > len(data) {
			return nil, off, io.ErrUnexpectedEOF
		}
		endOffset = uint64(binary.LittleEndian.Uint32(data[off:]))
		numProps = uint64(binary.LittleEndian.Uint32(data[off+4:]))
		propLen = uint64(binary.LittleEndian.Uint32(data[off+8:]))
		off += 12
	}
	nameLen := int(data[off])
	off++
	if endOffset == 0 {
		return nil, off, nil
	}
	if off+nameLen > len(data) {
		return nil, off, io.ErrUnexpectedEOF
	}
	name := string(data[off : off+nameLen])
	off += nameLen
	propStart := off
	propEnd := propStart + int(propLen)
	if propEnd > len(data) || propEnd > int(endOffset) {
		return nil, off, fmt.Errorf("corrupt FBX node properties: %s at %d (propLen %d, end %d)", name, propStart, propLen, endOffset)
	}
	n := &fbxNode{Name: name}
	pos := propStart
	for p := uint64(0); p < numProps; p++ {
		prop, next, err := readFBXProp(data, pos)
		if err != nil {
			return nil, off, err
		}
		pos = next
		n.Props = append(n.Props, prop)
	}
	off = propEnd
	for uint64(off) < endOffset {
		child, next, err := readFBXNode(data, off, version)
		if err != nil {
			return nil, off, err
		}
		off = next
		if child == nil {
			continue
		}
		n.Children = append(n.Children, child)
	}
	return n, int(endOffset), nil
}

func readFBXProp(data []byte, pos int) (fbxProp, int, error) {
	if pos >= len(data) {
		return fbxProp{}, pos, io.ErrUnexpectedEOF
	}
	kind := data[pos]
	pos++
	var p fbxProp
	p.kind = kind
	need := func(n int) error {
		if pos+n > len(data) {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	switch kind {
	case 'Y':
		if err := need(2); err != nil {
			return p, pos, err
		}
		p.i = int64(int16(binary.LittleEndian.Uint16(data[pos:])))
		p.num = float64(p.i)
		pos += 2
	case 'C':
		if err := need(1); err != nil {
			return p, pos, err
		}
		p.i = int64(data[pos])
		p.num = float64(p.i)
		pos++
	case 'I':
		if err := need(4); err != nil {
			return p, pos, err
		}
		p.i = int64(int32(binary.LittleEndian.Uint32(data[pos:])))
		p.num = float64(p.i)
		pos += 4
	case 'F':
		if err := need(4); err != nil {
			return p, pos, err
		}
		p.num = float64(math.Float32frombits(binary.LittleEndian.Uint32(data[pos:])))
		p.i = int64(p.num)
		pos += 4
	case 'D':
		if err := need(8); err != nil {
			return p, pos, err
		}
		p.num = math.Float64frombits(binary.LittleEndian.Uint64(data[pos:]))
		p.i = int64(p.num)
		pos += 8
	case 'L':
		if err := need(8); err != nil {
			return p, pos, err
		}
		p.i = int64(binary.LittleEndian.Uint64(data[pos:]))
		p.num = float64(p.i)
		pos += 8
	case 'S', 'R':
		if err := need(4); err != nil {
			return p, pos, err
		}
		n := int(binary.LittleEndian.Uint32(data[pos:]))
		pos += 4
		if err := need(n); err != nil {
			return p, pos, err
		}
		if kind == 'S' {
			p.s = string(data[pos : pos+n])
		}
		pos += n
	case 'f', 'd', 'l', 'i', 'b':
		if err := need(12); err != nil {
			return p, pos, err
		}
		n := int(binary.LittleEndian.Uint32(data[pos:]))
		encoding := binary.LittleEndian.Uint32(data[pos+4:])
		compLen := int(binary.LittleEndian.Uint32(data[pos+8:]))
		pos += 12
		if err := need(compLen); err != nil {
			return p, pos, err
		}
		raw := data[pos : pos+compLen]
		pos += compLen
		if encoding == 1 {
			zr, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				return p, pos, fmt.Errorf("fbx array inflate: %w", err)
			}
			dec, err := io.ReadAll(zr)
			zr.Close()
			if err != nil {
				return p, pos, fmt.Errorf("fbx array inflate: %w", err)
			}
			raw = dec
		}
		if err := decodeFBXArray(kind, n, raw, &p); err != nil {
			return p, pos, err
		}
	default:
		return p, pos, fmt.Errorf("fbx: unknown property type %q", string(kind))
	}
	return p, pos, nil
}

func decodeFBXArray(kind byte, n int, raw []byte, p *fbxProp) error {
	switch kind {
	case 'f':
		if len(raw) < n*4 {
			return errors.New("fbx float array truncated")
		}
		p.f = make([]float64, n)
		for i := 0; i < n; i++ {
			p.f[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:])))
		}
	case 'd':
		if len(raw) < n*8 {
			return errors.New("fbx double array truncated")
		}
		p.f = make([]float64, n)
		for i := 0; i < n; i++ {
			p.f[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8:]))
		}
	case 'l':
		if len(raw) < n*8 {
			return errors.New("fbx int64 array truncated")
		}
		p.iv = make([]int64, n)
		for i := 0; i < n; i++ {
			p.iv[i] = int64(binary.LittleEndian.Uint64(raw[i*8:]))
		}
	case 'i':
		if len(raw) < n*4 {
			return errors.New("fbx int32 array truncated")
		}
		p.iv = make([]int64, n)
		for i := 0; i < n; i++ {
			p.iv[i] = int64(int32(binary.LittleEndian.Uint32(raw[i*4:])))
		}
	case 'b':
		if len(raw) < n {
			return errors.New("fbx bool array truncated")
		}
		p.iv = make([]int64, n)
		for i := 0; i < n; i++ {
			p.iv[i] = int64(raw[i])
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// ASCII FBX
// ---------------------------------------------------------------------------

func parseFBXASCII(text string) ([]*fbxNode, error) {
	root := &fbxNode{Name: "ROOT"}
	stack := []*fbxNode{root}
	lines := strings.Split(text, "\n")
	for _, rawLine := range lines {
		line := stripFBXComment(rawLine)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ";") {
			continue
		}
		open := strings.HasSuffix(line, "{")
		if open {
			line = strings.TrimSpace(strings.TrimSuffix(line, "{"))
		}
		if strings.HasPrefix(line, "}") {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		node, err := parseFBXLineNode(line)
		if err != nil {
			return nil, err
		}
		parent := stack[len(stack)-1]
		parent.Children = append(parent.Children, node)
		if open {
			stack = append(stack, node)
		}
	}
	return root.Children, nil
}

func stripFBXComment(line string) string {
	inStr := false
	for i := 0; i < len(line); i++ {
		if line[i] == '"' {
			inStr = !inStr
		}
		if line[i] == ';' && !inStr {
			return line[:i]
		}
	}
	return line
}

func parseFBXLineNode(line string) (*fbxNode, error) {
	colon := strings.IndexByte(line, ':')
	if colon < 0 {
		return &fbxNode{Name: strings.TrimSpace(line)}, nil
	}
	name := strings.TrimSpace(line[:colon])
	rest := strings.TrimSpace(line[colon+1:])
	n := &fbxNode{Name: name}
	if rest == "" {
		return n, nil
	}
	for _, part := range splitTopLevel(rest, ',') {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n.Props = append(n.Props, parseFBXScalar(part))
	}
	return n, nil
}

func splitTopLevel(s string, sep byte) []string {
	var out []string
	start := 0
	inStr := false
	for i := 0; i < len(s); i++ {
		if s[i] == '"' {
			inStr = !inStr
		}
		if s[i] == sep && !inStr {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func parseFBXScalar(s string) fbxProp {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) && len(s) >= 2 {
		return fbxProp{kind: 'S', s: strings.ReplaceAll(s[1:len(s)-1], `\"`, `"`)}
	}
	if strings.HasPrefix(s, "*") {
		return fbxProp{kind: 'S', s: s}
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return fbxProp{kind: 'L', i: i, num: float64(i)}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return fbxProp{kind: 'D', num: f, i: int64(f)}
	}
	return fbxProp{kind: 'S', s: s}
}

// ---------------------------------------------------------------------------
// FBX scene extraction
// ---------------------------------------------------------------------------

func importFBX(path string) (*Scene, error) {
	data, err := readFileLimited(path)
	if err != nil {
		return nil, err
	}
	var roots []*fbxNode
	if bytes.HasPrefix(data, fbxMagic) {
		roots, err = parseFBXBinary(data)
	} else {
		roots, err = parseFBXASCII(string(data))
	}
	if err != nil {
		return nil, fmt.Errorf("parse FBX: %w", err)
	}
	root := &fbxNode{Name: "ROOT", Children: roots}
	objects := root.child("Objects")
	if objects == nil {
		return nil, errors.New("FBX has no Objects section")
	}

	type geom struct {
		node *fbxNode
		id   int64
		name string
	}
	geoms := map[int64]*geom{}
	models := map[int64]*fbxNode{}
	var geomOrder []int64
	for _, o := range objects.Children {
		switch o.Name {
		case "Geometry":
			g := &geom{node: o, id: o.intVal(0), name: stripFBXName(o.str(1))}
			geoms[g.id] = g
			geomOrder = append(geomOrder, g.id)
		case "Model":
			models[o.intVal(0)] = o
		}
	}
	if len(geoms) == 0 {
		return nil, errors.New("FBX contains no geometry")
	}

	conns := root.child("Connections")
	geoParent := map[int64]int64{}
	modelParent := map[int64]int64{}
	if conns != nil {
		for _, c := range conns.Children {
			if c.Name != "C" || len(c.Props) < 3 || c.str(0) != "OO" {
				continue
			}
			child, parent := c.intVal(1), c.intVal(2)
			if _, isGeo := geoms[child]; isGeo {
				geoParent[child] = parent
			} else if _, isModel := models[child]; isModel {
				modelParent[child] = parent
			}
		}
	}

	unit := 0.01
	if gs := root.child("GlobalSettings"); gs != nil {
		if p70 := gs.child("Properties70"); p70 != nil {
			for _, p := range p70.Children {
				if p.Name == "P" && p.str(0) == "UnitScaleFactor" && len(p.Props) > 4 {
					unit = 0.01 * p.Props[len(p.Props)-1].num
				}
			}
		}
	}
	unitMat := matIdentity()
	unitMat[0], unitMat[5], unitMat[10] = unit, unit, unit

	worldCache := map[int64]mat4{}
	var modelWorld func(id int64, depth int) mat4
	modelWorld = func(id int64, depth int) mat4 {
		if m, ok := worldCache[id]; ok {
			return m
		}
		if depth > 256 {
			return matIdentity()
		}
		node := models[id]
		if node == nil {
			return unitMat
		}
		local := fbxModelLocal(node)
		parent := modelParent[id]
		var world mat4
		if parent != 0 && models[parent] != nil {
			world = matMul(modelWorld(parent, depth+1), local)
		} else {
			world = matMul(unitMat, local)
		}
		worldCache[id] = world
		return world
	}

	scene := &Scene{}
	for _, gid := range geomOrder {
		g := geoms[gid]
		mesh, err := fbxGeometryToMesh(g.node, g.name)
		if err != nil {
			return nil, fmt.Errorf("geometry %q: %w", g.name, err)
		}
		world := unitMat
		if mid, ok := geoParent[gid]; ok {
			if models[mid] != nil {
				world = modelWorld(mid, 0)
			}
		}
		applyMeshTransform(mesh, world)
		if modelName := fbxObjectName(models[geoParent[gid]]); modelName != "" {
			mesh.Name = modelName
		}
		if len(mesh.Indices) > 0 {
			scene.Add(mesh)
		}
	}
	if len(scene.Meshes) == 0 {
		return nil, errors.New("FBX contains no polygon meshes")
	}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	return scene, nil
}

func stripFBXName(s string) string {
	if i := strings.LastIndex(s, "::"); i >= 0 {
		return s[i+2:]
	}
	if i := strings.Index(s, "\x00\x01"); i >= 0 {
		return s[:i]
	}
	return s
}

func fbxObjectName(n *fbxNode) string {
	if n == nil {
		return ""
	}
	return stripFBXName(n.str(1))
}

func fbxModelLocal(n *fbxNode) mat4 {
	t := [3]float64{}
	r := [3]float64{}
	s := [3]float64{1, 1, 1}
	if p70 := n.child("Properties70"); p70 != nil {
		for _, p := range p70.Children {
			if p.Name != "P" || len(p.Props) < 7 {
				continue
			}
			vals := [3]float64{}
			for i := 0; i < 3; i++ {
				vals[i] = p.Props[4+i].num
			}
			switch p.str(0) {
			case "Lcl Translation":
				t = vals
			case "Lcl Rotation":
				r = vals
			case "Lcl Scaling":
				s = vals
			}
		}
	}
	// FBX default rotation order is XYZ: apply X, then Y, then Z.
	rx := rotX(r[0] * math.Pi / 180)
	ry := rotY(r[1] * math.Pi / 180)
	rz := rotZ(r[2] * math.Pi / 180)
	rot := matMul(rz, matMul(ry, rx))
	scale := matIdentity()
	scale[0], scale[5], scale[10] = s[0], s[1], s[2]
	trans := matIdentity()
	trans[12], trans[13], trans[14] = t[0], t[1], t[2]
	return matMul(trans, matMul(rot, scale))
}

func rotX(rad float64) mat4 {
	c, s := math.Cos(rad), math.Sin(rad)
	return mat4{1, 0, 0, 0, 0, c, s, 0, 0, -s, c, 0, 0, 0, 0, 1}
}

func rotY(rad float64) mat4 {
	c, s := math.Cos(rad), math.Sin(rad)
	return mat4{c, 0, -s, 0, 0, 1, 0, 0, s, 0, c, 0, 0, 0, 0, 1}
}

func rotZ(rad float64) mat4 {
	c, s := math.Cos(rad), math.Sin(rad)
	return mat4{c, s, 0, 0, -s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func applyMeshTransform(m *Mesh, world mat4) {
	nm := normalMatrix(world)
	for i, p := range m.Pos {
		v := world.point([3]float64{float64(p[0]), float64(p[1]), float64(p[2])})
		m.Pos[i] = [3]float32{float32(v[0]), float32(v[1]), float32(v[2])}
	}
	for i, n := range m.Norm {
		v := normalize(applyNormal(nm, [3]float64{float64(n[0]), float64(n[1]), float64(n[2])}))
		m.Norm[i] = [3]float32{float32(v[0]), float32(v[1]), float32(v[2])}
	}
}

func fbxGeometryToMesh(g *fbxNode, name string) (*Mesh, error) {
	vNode := g.child("Vertices")
	pvNode := g.child("PolygonVertexIndex")
	if vNode == nil || pvNode == nil {
		return nil, errors.New("missing Vertices or PolygonVertexIndex")
	}
	vf := vNode.floats()
	pi := pvNode.ints()
	if len(vf)%3 != 0 {
		return nil, errors.New("Vertices length is not a multiple of 3")
	}
	cpCount := len(vf) / 3

	// Collect polygons and per-corner arrays.
	type corner struct {
		cp    int
		order int // index in the flattened corner list
	}
	var polys [][]corner
	var flat []corner
	var cur []corner
	for _, raw := range pi {
		idx := int(raw)
		last := false
		if idx < 0 {
			idx = -idx - 1
			last = true
		}
		if idx < 0 || idx >= cpCount {
			return nil, fmt.Errorf("polygon index %d out of range (%d control points)", idx, cpCount)
		}
		c := corner{cp: idx, order: len(flat)}
		cur = append(cur, c)
		flat = append(flat, c)
		if last {
			polys = append(polys, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		polys = append(polys, cur)
	}

	ln := g.child("LayerElementNormal")
	var normals []float64
	var normMap, normRef string
	var normIndex []int64
	if ln != nil {
		normals = ln.child("Normals").floats()
		normMap = ln.child("MappingInformationType").str(0)
		normRef = ln.child("ReferenceInformationType").str(0)
		normIndex = ln.child("NormalsIndex").ints()
		if len(normIndex) == 0 {
			normIndex = ln.child("NormalIndex").ints()
		}
	}
	lu := g.child("LayerElementUV")
	var uvs []float64
	var uvMap, uvRef string
	var uvIndex []int64
	if lu != nil {
		uvs = lu.child("UV").floats()
		uvMap = lu.child("MappingInformationType").str(0)
		uvRef = lu.child("ReferenceInformationType").str(0)
		uvIndex = lu.child("UVIndex").ints()
		if len(uvIndex) == 0 {
			uvIndex = lu.child("UVIndices").ints()
		}
	}

	normAt := func(c corner, polyIdx, polyCorner int) ([3]float32, bool) {
		if len(normals) < 3 {
			return [3]float32{}, false
		}
		ni := -1
		mapIdx := c.order
		switch normMap {
		case "ByVertice", "ByVertices", "ByControlPoint":
			mapIdx = c.cp
		case "ByPolygon":
			mapIdx = polyIdx
		case "ByPolygonVertex":
			mapIdx = c.order
		}
		if normRef == "IndexToDirect" || normRef == "Index" {
			if mapIdx < len(normIndex) {
				ni = int(normIndex[mapIdx])
			}
		} else {
			ni = mapIdx
		}
		if ni < 0 || (ni+1)*3 > len(normals) {
			return [3]float32{}, false
		}
		return [3]float32{float32(normals[ni*3]), float32(normals[ni*3+1]), float32(normals[ni*3+2])}, true
	}
	uvAt := func(c corner) (float32, float32, bool) {
		if len(uvs) < 2 {
			return 0, 0, false
		}
		ui := -1
		mapIdx := c.order
		if uvMap == "ByVertice" || uvMap == "ByVertices" || uvMap == "ByControlPoint" {
			mapIdx = c.cp
		}
		if uvRef == "IndexToDirect" || uvRef == "Index" {
			if mapIdx < len(uvIndex) {
				ui = int(uvIndex[mapIdx])
			}
		} else {
			ui = mapIdx
		}
		if ui < 0 || (ui+1)*2 > len(uvs) {
			return 0, 0, false
		}
		return float32(uvs[ui*2]), float32(uvs[ui*2+1]), true
	}

	m := &Mesh{Name: name}
	keyMap := map[string]uint32{}
	hasNorm, hasUV := len(normals) >= 3, len(uvs) >= 2
	anyNorm, anyUV := false, false

	addVertex := func(c corner, polyIdx, polyCorner int) uint32 {
		n, nok := normAt(c, polyIdx, polyCorner)
		u, v, uok := uvAt(c)
		key := fmt.Sprintf("%d|%d|%d", c.cp, boolKey(nok), boolKey(uok))
		if nok {
			key += fmt.Sprintf("|%d|%d|%d", int32(n[0]*1e4), int32(n[1]*1e4), int32(n[2]*1e4))
		}
		if uok {
			key += fmt.Sprintf("|%d|%d", int32(u*1e4), int32(v*1e4))
		}
		if idx, ok := keyMap[key]; ok {
			return idx
		}
		m.Pos = append(m.Pos, [3]float32{float32(vf[c.cp*3]), float32(vf[c.cp*3+1]), float32(vf[c.cp*3+2])})
		if hasNorm {
			if nok {
				anyNorm = true
			}
			m.Norm = append(m.Norm, n)
		}
		if hasUV {
			if uok {
				anyUV = true
			}
			m.UV = append(m.UV, [2]float32{u, v})
		}
		idx := uint32(len(m.Pos) - 1)
		keyMap[key] = idx
		return idx
	}

	for polyIdx, poly := range polys {
		if len(poly) < 3 {
			continue
		}
		// Skip degenerate polygons.
		first := addVertex(poly[0], polyIdx, 0)
		prev := addVertex(poly[1], polyIdx, 1)
		for i := 2; i < len(poly); i++ {
			curIdx := addVertex(poly[i], polyIdx, i)
			m.Indices = append(m.Indices, first, prev, curIdx)
			prev = curIdx
		}
	}
	if len(m.Indices) == 0 {
		return nil, errors.New("FBX geometry has no polygons")
	}
	if !anyNorm {
		m.Norm = nil
	}
	if !anyUV {
		m.UV = nil
	}
	return m, nil
}
