package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/klzn-labs/kalzone/internal/deployctl/state"
)

func resolveImage(opts options) (string, string, error) {
	image := opts.image
	if image == currentImage {
		live, err := state.Store{Dir: filepath.Join(opts.root, "state")}.Load(opts.service)
		if err != nil || live.Image == "" {
			return "", "", fmt.Errorf("no live image recorded for %s: %v", opts.service, err)
		}
		image = live.Image
	}
	if opts.version != "" {
		return image, opts.version, nil
	}
	return image, imageTag(image), nil
}

func imageTag(image string) string {
	name := image[strings.LastIndex(image, "/")+1:]
	if i := strings.LastIndex(name, ":"); i >= 0 {
		return name[i+1:]
	}
	return "latest"
}

func fileHash(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read config: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:8], nil
}
