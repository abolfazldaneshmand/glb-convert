package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const version = "1.2.3"

func detectFormat(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".glb", ".gltf":
		return "glb"
	case ".obj":
		return "obj"
	case ".stl":
		return "stl"
	case ".fbx":
		return "fbx"
	case ".usd", ".usda", ".usdc", ".usdz":
		return "usd"
	}
	return ""
}

func importScene(path string) (*Scene, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) >= 4 && string(data[:4]) == "glTF" {
		return importGLTF(path)
	}
	switch detectFormat(path) {
	case "glb":
		return importGLTF(path)
	case "obj":
		return importOBJ(path)
	case "stl":
		return importSTL(path)
	case "fbx":
		return importFBX(path)
	case "usd":
		return importUSD(path)
	}
	head := string(data)
	if len(head) > 512 {
		head = head[:512]
	}
	st := strings.TrimSpace(head)
	if strings.HasPrefix(st, "solid") && strings.Contains(string(data), "facet") {
		return importSTL(path)
	}
	if strings.Contains(head, "\nv ") || strings.HasPrefix(head, "v ") {
		return importOBJ(path)
	}
	return nil, errors.New("unsupported input format (expected .glb, .gltf, .obj, .stl, .fbx or .usda)")
}

func main() {
	var (
		out     = flag.String("o", "", "output file (default: input name with target extension)")
		format  = flag.String("f", "", "output format: glb, obj, stl, stl-ascii, fbx (default: from -o extension)")
		scale   = flag.Float64("scale", 1, "uniform scale factor applied to the geometry")
		info    = flag.Bool("info", false, "print mesh statistics and exit")
		flat    = flag.Bool("flat", false, "recompute flat normals on export")
		quiet   = flag.Bool("q", false, "suppress progress output")
		showVer = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "glb-convert %s — convert 3D models between GLB/glTF, OBJ, STL, FBX and USD\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage:\n  glb-convert [flags] <input>\n\nFlags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n  glb-convert model.glb -o model.obj\n  glb-convert model.obj -o model.glb\n  glb-convert model.glb -f stl -o model.stl\n  glb-convert model.glb -f fbx -o model.fbx\n  glb-convert model.glb -info\n")
	}
	flag.CommandLine.Parse(reorderArgs(os.Args[1:]))
	if *showVer {
		fmt.Println("glb-convert " + version)
		return
	}
	if flag.NArg() == 0 {
		os.Exit(runInteractive())
	}
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	in := flag.Arg(0)
	if *scale <= 0 {
		fatal(errors.New("-scale must be greater than 0"))
	}

	scene, err := importScene(in)
	if err != nil {
		fatal(fmt.Errorf("%s: %w", in, err))
	}
	if *scale != 1 {
		scene.Scale(*scale)
	}
	if *flat {
		scene.RecomputeFlatNormals()
	}
	if err := scene.Validate(); err != nil {
		fatal(err)
	}

	verts, tris := scene.Stats()
	if *info {
		min, max, ok := scene.Bounds()
		fmt.Printf("file: %s\nformat: %s\nmeshes: %d\nvertices: %d\ntriangles: %d\n", in, detectFormat(in), len(scene.Meshes), verts, tris)
		if ok {
			fmt.Printf("bounds: [%g %g %g] .. [%g %g %g]\n", min[0], min[1], min[2], max[0], max[1], max[2])
		}
		return
	}

	outPath := *out
	outFmt := strings.ToLower(*format)
	if outPath == "" {
		if outFmt == "" {
			outFmt = "glb"
		}
		ext := outFmt
		if ext == "stl-ascii" {
			ext = "stl"
		}
		outPath = strings.TrimSuffix(in, filepath.Ext(in)) + "." + ext
	} else if outFmt == "" {
		outFmt = detectFormat(outPath)
		if outFmt == "" {
			fatal(fmt.Errorf("cannot infer output format from %q; pass -f glb|obj|stl|stl-ascii|fbx", outPath))
		}
	}
	if outFmt == "stl-ascii" {
		if err := writeSTL(outPath, scene, true); err != nil {
			fatal(err)
		}
	} else {
		switch outFmt {
		case "glb", "gltf":
			if err := writeGLB(outPath, scene); err != nil {
				fatal(err)
			}
		case "obj":
			if err := writeOBJ(outPath, scene); err != nil {
				fatal(err)
			}
		case "stl":
			if err := writeSTL(outPath, scene, false); err != nil {
				fatal(err)
			}
		case "fbx":
			if err := writeFBX(outPath, scene); err != nil {
				fatal(err)
			}
		default:
			fatal(fmt.Errorf("unsupported output format %q (use glb, obj, stl, stl-ascii or fbx)", *format))
		}
	}
	fi, err := os.Stat(outPath)
	if err != nil {
		fatal(err)
	}
	if !*quiet {
		fmt.Printf("%s -> %s\n", in, outPath)
		fmt.Printf("meshes: %d  vertices: %d  triangles: %d  size: %d bytes\n", len(scene.Meshes), verts, tris, fi.Size())
	}
}

// reorderArgs moves flags (and their values) ahead of positional arguments so
// flags can appear anywhere on the command line.
func reorderArgs(args []string) []string {
	valueFlags := map[string]bool{"-o": true, "--o": true, "-f": true, "--f": true, "-scale": true, "--scale": true}
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, a)
	}
	return append(flags, positional...)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
