package ssg

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

const defaultArchetype = `---
title: "{{ .Title }}"
date: {{ .Date }}
draft: true
---
`

// NewContent writes a content file from the archetype named after its
// section, or else the default one, and returns where it wrote it
func NewContent(cfg *Config, rel string) (string, error) {
	rel = cleanOutputPath(rel)
	if rel == "" {
		return "", fmt.Errorf("new: empty name")
	}
	ext := cfg.Extensions[0]
	if path.Ext(rel) == "" {
		rel += ext
	}
	dst := filepath.Join(cfg.ContentDir, filepath.FromSlash(rel))
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("new: %s exists", dst)
	}

	layers, err := cfg.layers(archetypesName, cfg.ArchetypesDir)
	if err != nil {
		return "", err
	}
	section, _, nested := strings.Cut(rel, "/")
	names := []string{"default" + ext}
	if nested {
		names = []string{section + ext, "default" + ext}
	}
	source := defaultArchetype
	found := false
	for _, name := range names {
		for i := len(layers) - 1; i >= 0 && !found; i-- {
			data, err := fs.ReadFile(layers[i], name)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return "", err
			}
			source, found = string(data), true
		}
	}

	t, err := template.New("archetype").Parse(source)
	if err != nil {
		return "", fmt.Errorf("new: archetype: %w", err)
	}
	words := strings.Fields(strings.ReplaceAll(strings.TrimSuffix(path.Base(rel), path.Ext(rel)), "-", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	var out bytes.Buffer
	err = t.Execute(&out, map[string]string{
		"Title": strings.Join(words, " "),
		"Date":  time.Now().Format(time.RFC3339),
	})
	if err != nil {
		return "", fmt.Errorf("new: archetype: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", err
	}
	return dst, os.WriteFile(dst, out.Bytes(), 0644)
}
