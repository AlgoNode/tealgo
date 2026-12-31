//go:build !js

// Command playground builds a self-contained, offline edition of the golden
// examples. Run it at the root of the TealGo checkout.
package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed index.html
var page string

//go:embed style.css
var style string

//go:embed theme.html
var appearance string

//go:embed theme.js
var theme string

//go:embed theme.css
var themeStyle string

//go:embed app.js
var app string

//go:embed worker.js
var worker string

const output = "out/golden-playground.html"

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Open", output, "in your browser.")
}

func build() error {
	tmpl, err := template.New("playground").Parse(page + appearance)
	if err != nil {
		return err
	}
	if err = os.MkdirAll("out", 0755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("out", ".playground-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wasm := filepath.Join(dir, "compiler.wasm")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", wasm, "./docs/playground")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	binary, err := os.ReadFile(wasm)
	if err != nil {
		return err
	}
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, err = z.Write(binary); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}

	// Use the runtime of the toolchain that built the compiler.
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	goroot := strings.TrimSpace(string(root))
	runtime, err := os.ReadFile(filepath.Join(goroot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	edwards, err := exec.Command("go", "list", "-f", "{{.Dir}}", "filippo.io/edwards25519").Output()
	if err != nil {
		return err
	}
	var licenses strings.Builder
	for _, project := range []struct{ name, dir string }{
		{"TealGo", "."},
		{"Standard library", "stdlib"},
		{"Go", goroot},
		{"filippo.io/edwards25519", strings.TrimSpace(string(edwards))},
	} {
		license, err := os.ReadFile(filepath.Join(project.dir, "LICENSE"))
		if err != nil {
			return err
		}
		fmt.Fprintf(&licenses, "%s\n%s\n", project.name, license)
	}
	var html bytes.Buffer
	if err = tmpl.Execute(&html, struct {
		Style                  template.CSS
		App, Theme             template.JS
		Worker, Wasm, Licenses string
	}{
		Style: template.CSS(style + themeStyle), App: template.JS(app), Theme: template.JS(theme),
		Worker:   string(runtime) + "\n" + worker,
		Wasm:     base64.StdEncoding.EncodeToString(compressed.Bytes()),
		Licenses: licenses.String(),
	}); err != nil {
		return err
	}
	file := filepath.Join(dir, "index.html")
	if err = os.WriteFile(file, html.Bytes(), 0644); err != nil {
		return err
	}
	return os.Rename(file, output)
}
