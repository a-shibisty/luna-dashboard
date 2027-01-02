package controllers

import (
	"context"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"fullstack/web"

	"luna-dashboard/app/filesapi"
)

// How the file browser shows a folder: as a table with the folders' tree,
// or as an explorer of tiles. Either way a file has an icon of its kind,
// and what a browser can show — an image that is not large — is shown.

// FilesViewCookie remembers the view last picked ("table" or "grid").
const FilesViewCookie = "luna_files_view"

// maxThumb: an image is shown as its own preview up to this size (there
// are no smaller copies: the preview is the file).
const maxThumb = 3 << 20

// maxSigned is how many private images one page asks links for.
const maxSigned = 60

// filesView reads the view: ?view= (remembered for a year), else the
// cookie, else the table.
func filesView(c *web.Ctx) string {
	v := c.Query("view")
	if v == "table" || v == "grid" {
		http.SetCookie(c.W, &http.Cookie{Name: FilesViewCookie, Value: v, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode, HttpOnly: true})
		return v
	}
	// The explorer (tiles) unless the table was chosen.
	if ck, err := c.R.Cookie(FilesViewCookie); err == nil && ck.Value == "table" {
		return "table"
	}
	return "grid"
}

// fileKinds: the kind of a file by its extension (the name is what people
// see; the type luna-files found is the fallback).
var fileKinds = map[string]string{
	"png": "image", "jpg": "image", "jpeg": "image", "gif": "image", "webp": "image", "avif": "image", "svg": "image", "bmp": "image", "ico": "image", "tif": "image", "tiff": "image", "heic": "image", "psd": "image",
	"mp4": "video", "mov": "video", "webm": "video", "avi": "video", "mkv": "video", "m4v": "video",
	"mp3": "audio", "wav": "audio", "ogg": "audio", "m4a": "audio", "flac": "audio", "aac": "audio",
	"pdf": "pdf",
	"doc": "doc", "docx": "doc", "odt": "doc", "rtf": "doc", "pages": "doc",
	"xls": "sheet", "xlsx": "sheet", "ods": "sheet", "csv": "sheet", "tsv": "sheet", "numbers": "sheet",
	"ppt": "slides", "pptx": "slides", "odp": "slides", "key": "slides",
	"zip": "archive", "rar": "archive", "7z": "archive", "tar": "archive", "gz": "archive", "tgz": "archive", "bz2": "archive", "xz": "archive",
	"html": "code", "htm": "code", "css": "code", "js": "code", "mjs": "code", "ts": "code", "tsx": "code", "jsx": "code", "json": "code", "xml": "code", "yaml": "code", "yml": "code",
	"go": "code", "py": "code", "php": "code", "rb": "code", "java": "code", "c": "code", "cpp": "code", "h": "code", "rs": "code", "sh": "code", "sql": "code", "vue": "code", "svelte": "code",
	"txt": "text", "md": "text", "log": "text",
	"woff": "font", "woff2": "font", "ttf": "font", "otf": "font", "eot": "font",
}

// kindIcons: a kind's icon (controllers.Icon) — the file's look at a glance.
var kindIcons = map[string]string{
	"image": "image", "video": "movie", "audio": "audiotrack", "pdf": "picture_as_pdf", "doc": "description", "sheet": "table_chart",
	"slides": "slideshow", "archive": "inventory_2", "code": "code", "text": "article", "font": "font_download", "file": "insert_drive_file",
}

// KindTitles are the kinds' names for people.
var KindTitles = map[string]string{
	"image": "Image", "video": "Video", "audio": "Audio", "pdf": "PDF", "doc": "Document", "sheet": "Spreadsheet", "slides": "Presentation",
	"archive": "Archive", "code": "Code", "text": "Text", "font": "Font", "file": "File",
}

// FileKind is the kind of a file: image, video, audio, pdf, doc, sheet,
// slides, archive, code, text, font, or file.
func FileKind(name, mime string) string {
	if k, ok := fileKinds[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]; ok {
		return k
	}
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case strings.HasPrefix(mime, "text/"):
		return "text"
	case strings.HasPrefix(mime, "font/"):
		return "font"
	case mime == "application/pdf":
		return "pdf"
	case strings.Contains(mime, "zip") || strings.Contains(mime, "compressed"):
		return "archive"
	}
	return "file"
}

// FileItem is a file as the browser shows it.
type FileItem struct {
	filesapi.File
	Kind, Icon string
	// Thumb is the address of the image to show in its place ("" for what
	// is not an image a browser shows, or a large one).
	Thumb string
	Depth int // in the table's tree
}

// fileItems gives the files their kinds and the images their previews: a
// public image by its own address, a private one by a link that expires.
func fileItems(ctx context.Context, cl *filesapi.Client, app string, list []filesapi.File, depth int) []FileItem {
	out := make([]FileItem, len(list))
	var wg sync.WaitGroup
	signed := 0
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for i, f := range list {
		kind := FileKind(f.Name, f.Mime)
		out[i] = FileItem{File: f, Kind: kind, Icon: kindIcons[kind], Depth: depth}
		if !f.IsImage() || f.Size > maxThumb || f.Status != "ready" {
			continue
		}
		if f.Public() && f.URL != "" {
			out[i].Thumb = f.URL
			continue
		}
		if signed >= maxSigned {
			continue
		}
		signed++
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if link, err := cl.URL(ctx, app, id, false); err == nil {
				out[i].Thumb = link.URL
			}
		}(i, f.ID)
	}
	wg.Wait()
	return out
}

// TreeRow is a folder in the table's tree.
type TreeRow struct {
	filesapi.Folder
	Depth   int
	Open    bool // on the way to the open folder: its folders are shown
	Current bool // the open folder: its files follow it
	Kids    bool // it has folders of its own
	// State is what the folder holds in fact (known for the folders of the
	// open one; "?" when it was not asked).
	State string
}

// folderTree is every folder of the project as a tree, depth first by
// name, with only the branch to the open folder unfolded. known are the
// open folder's own folders, with what they hold.
func folderTree(all []filesapi.Folder, pathTo []filesapi.Folder, known []filesapi.Folder) []TreeRow {
	kids := map[string][]filesapi.Folder{}
	for _, f := range all {
		p := ""
		if f.ParentID != nil {
			p = *f.ParentID
		}
		kids[p] = append(kids[p], f)
	}
	for k := range kids {
		sort.SliceStable(kids[k], func(i, j int) bool { return strings.ToLower(kids[k][i].Name) < strings.ToLower(kids[k][j].Name) })
	}
	onPath := map[string]bool{}
	current := ""
	for _, f := range pathTo {
		onPath[f.ID] = true
		current = f.ID
	}
	state := map[string]string{}
	for _, f := range known {
		state[f.ID] = f.State()
	}
	var out []TreeRow
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		if depth > 64 {
			return
		}
		for _, f := range kids[parent] {
			row := TreeRow{Folder: f, Depth: depth, Open: onPath[f.ID], Current: f.ID == current, Kids: len(kids[f.ID]) > 0, State: "?"}
			if s, ok := state[f.ID]; ok {
				row.State = s
			}
			out = append(out, row)
			if row.Open {
				walk(f.ID, depth+1)
			}
		}
	}
	walk("", 0)
	return out
}

// TableRow is a row of the table's tree: a folder, a file, or the note
// that the open folder is empty.
type TableRow struct {
	Folder *TreeRow
	File   *FileItem
	Empty  bool
	Depth  int
}

// tableRows puts the open folder's files into the tree where they belong:
// after its folders (folders first, as in any file manager). The top
// ("All files", depth 0) is the first row; its files come after all the
// folders.
func tableRows(tree []TreeRow, items []FileItem, atTop bool) []TableRow {
	out := make([]TableRow, 0, len(tree)+len(items)+1)
	files := func(depth int) {
		for i := range items {
			out = append(out, TableRow{File: &items[i], Depth: depth})
		}
	}
	pending := -1 // the open folder's depth while its folders are being listed
	flush := func() {
		if pending >= 0 {
			if len(items) == 0 && !hadKids(out, pending) {
				out = append(out, TableRow{Empty: true, Depth: pending + 1})
			}
			files(pending + 1)
			pending = -1
		}
	}
	for i := range tree {
		row := &tree[i]
		depth := row.Depth + 1 // under "All files"
		if pending >= 0 && depth <= pending {
			flush()
		}
		out = append(out, TableRow{Folder: row, Depth: depth})
		if row.Current {
			pending = depth
		}
	}
	flush()
	if atTop {
		files(1)
	}
	return out
}

// hadKids reports whether the last folder at depth has rows under it.
func hadKids(rows []TableRow, depth int) bool {
	n := len(rows)
	return n > 0 && rows[n-1].Depth > depth
}
