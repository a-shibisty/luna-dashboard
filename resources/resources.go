// Package resources embeds the views and the page editor's bundle into the binary.
package resources

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Views are the templates of resources/views.
//
//go:embed views
var embedded embed.FS

// Views is the embedded resources directory.
var Views fs.FS = embedded

// The legal pages (content/<lang>/legal).
//
//go:embed content
var content embed.FS

// Content holds content/ (the legal pages' Markdown), embedded.
var Content fs.FS = content

// editor is the page editor's bundle (GrapesJS and its plugins, see
// editor/README.md).
//
//go:embed editor/*.js editor/*.css editor/*.woff2 editor/*.woff editor/*.html editor/manifest.json
var editor embed.FS

// Editor holds the editor's files by name (grapes.min.js, manifest.json…).
var Editor fs.FS = sub(editor, "editor")

// scripting is the script editor's bundle (blueprintsjs with the flow
// plugin, see scripting/README.md).
//
//go:embed scripting/*.js scripting/manifest.json
var scripting embed.FS

// Scripting holds the script editor's files by name.
var Scripting fs.FS = sub(scripting, "scripting")

// site are the scripts the dashboard's own pages load: co2.js is
// grapesjs-co2's standalone runtime (the carbon badge at the bottom of the
// pages; the same file luna-pages serves to the sites, see its
// app/render/runtime/VERSION). The original's guides and their pictures are
// not in this fork.
//
//go:embed site/*.js
var siteFiles embed.FS

// Site holds the dashboard's own scripts by name.
var Site fs.FS = sub(siteFiles, "site")

func sub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

// dir is this package's directory in the source tree.
func dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

// OnDisk reports whether the source of the views is here (go run in the
// project), so that development can read them from disk and see edits
// without restarting.
func OnDisk() bool {
	_, err := os.Stat(filepath.Join(dir(), "views"))
	return err == nil
}

// Disk is the resources directory on disk.
func Disk() fs.FS { return os.DirFS(dir()) }

// EditorDir is the editor bundle's folder in the source tree
// (resources/editor), where `go run . editor:update` writes.
func EditorDir() string { return filepath.Join(dir(), "editor") }
