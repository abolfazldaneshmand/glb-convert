package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// USDA lexer
// ---------------------------------------------------------------------------

type usdTok struct {
	kind byte // 'w' word, 's' string, 'n' newline, 'p' punctuation
	text string
}

func lexUSDA(src string) ([]usdTok, error) {
	var out []usdTok
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			out = append(out, usdTok{kind: 'n', text: "\n"})
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"':
			j := i + 1
			var b strings.Builder
			closed := false
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					b.WriteByte(src[j+1])
					j += 2
					continue
				}
				if src[j] == '"' {
					closed = true
					j++
					break
				}
				b.WriteByte(src[j])
				j++
			}
			if !closed {
				return nil, errors.New("unterminated string in USDA")
			}
			out = append(out, usdTok{kind: 's', text: b.String()})
			i = j
		case c == '@':
			j := i + 1
			for j < len(src) && src[j] != '@' {
				j++
			}
			if j >= len(src) {
				return nil, errors.New("unterminated asset path in USDA")
			}
			out = append(out, usdTok{kind: 's', text: src[i+1 : j]})
			i = j + 1
		case strings.ContainsRune("()[]{}=,;:", rune(c)) && c != ':':
			// Colons are part of identifiers (primvars:st, xformOp:translate).
			out = append(out, usdTok{kind: 'p', text: string(c)})
			i++
		default:
			j := i
			for j < len(src) {
				cc := src[j]
				if cc == ' ' || cc == '\t' || cc == '\r' || cc == '\n' ||
					strings.ContainsRune("()[]{}=,;#\"", rune(cc)) {
					break
				}
				j++
			}
			out = append(out, usdTok{kind: 'w', text: src[i:j]})
			i = j
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// USDA parser
// ---------------------------------------------------------------------------

type usdValue = any

type usdAttr struct {
	Name          string
	Value         usdValue
	Interpolation string
}

type usdPrim struct {
	Name     string
	Type     string
	Attrs    map[string]usdAttr
	Children []*usdPrim
	order    []string
}

type usdParser struct {
	toks []usdTok
	pos  int
}

func (p *usdParser) skipNewlines() {
	for p.pos < len(p.toks) && p.toks[p.pos].kind == 'n' {
		p.pos++
	}
}

func (p *usdParser) peek() *usdTok {
	if p.pos >= len(p.toks) {
		return nil
	}
	return &p.toks[p.pos]
}

func (p *usdParser) next() *usdTok {
	if p.pos >= len(p.toks) {
		return nil
	}
	t := &p.toks[p.pos]
	p.pos++
	return t
}

func importUSD(path string) (*Scene, error) {
	data, err := readFileLimited(path)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(string(data), "PXR-USDC") {
		return nil, errors.New("binary USD (.usdc/.usdz) is not supported yet; export as .usda (ASCII) instead")
	}
	toks, err := lexUSDA(string(data))
	if err != nil {
		return nil, err
	}
	p := &usdParser{toks: toks}
	var prims []*usdPrim
	for {
		p.skipNewlines()
		t := p.peek()
		if t == nil {
			break
		}
		if t.kind == 'w' && (t.text == "def" || t.text == "over" || t.text == "class") {
			pr, err := p.parsePrim()
			if err != nil {
				return nil, err
			}
			if pr != nil {
				prims = append(prims, pr)
			}
			continue
		}
		p.skipStatement()
	}
	if len(prims) == 0 {
		return nil, errors.New("no prims found in USD file")
	}
	scene := &Scene{}
	for _, pr := range prims {
		collectUSDPrims(pr, matIdentity(), scene)
	}
	if len(scene.Meshes) == 0 {
		return nil, errors.New("USD contains no readable mesh prims")
	}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	return scene, nil
}

func (p *usdParser) parsePrim() (*usdPrim, error) {
	kw := p.next() // def/over/class
	_ = kw
	p.skipNewlines()
	pr := &usdPrim{Attrs: map[string]usdAttr{}}
	// optional type name
	if t := p.peek(); t != nil && t.kind == 'w' && t.text != "{" && t.text != "(" {
		pr.Type = t.text
		p.next()
	}
	p.skipNewlines()
	// optional prim name (string)
	if t := p.peek(); t != nil && t.kind == 's' {
		pr.Name = t.text
		p.next()
	}
	p.skipNewlines()
	// optional metadata block (...)
	if t := p.peek(); t != nil && t.kind == 'p' && t.text == "(" {
		p.skipBalanced("(", ")")
	}
	p.skipNewlines()
	t := p.peek()
	if t == nil || t.kind != 'p' || t.text != "{" {
		// prim without body: skip to end of line
		p.skipStatement()
		return pr, nil
	}
	p.next() // consume {
	for {
		p.skipNewlines()
		t := p.peek()
		if t == nil {
			return pr, nil
		}
		if t.kind == 'p' && t.text == "}" {
			p.next()
			return pr, nil
		}
		if t.kind == 'w' && (t.text == "def" || t.text == "over" || t.text == "class") {
			child, err := p.parsePrim()
			if err != nil {
				return nil, err
			}
			if child != nil {
				pr.Children = append(pr.Children, child)
			}
			continue
		}
		stmt, err := p.collectStatement()
		if err != nil {
			return nil, err
		}
		parseUSDAttribute(pr, stmt)
	}
}

func (p *usdParser) skipBalanced(open, close string) {
	depth := 0
	for p.pos < len(p.toks) {
		t := p.next()
		if t.kind == 'p' && t.text == open {
			depth++
		} else if t.kind == 'p' && t.text == close {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (p *usdParser) skipStatement() {
	_, _ = p.collectStatement()
}

// collectStatement gathers tokens of one statement, stopping at an
// un-nested newline or at the closing brace of the enclosing prim.
func (p *usdParser) collectStatement() ([]usdTok, error) {
	var out []usdTok
	depth := 0
	for {
		t := p.peek()
		if t == nil {
			break
		}
		if depth == 0 {
			if t.kind == 'n' {
				p.next()
				break
			}
			if t.kind == 'p' && t.text == "}" {
				break
			}
		}
		p.next()
		switch {
		case t.kind == 'p' && (t.text == "(" || t.text == "[" || t.text == "{"):
			depth++
		case t.kind == 'p' && (t.text == ")" || t.text == "]" || t.text == "}"):
			if depth > 0 {
				depth--
			}
		}
		if t.kind != 'n' {
			out = append(out, *t)
		}
	}
	return out, nil
}

func parseUSDAttribute(pr *usdPrim, stmt []usdTok) {
	eq := -1
	for i, t := range stmt {
		if t.kind == 'p' && t.text == "=" {
			eq = i
			break
		}
	}
	if eq < 1 {
		return
	}
	name := stmt[eq-1].text
	if name == "subdivisionScheme" {
		pr.Attrs[name] = usdAttr{Name: name, Value: valueFrom(stmt[eq+1:])}
		return
	}
	val := parseUSDValue(stmt[eq+1:])
	attr := usdAttr{Name: name, Value: val}
	// leftover metadata, e.g. ( interpolation = "faceVarying" )
	for i := eq + 2; i+2 < len(stmt); i++ {
		if stmt[i].text == "interpolation" && stmt[i+1].kind == 'p' && stmt[i+1].text == "=" {
			attr.Interpolation = stmt[i+2].text
		}
	}
	pr.Attrs[name] = attr
	if _, exists := pr.Attrs["__order_"+name]; !exists {
		pr.Attrs["__order_"+name] = usdAttr{}
		pr.order = append(pr.order, name)
	}
}

func valueFrom(toks []usdTok) usdValue {
	if len(toks) == 0 {
		return nil
	}
	if toks[0].kind == 's' {
		return toks[0].text
	}
	if toks[0].kind == 'p' && toks[0].text == "[" {
		return []string{}
	}
	if toks[0].kind == 'p' && toks[0].text == "(" {
		v, _ := parseUSDValue(toks), 0
		_ = v
	}
	return toks[0].text
}

// parseUSDValue parses one value (scalar, tuple or list) from a token slice.
func parseUSDValue(toks []usdTok) usdValue {
	v, _, _ := parseUSDValueAt(toks, 0)
	return v
}

func parseUSDValueAt(toks []usdTok, pos int) (usdValue, int, error) {
	if pos >= len(toks) {
		return nil, pos, nil
	}
	t := toks[pos]
	if t.kind == 'p' && t.text == "[" {
		pos++
		var out []usdValue
		for pos < len(toks) {
			if toks[pos].kind == 'p' && toks[pos].text == "]" {
				return out, pos + 1, nil
			}
			if toks[pos].kind == 'p' && toks[pos].text == "," {
				pos++
				continue
			}
			v, np, err := parseUSDValueAt(toks, pos)
			if err != nil {
				return nil, pos, err
			}
			out = append(out, v)
			pos = np
		}
		return out, pos, nil
	}
	if t.kind == 'p' && t.text == "(" {
		pos++
		var out []usdValue
		for pos < len(toks) {
			if toks[pos].kind == 'p' && toks[pos].text == ")" {
				return out, pos + 1, nil
			}
			if toks[pos].kind == 'p' && toks[pos].text == "," {
				pos++
				continue
			}
			v, np, err := parseUSDValueAt(toks, pos)
			if err != nil {
				return nil, pos, err
			}
			out = append(out, v)
			pos = np
		}
		return out, pos, nil
	}
	if t.kind == 's' {
		return t.text, pos + 1, nil
	}
	// Numbers and bare identifiers. Strip common suffixes like "cm".
	s := t.text
	num := s
	for _, suf := range []string{"cm", "mm", "m", "deg", "rad"} {
		if strings.HasSuffix(num, suf) {
			if _, err := strconv.ParseFloat(strings.TrimSuffix(num, suf), 64); err == nil {
				num = strings.TrimSuffix(num, suf)
				break
			}
		}
	}
	if f, err := strconv.ParseFloat(num, 64); err == nil {
		return f, pos + 1, nil
	}
	return t.text, pos + 1, nil
}

func usdAsFloats(v usdValue) []float64 {
	var out []float64
	var walk func(usdValue)
	walk = func(v usdValue) {
		switch x := v.(type) {
		case float64:
			out = append(out, x)
		case string:
			if f, err := strconv.ParseFloat(x, 64); err == nil {
				out = append(out, f)
			}
		case []usdValue:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

func usdAsStrings(v usdValue) []string {
	if arr, ok := v.([]usdValue); ok {
		out := make([]string, 0, len(arr))
		for _, e := range arr {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	if s, ok := v.(string); ok {
		return []string{s}
	}
	return nil
}

func collectUSDPrims(pr *usdPrim, parent mat4, scene *Scene) {
	local := parent
	if pr.Type == "Xform" || hasXformOps(pr) {
		if xf, ok := usdLocalTransform(pr); ok {
			local = matMul(parent, xf)
		}
	}
	if pr.Type == "Mesh" {
		if m, err := usdMeshToMesh(pr); err == nil && m != nil && len(m.Indices) > 0 {
			applyMeshTransform(m, local)
			scene.Add(m)
		}
	}
	for _, ch := range pr.Children {
		collectUSDPrims(ch, local, scene)
	}
}

func hasXformOps(pr *usdPrim) bool {
	for name := range pr.Attrs {
		if strings.HasPrefix(name, "xformOp:") {
			return true
		}
	}
	return false
}

func usdLocalTransform(pr *usdPrim) (mat4, bool) {
	order := []string{}
	if a, ok := pr.Attrs["xformOpOrder"]; ok {
		order = usdAsStrings(a.Value)
	}
	if len(order) == 0 {
		for _, name := range pr.order {
			if strings.HasPrefix(name, "xformOp:") {
				order = append(order, name)
			}
		}
	}
	m := matIdentity()
	found := false
	for _, op := range order {
		name := strings.TrimPrefix(op, "xformOp:") // xformOpOrder stores xformOp:translate etc.
		if !strings.HasPrefix(op, "xformOp:") {
			continue
		}
		a, ok := pr.Attrs[op]
		if !ok {
			continue
		}
		f := usdAsFloats(a.Value)
		switch name {
		case "transform":
			if len(f) == 16 {
				var um mat4
				for r := 0; r < 4; r++ {
					for c := 0; c < 4; c++ {
						um[c*4+r] = f[r*4+c]
					}
				}
				m = matMul(m, um)
				found = true
			}
		case "translate":
			if len(f) >= 3 {
				t := matIdentity()
				t[12], t[13], t[14] = f[0], f[1], f[2]
				m = matMul(m, t)
				found = true
			}
		case "scale":
			if len(f) >= 3 {
				s := matIdentity()
				s[0], s[5], s[10] = f[0], f[1], f[2]
				m = matMul(m, s)
				found = true
			}
		case "rotateX":
			if len(f) >= 1 {
				m = matMul(m, rotX(f[0]*math.Pi/180))
				found = true
			}
		case "rotateY":
			if len(f) >= 1 {
				m = matMul(m, rotY(f[0]*math.Pi/180))
				found = true
			}
		case "rotateZ":
			if len(f) >= 1 {
				m = matMul(m, rotZ(f[0]*math.Pi/180))
				found = true
			}
		case "rotateXYZ":
			if len(f) >= 3 {
				r := matMul(rotZ(f[2]*math.Pi/180), matMul(rotY(f[1]*math.Pi/180), rotX(f[0]*math.Pi/180)))
				m = matMul(m, r)
				found = true
			}
		case "orient":
			if len(f) == 4 { // (real, i, j, k)
				w, x, y, z := f[0], f[1], f[2], f[3]
				q := matFromTRS([3]float64{}, [4]float64{x, y, z, w}, [3]float64{1, 1, 1}, false, true, false)
				m = matMul(m, q)
				found = true
			}
		}
	}
	return m, found
}

func usdMeshToMesh(pr *usdPrim) (*Mesh, error) {
	ptsAttr, ok := pr.Attrs["points"]
	if !ok {
		return nil, errors.New("mesh has no points")
	}
	pf := usdAsFloats(ptsAttr.Value)
	if len(pf)%3 != 0 || len(pf) == 0 {
		return nil, errors.New("USD mesh points are malformed")
	}
	nPts := len(pf) / 3
	countsAttr, ok1 := pr.Attrs["faceVertexCounts"]
	idxAttr, ok2 := pr.Attrs["faceVertexIndices"]
	if !ok1 || !ok2 {
		return nil, errors.New("mesh has no faceVertexCounts/faceVertexIndices")
	}
	counts := usdAsFloats(countsAttr.Value)
	faces := usdAsFloats(idxAttr.Value)
	if len(faces) != len(counts) && len(faces) == 0 {
		return nil, errors.New("empty face indices")
	}

	// Corner descriptor per polygon corner.
	type corner struct {
		vi    int
		order int
	}
	var polys [][]corner
	var flat []corner
	curPos := 0
	for _, c := range counts {
		n := int(c)
		if n < 0 || curPos+n > len(faces) {
			return nil, errors.New("faceVertexCounts out of range")
		}
		var poly []corner
		for k := 0; k < n; k++ {
			vi := int(faces[curPos])
			if vi < 0 || vi >= nPts {
				return nil, fmt.Errorf("face vertex index %d out of range", vi)
			}
			cn := corner{vi: vi, order: len(flat)}
			poly = append(poly, cn)
			flat = append(flat, cn)
			curPos++
		}
		polys = append(polys, poly)
	}

	normAttr, hasNorm := pr.Attrs["normals"]
	var normals []float64
	normInterp := "vertex"
	if hasNorm {
		normals = usdAsFloats(normAttr.Value)
		if normAttr.Interpolation != "" {
			normInterp = normAttr.Interpolation
		}
	}
	if len(normals) < 3 {
		hasNorm = false
	}
	var uvAttr usdAttr
	hasUV := false
	for _, name := range []string{"primvars:st", "primvars:UVMap", "primvars:uv", "st"} {
		if a, ok := pr.Attrs[name]; ok {
			uvAttr = a
			hasUV = true
			break
		}
	}
	var uvs []float64
	uvInterp := "vertex"
	if hasUV {
		uvs = usdAsFloats(uvAttr.Value)
		if uvAttr.Interpolation != "" {
			uvInterp = uvAttr.Interpolation
		}
		if len(uvs) < 2 {
			hasUV = false
		}
	}

	normalAt := func(c corner, polyIdx, polyCorner int) ([3]float32, bool) {
		if !hasNorm {
			return [3]float32{}, false
		}
		nIdx := -1
		switch normInterp {
		case "faceVarying":
			nIdx = c.order
		case "vertex":
			nIdx = c.vi
		case "uniform":
			nIdx = polyIdx
		case "varying":
			nIdx = c.vi
		default:
			nIdx = c.vi
			if normInterp == "faceVarying" {
				nIdx = c.order
			}
		}
		if (nIdx+1)*3 > len(normals) {
			if normInterp == "vertex" {
				return [3]float32{}, false
			}
			nIdx = c.order
			if (nIdx+1)*3 > len(normals) {
				return [3]float32{}, false
			}
		}
		return [3]float32{float32(normals[nIdx*3]), float32(normals[nIdx*3+1]), float32(normals[nIdx*3+2])}, true
	}
	uvAt := func(c corner, polyIdx int) (float32, float32, bool) {
		if !hasUV {
			return 0, 0, false
		}
		uIdx := -1
		switch uvInterp {
		case "faceVarying":
			uIdx = c.order
		case "vertex":
			uIdx = c.vi
		case "uniform":
			uIdx = polyIdx
		default:
			uIdx = c.vi
		}
		if (uIdx+1)*2 > len(uvs) {
			return 0, 0, false
		}
		return float32(uvs[uIdx*2]), float32(uvs[uIdx*2+1]), true
	}

	m := &Mesh{Name: pr.Name}
	keyMap := map[string]uint32{}
	anyNorm, anyUV := false, false
	// keep arrays aligned: pre-create slices sized 0 and append in lockstep
	addVertex := func(c corner, polyIdx, polyCorner int) uint32 {
		n, nok := normalAt(c, polyIdx, polyCorner)
		u, v, uok := uvAt(c, polyIdx)
		key := fmt.Sprintf("%d|%d|%d", c.vi, boolKey(nok), boolKey(uok))
		if nok {
			key += fmt.Sprintf("|%d|%d|%d", int32(n[0]*1e4), int32(n[1]*1e4), int32(n[2]*1e4))
		}
		if uok {
			key += fmt.Sprintf("|%d|%d", int32(u*1e4), int32(v*1e4))
		}
		if idx, ok := keyMap[key]; ok {
			return idx
		}
		m.Pos = append(m.Pos, [3]float32{float32(pf[c.vi*3]), float32(pf[c.vi*3+1]), float32(pf[c.vi*3+2])})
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
		first := addVertex(poly[0], polyIdx, 0)
		prev := addVertex(poly[1], polyIdx, 1)
		for i := 2; i < len(poly); i++ {
			cur := addVertex(poly[i], polyIdx, i)
			m.Indices = append(m.Indices, first, prev, cur)
			prev = cur
		}
	}
	if len(m.Indices) == 0 {
		return nil, errors.New("USD mesh has no triangles")
	}
	if !anyNorm {
		m.Norm = nil
	}
	if !anyUV {
		m.UV = nil
	}
	return m, nil
}
