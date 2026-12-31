package main

import (
	"fmt"
	"math"
)

type Mesh struct {
	Name    string
	Pos     [][3]float32
	Norm    [][3]float32
	UV      [][2]float32
	Indices []uint32
}

func (m *Mesh) TriangleCount() int { return len(m.Indices) / 3 }

type Scene struct {
	Meshes []*Mesh
}

func (s *Scene) Add(o *Mesh) { s.Meshes = append(s.Meshes, o) }

func (s *Scene) Stats() (verts, tris int) {
	for _, m := range s.Meshes {
		verts += len(m.Pos)
		tris += m.TriangleCount()
	}
	return
}

type mat4 [16]float64

func matIdentity() mat4 {
	return mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func matMul(a, b mat4) mat4 {
	var o mat4
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			var s float64
			for k := 0; k < 4; k++ {
				s += a[k*4+r] * b[c*4+k]
			}
			o[c*4+r] = s
		}
	}
	return o
}

func (m mat4) point(v [3]float64) [3]float64 {
	return [3]float64{
		m[0]*v[0] + m[4]*v[1] + m[8]*v[2] + m[12],
		m[1]*v[0] + m[5]*v[1] + m[9]*v[2] + m[13],
		m[2]*v[0] + m[6]*v[1] + m[10]*v[2] + m[14],
	}
}

func matFromTRS(t [3]float64, r [4]float64, s [3]float64, hasT, hasR, hasS bool) mat4 {
	if !hasT {
		t = [3]float64{}
	}
	if !hasS {
		s = [3]float64{1, 1, 1}
	}
	if !hasR {
		r = [4]float64{0, 0, 0, 1}
	}
	x, y, z, w := r[0], r[1], r[2], r[3]
	rm := [3][3]float64{
		{1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w)},
		{2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w)},
		{2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y)},
	}
	var m mat4
	m[15] = 1
	for c := 0; c < 3; c++ {
		m[c*4+0] = rm[0][c] * s[c]
		m[c*4+1] = rm[1][c] * s[c]
		m[c*4+2] = rm[2][c] * s[c]
	}
	m[12], m[13], m[14] = t[0], t[1], t[2]
	return m
}

// normalMatrix returns the inverse-transpose of the upper 3x3 of m.
func normalMatrix(m mat4) [3][3]float64 {
	a, b, c := m[0], m[4], m[8]
	d, e, f := m[1], m[5], m[9]
	g, h, i := m[2], m[6], m[10]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	if math.Abs(det) < 1e-12 {
		return [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	}
	inv := 1 / det
	return [3][3]float64{
		{(e*i - f*h) * inv, (c*h - b*i) * inv, (b*f - c*e) * inv},
		{(f*g - d*i) * inv, (a*i - c*g) * inv, (c*d - a*f) * inv},
		{(d*h - e*g) * inv, (b*g - a*h) * inv, (a*e - b*d) * inv},
	}
}

func applyNormal(n [3][3]float64, v [3]float64) [3]float64 {
	return [3]float64{
		n[0][0]*v[0] + n[0][1]*v[1] + n[0][2]*v[2],
		n[1][0]*v[0] + n[1][1]*v[1] + n[1][2]*v[2],
		n[2][0]*v[0] + n[2][1]*v[1] + n[2][2]*v[2],
	}
}

func normalize(v [3]float64) [3]float64 {
	l := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	if l < 1e-12 {
		return [3]float64{0, 0, 0}
	}
	return [3]float64{v[0] / l, v[1] / l, v[2] / l}
}

func faceNormal(a, b, c [3]float32) [3]float32 {
	u := [3]float64{
		float64(b[0] - a[0]),
		float64(b[1] - a[1]),
		float64(b[2] - a[2]),
	}
	v := [3]float64{
		float64(c[0] - a[0]),
		float64(c[1] - a[1]),
		float64(c[2] - a[2]),
	}
	n := normalize([3]float64{
		u[1]*v[2] - u[2]*v[1],
		u[2]*v[0] - u[0]*v[2],
		u[0]*v[1] - u[1]*v[0],
	})
	return [3]float32{float32(n[0]), float32(n[1]), float32(n[2])}
}

func (s *Scene) RecomputeFlatNormals() {
	for _, m := range s.Meshes {
		m.Norm = make([][3]float32, len(m.Pos))
		seen := make([]bool, len(m.Pos))
		for i := 0; i+2 < len(m.Indices); i += 3 {
			a, b, c := m.Indices[i], m.Indices[i+1], m.Indices[i+2]
			n := faceNormal(m.Pos[a], m.Pos[b], m.Pos[c])
			for _, idx := range []uint32{a, b, c} {
				if !seen[idx] {
					m.Norm[idx] = n
					seen[idx] = true
				}
			}
		}
	}
}

func (s *Scene) Scale(k float64) {
	for _, m := range s.Meshes {
		for i := range m.Pos {
			m.Pos[i] = [3]float32{
				float32(float64(m.Pos[i][0]) * k),
				float32(float64(m.Pos[i][1]) * k),
				float32(float64(m.Pos[i][2]) * k),
			}
		}
	}
}

func (s *Scene) Bounds() (min, max [3]float32, ok bool) {
	first := true
	for _, m := range s.Meshes {
		for _, p := range m.Pos {
			if first {
				min, max = p, p
				first = false
				continue
			}
			for i := 0; i < 3; i++ {
				if p[i] < min[i] {
					min[i] = p[i]
				}
				if p[i] > max[i] {
					max[i] = p[i]
				}
			}
		}
	}
	return min, max, !first
}

func (s *Scene) Validate() error {
	for _, m := range s.Meshes {
		if len(m.Norm) != 0 && len(m.Norm) != len(m.Pos) {
			return fmt.Errorf("mesh %q: normal count %d != vertex count %d", m.Name, len(m.Norm), len(m.Pos))
		}
		if len(m.UV) != 0 && len(m.UV) != len(m.Pos) {
			return fmt.Errorf("mesh %q: uv count %d != vertex count %d", m.Name, len(m.UV), len(m.Pos))
		}
		if len(m.Indices)%3 != 0 {
			return fmt.Errorf("mesh %q: index count %d is not a multiple of 3", m.Name, len(m.Indices))
		}
		for _, idx := range m.Indices {
			if int(idx) >= len(m.Pos) {
				return fmt.Errorf("mesh %q: index %d out of range (%d vertices)", m.Name, idx, len(m.Pos))
			}
		}
	}
	return nil
}
