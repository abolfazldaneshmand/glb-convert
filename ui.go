package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	uReset  = "\x1b[0m"
	uBold   = "\x1b[1m"
	uDim    = "\x1b[2m"
	uRed    = "\x1b[31m"
	uGreen  = "\x1b[32m"
	uYellow = "\x1b[33m"
	uMag    = "\x1b[35m"
	uCyan   = "\x1b[36m"
	uGray   = "\x1b[90m"
)

var uiColor = os.Getenv("NO_COLOR") == ""

func c(code, s string) string {
	if !uiColor {
		return s
	}
	return code + s + uReset
}

var bannerArt = []string{
	"       ▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄",
	"    ▄█▀▀                  ▀▀█▄",
	"   █▀      ▄▄▄▄▄▄▄▄▄▄▄       ▀█",
	"  ▐█      █           █      █▌",
	"  ▐█      █           █      █▌",
	"  ▐█      █▄▄▄▄▄▄▄▄▄▄▄█      █▌",
	"   █▄                       ▄█",
	"    ▀█▄▄                    ▄█▀",
	"       ▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀",
}

var bannerColors = []int{51, 45, 39, 33, 63, 93, 129, 165, 201}

func centerText(s string, width int) string {
	n := len([]rune(s))
	if n >= width {
		return s
	}
	return strings.Repeat(" ", (width-n)/2) + s
}

func printBanner() {
	const width = 66
	maxLen := 0
	for _, line := range bannerArt {
		if n := len([]rune(line)); n > maxLen {
			maxLen = n
		}
	}
	padLeft := (width - maxLen) / 2
	fmt.Println()
	for i, line := range bannerArt {
		color := bannerColors[i%len(bannerColors)]
		if uiColor {
			fmt.Printf("\x1b[1;38;5;%dm%s%s\x1b[0m\n", color, strings.Repeat(" ", padLeft), line)
		} else {
			fmt.Println(strings.Repeat(" ", padLeft) + line)
		}
	}
	fmt.Println()
	title := "G L B - C O N V E R T   ·   v " + version
	sub := "GLB / glTF  ·  OBJ  ·  STL  ·  FBX  ·  USD"
	if uiColor {
		fmt.Printf("\x1b[38;5;51m%s\x1b[0m\n", centerText(title, width))
		fmt.Printf("\x1b[38;5;207m%s\x1b[0m\n", centerText(sub, width))
	} else {
		fmt.Println(centerText(title, width))
		fmt.Println(centerText(sub, width))
	}
	fmt.Println()
	fmt.Println(c(uCyan, "  ══════════════════════════════════════════════════════════════════"))
	fmt.Printf("  %s %s    %s %s\n", c(uYellow, "Prog   =>"), c(uBold, "Abolfazl Daneshmand"), c(uYellow, "Engine =>"), "Go (pure stdlib)")
	fmt.Printf("  %s %s\n", c(uYellow, "Formats=>"), "GLB · glTF · OBJ · STL · FBX (bin/ASCII) · USDA")
	fmt.Println(c(uCyan, "  ══════════════════════════════════════════════════════════════════"))
	fmt.Println()
}

type uiReader struct{ r *bufio.Reader }

func newUIReader() *uiReader { return &uiReader{r: bufio.NewReader(os.Stdin)} }

func (u *uiReader) prompt(label, hint string) (string, bool) {
	if hint != "" {
		fmt.Println(c(uCyan, "  ┌─────────────────────────────────────────────────────────────"))
		fmt.Printf("  │ %s\n", c(uDim, hint))
		fmt.Println(c(uCyan, "  └─────────────────────────────────────────────────────────────"))
	}
	fmt.Print(c(uMag+uBold, "  "+label+" "))
	line, err := u.r.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		fmt.Println()
		return "", false
	}
	return strings.TrimSpace(line), true
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"'`)
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

type convResult struct {
	Input     string
	Output    string
	OutFormat string
	Meshes    int
	Vertices  int
	Triangles int
	Bytes     int64
	Elapsed   time.Duration
	Min       [3]float32
	Max       [3]float32
	HasBounds bool
}

func convertFile(in, outPath, outFmt string, scale float64, flat bool) (*convResult, error) {
	start := time.Now()
	scene, err := importScene(in)
	if err != nil {
		return nil, err
	}
	if scale != 1 {
		scene.Scale(scale)
	}
	if flat {
		scene.RecomputeFlatNormals()
	}
	if err := scene.Validate(); err != nil {
		return nil, err
	}
	switch outFmt {
	case "glb":
		err = writeGLB(outPath, scene)
	case "obj":
		err = writeOBJ(outPath, scene)
	case "stl":
		err = writeSTL(outPath, scene, false)
	case "stl-ascii":
		err = writeSTL(outPath, scene, true)
	case "fbx":
		err = writeFBX(outPath, scene)
	default:
		return nil, fmt.Errorf("unsupported output format %q", outFmt)
	}
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(outPath)
	if err != nil {
		return nil, err
	}
	verts, tris := scene.Stats()
	min, max, ok := scene.Bounds()
	return &convResult{
		Input: in, Output: outPath, OutFormat: outFmt,
		Meshes: len(scene.Meshes), Vertices: verts, Triangles: tris,
		Bytes: fi.Size(), Elapsed: time.Since(start),
		Min: min, Max: max, HasBounds: ok,
	}, nil
}

var outChoices = []struct {
	key    string
	format string
	label  string
	ext    string
}{
	{"1", "glb", "GLB  (binary glTF 2.0)", ".glb"},
	{"2", "obj", "OBJ  (Wavefront)", ".obj"},
	{"3", "stl", "STL  (binary)", ".stl"},
	{"4", "stl-ascii", "STL  (ASCII)", ".stl"},
	{"5", "fbx", "FBX  (binary)", ".fbx"},
}

func runInteractive() int {
	printBanner()
	ui := newUIReader()

	for {
		inPath := ""
		for {
			line, ok := ui.prompt("File>", "Drop a .glb / .gltf / .obj / .stl / .fbx / .usda file here (or paste its path), then press Enter.")
			if !ok {
				fmt.Printf("  %s no input received.\n", c(uRed, "✗"))
				return 1
			}
			if line == "" {
				fmt.Printf("  %s empty path, aborting.\n", c(uRed, "✗"))
				return 1
			}
			p := cleanPath(line)
			fi, err := os.Stat(p)
			if err != nil || fi.IsDir() {
				fmt.Printf("  %s file not found: %s\n\n", c(uRed, "✗"), p)
				continue
			}
			inPath = p
			break
		}
		fmt.Println()
		fmt.Printf("  %s Input accepted: %s\n", c(uGreen, "✓"), filepath.Base(inPath))
		scene, err := importScene(inPath)
		if err != nil {
			fmt.Printf("  %s %s\n", c(uRed+uBold, "✗ ERROR =>"), c(uRed, err.Error()))
			fmt.Println(c(uRed, "  ══════════════════════════════════════════════════════════════"))
			continue
		}
		verts, tris := scene.Stats()
		inFmt := detectFormat(inPath)
		fmt.Printf("  %s Detected %s · %d meshes · %d vertices · %d triangles\n", c(uYellow, "=>"), strings.ToUpper(inFmt), len(scene.Meshes), verts, tris)
		min, max, ok := scene.Bounds()
		if ok {
			fmt.Printf("  %s Bounds: [%g, %g, %g] .. [%g, %g, %g]\n", c(uYellow, "=>"), min[0], min[1], min[2], max[0], max[1], max[2])
		}
		fmt.Println()

		fmt.Println(c(uCyan, "  ┌─────────────────────────────────────────────────────────────"))
		fmt.Printf("  │ %s\n", c(uBold, "Choose the output format:"))
		for _, ch := range outChoices {
			fmt.Printf("  │   %s  %s\n", c(uMag, c(uBold, ch.key)), ch.label)
		}
		fmt.Println(c(uCyan, "  └─────────────────────────────────────────────────────────────"))
		fmt.Print(c(uMag+uBold, "  Format [1-5] (default 1)> "))
		choiceLine, err := ui.r.ReadString('\n')
		if err != nil && strings.TrimSpace(choiceLine) == "" {
			fmt.Println()
			return 1
		}
		choiceLine = strings.TrimSpace(choiceLine)
		chosen := outChoices[0]
		if choiceLine != "" {
			found := false
			for _, ch := range outChoices {
				if ch.key == choiceLine || strings.EqualFold(strings.TrimPrefix(choiceLine, ch.key+")"), ch.key) {
					chosen = ch
					found = true
					break
				}
			}
			switch strings.ToLower(choiceLine) {
			case "glb", "gltf":
				chosen, found = outChoices[0], true
			case "obj":
				chosen, found = outChoices[1], true
			case "stl":
				chosen, found = outChoices[2], true
			case "stl-ascii", "ascii":
				chosen, found = outChoices[3], true
			case "fbx":
				chosen, found = outChoices[4], true
			}
			if !found {
				fmt.Printf("  %s unknown choice, defaulting to GLB.\n", c(uYellow, "!"))
				chosen = outChoices[0]
			}
		}
		base := strings.TrimSuffix(inPath, filepath.Ext(inPath))
		defaultOut := base + chosen.ext
		outLine, ok := ui.prompt("Output>", "Output path — press Enter for "+defaultOut)
		if !ok {
			outLine = ""
		}
		outPath := defaultOut
		if strings.TrimSpace(outLine) != "" {
			outPath = cleanPath(outLine)
		}
		if outPath == inPath {
			fmt.Printf("  %s output would overwrite the input, aborting.\n", c(uRed, "✗"))
			continue
		}

		scaleLine, ok := ui.prompt("Scale [1]>", "Uniform scale factor — press Enter to keep as-is.")
		scale := 1.0
		if ok && strings.TrimSpace(scaleLine) != "" {
			if _, err := fmt.Sscanf(strings.TrimSpace(scaleLine), "%f", &scale); err != nil || scale <= 0 {
				fmt.Printf("  %s invalid scale, using 1.\n", c(uYellow, "!"))
				scale = 1
			}
		}
		fmt.Println()

		inputLabel := map[string]string{"glb": "GLB/glTF", "obj": "OBJ", "stl": "STL", "fbx": "FBX", "usd": "USD"}[inFmt]
		fmt.Printf("  %s Loading %s model...\n", c(uYellow, "=>"), inputLabel)
		fmt.Printf("  %s Converting to %s...\n", c(uYellow, "=>"), chosen.label)
		res, err := convertFile(inPath, outPath, chosen.format, scale, false)
		if err != nil {
			fmt.Println()
			fmt.Printf("  %s %s\n", c(uRed+uBold, "✗ ERROR =>"), c(uRed, err.Error()))
			fmt.Println(c(uRed, "  ══════════════════════════════════════════════════════════════"))
			fmt.Println()
			continue
		}
		fmt.Println()
		fmt.Println(c(uGreen+uBold, "  ╔══════════════════════════════════════════════════════════════╗"))
		fmt.Println(c(uGreen+uBold, "  ║                  ✓  DONE  —  FILE READY                     ║"))
		fmt.Println(c(uGreen+uBold, "  ╚══════════════════════════════════════════════════════════════╝"))
		fmt.Println()
		fmt.Printf("  %s %s\n", c(uYellow, "Input        =>"), res.Input)
		fmt.Printf("  %s %s\n", c(uYellow, "Output       =>"), c(uGreen, res.Output)+c(uDim, fmt.Sprintf("  (%d bytes)", res.Bytes)))
		fmt.Printf("  %s %s\n", c(uYellow, "Format       =>"), strings.ToUpper(chosen.format))
		fmt.Printf("  %s %d   %s %d   %s %d\n",
			c(uYellow, "Meshes       =>"), res.Meshes,
			c(uYellow, "Vertices =>"), res.Vertices,
			c(uYellow, "Triangles =>"), res.Triangles)
		if res.HasBounds {
			fmt.Printf("  %s [%g, %g, %g] .. [%g, %g, %g]\n", c(uYellow, "Bounds       =>"), res.Min[0], res.Min[1], res.Min[2], res.Max[0], res.Max[1], res.Max[2])
		}
		fmt.Printf("  %s %s\n", c(uYellow, "Time         =>"), res.Elapsed.Round(time.Millisecond))
		fmt.Println(c(uCyan, "  ══════════════════════════════════════════════════════════════"))
		fmt.Println()

		again, ok := ui.prompt("Again? [y/N]>", "")
		if !ok || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(again)), "y") {
			return 0
		}
		fmt.Println()
	}
}
