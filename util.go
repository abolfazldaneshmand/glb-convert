package main

import (
	"os"
	"strings"
)

// readFileLimited reads a file into memory.
func readFileLimited(path string) ([]byte, error) { return os.ReadFile(path) }

func boolKey(b bool) int {
	if b {
		return 1
	}
	return 0
}

func detectByContent(path string, data []byte) string {
	ext := strings.ToLower(path)
	if strings.HasSuffix(ext, ".fbx") {
		return "fbx"
	}
	if strings.HasSuffix(ext, ".usd") || strings.HasSuffix(ext, ".usda") || strings.HasSuffix(ext, ".usdc") || strings.HasSuffix(ext, ".usdz") {
		return "usd"
	}
	return ""
}
